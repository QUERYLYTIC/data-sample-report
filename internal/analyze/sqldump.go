package analyze

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/privacy"
)

// SQL dump handling. A .sql file counts as a table dump when it holds at least
// minDumpRows data rows (INSERT tuples or COPY lines).
const minDumpRows = 50

// Statement kinds.
const (
	StmtOther = iota
	StmtInsert
	StmtCopyRow
)

// DumpStatement is one statement, or one COPY data line, of a SQL dump.
type DumpStatement struct {
	Text []byte
	Kind int
	// Tuples holds [start, end) byte offsets of each VALUES tuple in Text,
	// for INSERT statements.
	Tuples [][2]int
}

var (
	insertRe = regexp.MustCompile(`(?is)^\s*(?:/\*.*?\*/\s*)*(insert|replace)\s+(?:ignore\s+)?into\s+`)
	copyRe   = regexp.MustCompile(`(?is)^\s*copy\s+\S+.*\bfrom\s+stdin`)
	createRe = regexp.MustCompile("(?is)^\\s*create\\s+(?:unlogged\\s+|temporary\\s+|temp\\s+)?table\\s+(?:if\\s+not\\s+exists\\s+)?([`\"\\[]?[\\w.]+[`\"\\]]?)")
	valuesRe = regexp.MustCompile(`(?i)\bvalues\b`)
)

// EachStatement streams a SQL dump statement by statement. Quotes and
// comments are respected when looking for the ";" that ends a statement.
func EachStatement(r io.Reader, fn func(DumpStatement) error) error {
	br := bufio.NewReaderSize(r, 1<<20)
	var stmt []byte
	var quote byte
	lineComment, blockComment := false, false
	copyMode, copyStart := false, false

	emit := func() error {
		t := stmt
		stmt = nil
		if len(bytes.TrimSpace(t)) == 0 {
			return nil
		}
		s := DumpStatement{Text: t}
		if insertRe.Match(t) {
			s.Kind = StmtInsert
			s.Tuples = findTuples(t)
		} else if copyRe.Match(t) {
			copyMode, copyStart = true, true
		}
		return fn(s)
	}

	for {
		if copyMode {
			line, err := br.ReadBytes('\n')
			if copyStart {
				// The rest of the COPY statement's own line is not data.
				copyStart = false
				if len(bytes.TrimSpace(line)) == 0 {
					if len(line) > 0 {
						if e := fn(DumpStatement{Text: line}); e != nil {
							return e
						}
					}
					if err != nil {
						return nil
					}
					continue
				}
			}
			if len(line) > 0 {
				if bytes.Equal(bytes.TrimRight(line, "\r\n"), []byte(`\.`)) {
					copyMode = false
					if e := fn(DumpStatement{Text: line}); e != nil {
						return e
					}
				} else if e := fn(DumpStatement{Text: line, Kind: StmtCopyRow}); e != nil {
					return e
				}
			}
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			continue
		}
		c, err := br.ReadByte()
		if err == io.EOF {
			return emit()
		}
		if err != nil {
			return err
		}
		stmt = append(stmt, c)
		switch {
		case lineComment:
			if c == '\n' {
				lineComment = false
				if isOnlyComments(stmt) {
					if e := fn(DumpStatement{Text: stmt}); e != nil {
						return e
					}
					stmt = nil
				}
			}
		case blockComment:
			if c == '/' && len(stmt) >= 2 && stmt[len(stmt)-2] == '*' {
				blockComment = false
			}
		case quote != 0:
			if c == '\\' && quote != '`' {
				if n, e := br.ReadByte(); e == nil {
					stmt = append(stmt, n)
				}
			} else if c == quote {
				// A doubled quote is an escaped quote.
				if n, e := br.Peek(1); e == nil && n[0] == quote {
					br.ReadByte()
					stmt = append(stmt, quote)
				} else {
					quote = 0
				}
			}
		default:
			switch c {
			case '\'', '"', '`':
				quote = c
			case '-':
				if len(stmt) >= 2 && stmt[len(stmt)-2] == '-' {
					lineComment = true
				}
			case '#':
				lineComment = true
			case '*':
				if len(stmt) >= 2 && stmt[len(stmt)-2] == '/' {
					blockComment = true
				}
			case ';':
				if e := emit(); e != nil {
					return e
				}
			}
		}
	}
}

func isOnlyComments(b []byte) bool {
	for _, line := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		t := bytes.TrimSpace(line)
		if len(t) > 0 && !bytes.HasPrefix(t, []byte("--")) && !bytes.HasPrefix(t, []byte("#")) {
			return false
		}
	}
	return true
}

// findTuples returns the byte ranges of each "( ... )" after VALUES.
func findTuples(s []byte) [][2]int {
	loc := valuesRe.FindIndex(s)
	if loc == nil {
		return nil
	}
	var out [][2]int
	depth, start := 0, -1
	var quote byte
	for i := loc[1]; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' && quote != '`' {
				i++
			} else if c == quote {
				if i+1 < len(s) && s[i+1] == quote {
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(':
			if depth == 0 {
				start = i
			}
			depth++
		case ')':
			depth--
			if depth == 0 && start >= 0 {
				out = append(out, [2]int{start, i + 1})
				start = -1
			}
		}
	}
	return out
}

// trySQLDump turns a .sql file into a table dump when it holds enough rows.
func trySQLDump(f *model.File) (bool, error) {
	if f.Size < 512 {
		return false, nil
	}
	fh, err := os.Open(f.Abs)
	if err != nil {
		return false, err
	}
	defer fh.Close()
	rows, inserts, copies := 0, 0, 0
	tables := map[string]bool{}
	var secrets []string
	err = EachStatement(fh, func(s DumpStatement) error {
		switch s.Kind {
		case StmtInsert:
			inserts++
			rows += len(s.Tuples)
		case StmtCopyRow:
			rows++
		default:
			if copyRe.Match(s.Text) {
				copies++
			}
			if m := createRe.FindSubmatch(s.Text); m != nil {
				tables[strings.Trim(string(m[1]), "`\"[]")] = true
			}
		}
		for _, line := range bytes.Split(s.Text, []byte("\n")) {
			if hits := privacy.ScanLine(string(line)); len(hits) > 0 {
				secrets = append(secrets, hits...)
			}
		}
		return nil
	})
	if err != nil {
		return false, nil // not parseable as a dump: treat as SQL code
	}
	if rows < minDumpRows {
		return false, nil
	}
	f.Type = model.Table
	f.Subtype = "SQL dump"
	f.Unit = model.Rows
	f.Units = float64(rows)
	f.Cuttable = true
	f.SetDetail("rows", rows)
	f.SetDetail("insert_statements", inserts)
	f.SetDetail("copy_blocks", copies)
	f.SetDetail("tables_created", len(tables))
	if len(secrets) > 0 {
		f.SecretRules = privacy.Merge(f.SecretRules, secrets...)
		f.Excluded = model.ExSecret
	}
	return true, nil
}
