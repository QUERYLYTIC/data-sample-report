package analyze

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/parquet-go/parquet-go"
	"github.com/xuri/excelize/v2"
	_ "modernc.org/sqlite" // pure Go SQLite driver

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/privacy"
)

const maxColumns = 200

// colStats infers a column's type and how often it is empty.
type colStats struct {
	Name                                     string
	nulls, ints, floats, bools, dates, texts int
}

var nullWords = map[string]bool{"": true, "null": true, "none": true, "na": true, "n/a": true, "nan": true, "nil": true, "\\n": true}

var dateLayouts = []string{"2006-01-02", "2006-01-02T15:04:05Z07:00", "2006-01-02 15:04:05", "2006-01-02T15:04:05", "01/02/2006", "02/01/2006", "2006/01/02", "02-01-2006", "Jan 2, 2006", "2 Jan 2006"}

func (c *colStats) add(v string) {
	t := strings.TrimSpace(v)
	switch {
	case nullWords[strings.ToLower(t)]:
		c.nulls++
	case isInt(t):
		c.ints++
	case isFloat(t):
		c.floats++
	case isBool(t):
		c.bools++
	case isDate(t):
		c.dates++
	default:
		c.texts++
	}
}

func (c *colStats) addAny(v any) {
	switch t := v.(type) {
	case nil:
		c.nulls++
	case bool:
		c.bools++
	case int, int32, int64:
		c.ints++
	case float64:
		if t == float64(int64(t)) {
			c.ints++
		} else {
			c.floats++
		}
	case float32:
		c.floats++
	case time.Time:
		c.dates++
	case string:
		c.add(t)
	case []byte:
		c.add(string(t))
	default:
		c.texts++
	}
}

func isInt(s string) bool {
	if s == "" || len(s) > 19 {
		return false
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

func isFloat(s string) bool {
	if s == "" || !strings.ContainsAny(s, "0123456789") {
		return false
	}
	_, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	return err == nil
}

func isBool(s string) bool {
	switch strings.ToLower(s) {
	case "true", "false", "yes", "no", "t", "f", "y", "n":
		return true
	}
	return false
}

func isDate(s string) bool {
	if len(s) < 6 || len(s) > 35 || !strings.ContainsAny(s, "-/ ,") {
		return false
	}
	for _, l := range dateLayouts {
		if _, err := time.Parse(l, s); err == nil {
			return true
		}
	}
	return false
}

func (c *colStats) summary(rows int) map[string]any {
	kinds := []struct {
		name string
		n    int
	}{{"integer", c.ints}, {"decimal", c.floats}, {"boolean", c.bools}, {"date", c.dates}, {"text", c.texts}}
	best, bestN, nonNull := "empty", 0, 0
	for _, k := range kinds {
		nonNull += k.n
		if k.n > bestN {
			best, bestN = k.name, k.n
		}
	}
	if best == "integer" && c.floats > 0 && c.texts == 0 {
		best = "decimal"
	}
	if bestN > 0 && bestN*10 < nonNull*8 && best != "decimal" {
		best = "mixed"
	}
	share := 0.0
	if rows > 0 {
		share = float64(int(float64(c.nulls)/float64(rows)*10000+0.5)) / 10000
	}
	return map[string]any{"name": c.Name, "type": best, "empty_share": share}
}

type tableStats struct {
	cols    []*colStats
	index   map[string]int
	rows    int
	secrets []string
}

func newTableStats(header []string) *tableStats {
	t := &tableStats{index: map[string]int{}}
	for _, h := range header {
		t.column(h)
	}
	return t
}

func (t *tableStats) column(name string) *colStats {
	if i, ok := t.index[name]; ok {
		return t.cols[i]
	}
	if len(t.cols) >= maxColumns {
		return nil
	}
	c := &colStats{Name: name}
	t.index[name] = len(t.cols)
	t.cols = append(t.cols, c)
	return c
}

func (t *tableStats) scan(s string) {
	if hits := privacy.ScanLine(s); len(hits) > 0 {
		t.secrets = append(t.secrets, hits...)
	}
}

func (t *tableStats) columns() []map[string]any {
	out := make([]map[string]any, 0, len(t.cols))
	for _, c := range t.cols {
		out = append(out, c.summary(t.rows))
	}
	return out
}

func analyzeTable(f *model.File) error {
	var err error
	switch f.Subtype {
	case "CSV", "TSV":
		err = analyzeCSV(f)
	case "JSONL":
		err = analyzeJSONL(f)
	case "JSON array":
		err = analyzeJSONArray(f)
	case "XLSX":
		err = analyzeXLSX(f)
	case "Parquet":
		err = analyzeParquet(f)
	case "SQLite":
		err = analyzeSQLite(f)
	case "SQL dump":
		return nil
	default:
		asFiles(f)
		return nil
	}
	if err != nil {
		return err
	}
	f.Unit = model.Rows
	if f.Units == 0 {
		f.Cuttable = false
	}
	return nil
}

func finishTable(f *model.File, t *tableStats) {
	f.Units = float64(t.rows)
	f.Cuttable = true
	f.SetDetail("rows", t.rows)
	f.SetDetail("columns", len(t.cols))
	f.SetDetail("column_details", t.columns())
	if len(t.secrets) > 0 {
		f.SecretRules = privacy.Merge(f.SecretRules, t.secrets...)
		f.Excluded = model.ExSecret
	}
}

// Delimiter picks the CSV separator from the first line.
func Delimiter(subtype string, first []byte) rune {
	if subtype == "TSV" {
		return '\t'
	}
	best, bestN := ',', -1
	for _, d := range []rune{',', ';', '\t', '|'} {
		if n := bytes.Count(first, []byte(string(d))); n > bestN {
			best, bestN = d, n
		}
	}
	return best
}

// FirstLine returns the first line of a text file (up to 64 KB).
func FirstLine(path string) []byte {
	r, _, err := openText(path)
	if err != nil {
		return nil
	}
	defer r.Close()
	buf := make([]byte, 64<<10)
	n, _ := io.ReadFull(r, buf)
	buf = buf[:n]
	if i := bytes.IndexByte(buf, '\n'); i >= 0 {
		buf = buf[:i]
	}
	return buf
}

// NewCSVReader opens a CSV/TSV file with the settings used everywhere.
func NewCSVReader(r io.Reader, delim rune) *csv.Reader {
	cr := csv.NewReader(r)
	cr.Comma = delim
	cr.LazyQuotes = true
	cr.FieldsPerRecord = -1
	cr.ReuseRecord = true
	return cr
}

func analyzeCSV(f *model.File) error {
	delim := Delimiter(f.Subtype, FirstLine(f.Abs))
	r, enc, err := openText(f.Abs)
	if err != nil {
		return err
	}
	defer r.Close()
	cr := NewCSVReader(r, delim)
	header, err := cr.Read()
	if err == io.EOF {
		f.Units = 0
		return nil
	}
	if err != nil {
		return err
	}
	header = append([]string(nil), header...)
	t := newTableStats(header)
	t.scan(strings.Join(header, string(delim)))
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			f.SetDetail("parse_error", fmt.Sprintf("row %d: %v", t.rows+2, err))
			break
		}
		t.rows++
		for i, v := range rec {
			if i < len(t.cols) {
				t.cols[i].add(v)
			}
		}
		t.scan(strings.Join(rec, string(delim)))
	}
	if delim != ',' {
		f.SetDetail("delimiter", string(delim))
	}
	if enc != encUTF8 {
		f.SetDetail("encoding", enc)
	}
	f.SetDetail("header_row", "first row taken as the header")
	finishTable(f, t)
	return nil
}

func analyzeJSONL(f *model.File) error {
	r, _, err := openText(f.Abs)
	if err != nil {
		return err
	}
	defer r.Close()
	t := newTableStats(nil)
	invalid := 0
	_, err = eachLine(r, func(line []byte) {
		if len(bytes.TrimSpace(line)) == 0 {
			return
		}
		t.rows++
		t.scan(string(line))
		var obj map[string]any
		if json.Unmarshal(line, &obj) != nil {
			invalid++
			return
		}
		for k, v := range obj {
			if c := t.column(k); c != nil {
				c.addAny(v)
			}
		}
	})
	if err != nil {
		return err
	}
	if invalid > 0 {
		f.SetDetail("rows_not_json_objects", invalid)
	}
	finishTable(f, t)
	return nil
}

// EachJSONElement streams the elements of a top-level JSON array.
func EachJSONElement(r io.Reader, fn func(raw json.RawMessage) error) error {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return errors.New("not a JSON array")
	}
	for dec.More() {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return err
		}
		if err := fn(raw); err != nil {
			return err
		}
	}
	return nil
}

func analyzeJSONArray(f *model.File) error {
	r, _, err := openText(f.Abs)
	if err != nil {
		return err
	}
	defer r.Close()
	t := newTableStats(nil)
	err = EachJSONElement(r, func(raw json.RawMessage) error {
		t.rows++
		t.scan(string(raw))
		var obj map[string]any
		if json.Unmarshal(raw, &obj) == nil {
			for k, v := range obj {
				if c := t.column(k); c != nil {
					c.addAny(v)
				}
			}
		}
		return nil
	})
	if err != nil {
		f.SetDetail("parse_error", err.Error())
	}
	finishTable(f, t)
	return nil
}

func analyzeXLSX(f *model.File) error {
	x, err := excelize.OpenFile(f.Abs)
	if err != nil {
		return err
	}
	defer x.Close()
	total := &tableStats{}
	var sheets []map[string]any
	for _, name := range x.GetSheetList() {
		rows, err := x.Rows(name)
		if err != nil {
			return err
		}
		var t *tableStats
		for rows.Next() {
			cols, err := rows.Columns()
			if err != nil {
				break
			}
			if t == nil {
				if len(cols) == 0 {
					continue // leading blank rows before the header
				}
				t = newTableStats(cols)
				t.scan(strings.Join(cols, "\t"))
				continue
			}
			t.rows++
			for i, v := range cols {
				if i < len(t.cols) {
					t.cols[i].add(v)
				}
			}
			t.scan(strings.Join(cols, "\t"))
		}
		rows.Close()
		if t == nil {
			sheets = append(sheets, map[string]any{"name": name, "rows": 0, "columns": 0})
			continue
		}
		total.rows += t.rows
		total.secrets = append(total.secrets, t.secrets...)
		sheets = append(sheets, map[string]any{"name": name, "rows": t.rows, "columns": len(t.cols), "column_details": t.columns()})
	}
	f.Units = float64(total.rows)
	f.Cuttable = total.rows > 0
	f.SetDetail("rows", total.rows)
	f.SetDetail("sheets", sheets)
	f.SetDetail("header_row", "first non-empty row of each sheet taken as the header")
	if len(total.secrets) > 0 {
		f.SecretRules = privacy.Merge(f.SecretRules, total.secrets...)
		f.Excluded = model.ExSecret
	}
	return nil
}

func analyzeParquet(f *model.File) error {
	fh, err := os.Open(f.Abs)
	if err != nil {
		return err
	}
	defer fh.Close()
	pf, err := parquet.OpenFile(fh, f.Size)
	if err != nil {
		return err
	}
	schema := pf.Schema()
	var cols []map[string]any
	leaf := schema.Columns()
	nulls := make([]int, len(leaf))
	for _, fld := range schema.Fields() {
		cols = append(cols, map[string]any{"name": fld.Name(), "type": fld.Type().String()})
		if len(cols) >= maxColumns {
			break
		}
	}
	// Read every value once, to count empty cells and look for secrets.
	t := &tableStats{}
	r := parquet.NewReader(fh, schema)
	defer r.Close()
	buf := make([]parquet.Row, 256)
	for {
		n, err := r.ReadRows(buf)
		for _, row := range buf[:n] {
			for _, v := range row {
				if v.IsNull() {
					if c := v.Column(); c >= 0 && c < len(nulls) {
						nulls[c]++
					}
					continue
				}
				if v.Kind() == parquet.ByteArray {
					t.scan(string(v.ByteArray()))
				}
			}
		}
		if err != nil {
			break
		}
	}
	rows := pf.NumRows()
	nullInfo := map[string]int{}
	for i, path := range leaf {
		if nulls[i] > 0 {
			nullInfo[strings.Join(path, ".")] = nulls[i]
		}
	}
	f.Units = float64(rows)
	f.Cuttable = rows > 0
	f.SetDetail("rows", rows)
	f.SetDetail("columns", len(schema.Fields()))
	f.SetDetail("column_details", cols)
	f.SetDetail("row_groups", len(pf.RowGroups()))
	if len(nullInfo) > 0 {
		f.SetDetail("empty_cells_by_column", nullInfo)
	}
	if len(t.secrets) > 0 {
		f.SecretRules = privacy.Merge(f.SecretRules, t.secrets...)
		f.Excluded = model.ExSecret
	}
	return nil
}

// SQLiteDSN opens a SQLite file read-only without touching it.
func SQLiteDSN(path string) string {
	esc := strings.NewReplacer("%", "%25", "?", "%3f", "#", "%23").Replace(path)
	return "file:" + esc + "?mode=ro&immutable=1"
}

// SQLiteTables lists the user tables of a SQLite database.
func SQLiteTables(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if rows.Scan(&n) == nil {
			out = append(out, n)
		}
	}
	return out, rows.Err()
}

// QuoteIdent quotes a SQLite identifier.
func QuoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func analyzeSQLite(f *model.File) error {
	db, err := sql.Open("sqlite", SQLiteDSN(f.Abs))
	if err != nil {
		return err
	}
	defer db.Close()
	names, err := SQLiteTables(db)
	if err != nil {
		return err
	}
	total := 0
	var tables []map[string]any
	var secrets []string
	for _, name := range names {
		rows, err := db.Query("SELECT * FROM " + QuoteIdent(name))
		if err != nil {
			tables = append(tables, map[string]any{"name": name, "error": err.Error()})
			continue
		}
		colNames, _ := rows.Columns()
		t := newTableStats(colNames)
		vals := make([]any, len(colNames))
		ptrs := make([]any, len(colNames))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rows.Next() {
			if rows.Scan(ptrs...) != nil {
				continue
			}
			t.rows++
			for i, v := range vals {
				if i < len(t.cols) {
					t.cols[i].addAny(v)
				}
				switch s := v.(type) {
				case string:
					t.scan(s)
				case []byte:
					if len(s) < 1<<16 {
						t.scan(string(s))
					}
				}
			}
		}
		rows.Close()
		total += t.rows
		secrets = append(secrets, t.secrets...)
		tables = append(tables, map[string]any{"name": name, "rows": t.rows, "columns": len(colNames), "column_details": t.columns()})
	}
	f.Units = float64(total)
	f.Cuttable = total > 0
	f.SetDetail("rows", total)
	f.SetDetail("tables", tables)
	if len(secrets) > 0 {
		f.SecretRules = privacy.Merge(f.SecretRules, secrets...)
		f.Excluded = model.ExSecret
	}
	return nil
}
