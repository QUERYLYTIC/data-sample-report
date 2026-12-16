package analyze

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// Encoding names reported in details.
const (
	encUTF8    = "utf-8"
	encUTF8BOM = "utf-8 with BOM"
	encUTF16LE = "utf-16le"
	encUTF16BE = "utf-16be"
	encOther   = "8-bit (not utf-8)"
)

// openText opens a text file and returns a reader that yields UTF-8, plus the
// detected encoding. UTF-16 files are converted; other 8-bit files pass
// through unchanged.
func openText(path string) (io.ReadCloser, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	br := bufio.NewReaderSize(f, 1<<16)
	head, _ := br.Peek(3)
	switch {
	case bytes.HasPrefix(head, []byte{0xef, 0xbb, 0xbf}):
		br.Discard(3)
		return readCloser{br, f}, encUTF8BOM, nil
	case bytes.HasPrefix(head, []byte{0xff, 0xfe}):
		br.Discard(2)
		return readCloser{&utf16Reader{r: br, le: true}, f}, encUTF16LE, nil
	case bytes.HasPrefix(head, []byte{0xfe, 0xff}):
		br.Discard(2)
		return readCloser{&utf16Reader{r: br}, f}, encUTF16BE, nil
	}
	return readCloser{br, f}, encUTF8, nil
}

type readCloser struct {
	io.Reader
	c io.Closer
}

func (r readCloser) Close() error { return r.c.Close() }

type utf16Reader struct {
	r   *bufio.Reader
	le  bool
	out []byte
	hi  uint16
}

func (u *utf16Reader) Read(p []byte) (int, error) {
	for len(u.out) < len(p) {
		var b [2]byte
		if _, err := io.ReadFull(u.r, b[:]); err != nil {
			if len(u.out) == 0 {
				return 0, io.EOF
			}
			break
		}
		v := uint16(b[0])<<8 | uint16(b[1])
		if u.le {
			v = uint16(b[1])<<8 | uint16(b[0])
		}
		var r rune
		switch {
		case utf16.IsSurrogate(rune(v)) && u.hi == 0:
			u.hi = v
			continue
		case u.hi != 0:
			r = utf16.DecodeRune(rune(u.hi), rune(v))
			u.hi = 0
		default:
			r = rune(v)
		}
		u.out = utf8.AppendRune(u.out, r)
	}
	n := copy(p, u.out)
	u.out = u.out[n:]
	return n, nil
}

// eachLine calls fn for every line (without the line break). Lines of any
// length are supported. It returns the number of bytes read.
func eachLine(r io.Reader, fn func(line []byte)) (int64, error) {
	br := bufio.NewReaderSize(r, 1<<16)
	var total int64
	var long []byte
	for {
		chunk, err := br.ReadSlice('\n')
		total += int64(len(chunk))
		if err == bufio.ErrBufferFull {
			long = append(long, chunk...)
			continue
		}
		line := chunk
		if long != nil {
			long = append(long, chunk...)
			line = long
		}
		if len(line) > 0 || err == nil {
			line = bytes.TrimRight(line, "\r\n")
			if len(line) > 0 || err == nil {
				fn(line)
			}
		}
		long = nil
		if err == io.EOF {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}

// commentStyle describes how a language marks comments.
type commentStyle struct {
	line       []string
	blockStart string
	blockEnd   string
	// column7 marks COBOL fixed-format comments ('*' or '/' in column 7).
	column7 bool
	// column1 marks Fortran 77 comments ('C', 'c', '*' or '!' in column 1).
	column1 bool
}

func styleFor(lang string) commentStyle {
	switch lang {
	case "Go", "JavaScript", "TypeScript", "Java", "Kotlin", "Scala", "Groovy", "Gradle", "C", "C++", "C/C++ Header",
		"C#", "F#", "Swift", "Objective-C", "Objective-C++", "Rust", "Dart", "PHP", "Zig", "Solidity", "Move", "Cairo",
		"CSS", "SCSS", "Less", "Stylus", "Sass", "Vue", "Svelte", "Astro", "Protocol Buffers", "Thrift", "CUDA", "OpenCL",
		"GLSL", "HLSL", "WGSL", "Metal", "ShaderLab", "Apex", "MQL", "Pine Script", "Prisma", "Arduino", "Haxe", "D",
		"Odin", "ArkTS", "Gleam", "Verilog", "SystemVerilog", "JSON", "Jupyter Notebook", "Mojo", "Crystal":
		return commentStyle{line: []string{"//"}, blockStart: "/*", blockEnd: "*/"}
	case "Python", "Shell", "Ruby", "Perl", "R", "R Markdown", "Julia", "Elixir", "YAML", "TOML", "Dockerfile", "Makefile",
		"CMake", "Terraform", "HCL", "Nix", "PowerShell", "Starlark", "Procfile", "Requirements", "Ignore list", "Config",
		"Properties", "GraphQL", "Tcl", "Awk", "CoffeeScript", "GDScript", "Nim", "Just", "Task", "Go Module", "INI", "Bicep":
		s := commentStyle{line: []string{"#"}}
		switch lang {
		case "Go Module":
			s.line = []string{"//"}
		case "INI":
			s.line = []string{"#", ";"}
		case "PowerShell":
			s.blockStart, s.blockEnd = "<#", "#>"
		case "Ruby":
			s.blockStart, s.blockEnd = "=begin", "=end"
		case "Terraform", "HCL", "Bicep":
			s.line = []string{"#", "//"}
			s.blockStart, s.blockEnd = "/*", "*/"
		}
		return s
	case "SQL", "PL/SQL", "Lua", "Haskell", "Ada", "VHDL", "Elm", "PureScript":
		s := commentStyle{line: []string{"--"}, blockStart: "/*", blockEnd: "*/"}
		if lang == "Lua" {
			s.blockStart, s.blockEnd = "--[[", "]]"
		}
		if lang == "Haskell" || lang == "Elm" || lang == "PureScript" {
			s.blockStart, s.blockEnd = "{-", "-}"
		}
		return s
	case "HTML", "XML", "XAML", "XSLT", "MDX", "Twig", "Handlebars", "Mustache", "Liquid", "Nunjucks", "Jinja", "EJS", "Template":
		return commentStyle{blockStart: "<!--", blockEnd: "-->"}
	case "Lisp", "Emacs Lisp", "Scheme", "Racket", "Clojure", "Assembly":
		return commentStyle{line: []string{";"}}
	case "Erlang", "TeX", "MATLAB":
		return commentStyle{line: []string{"%"}}
	case "Visual Basic", "VBA", "VBScript":
		return commentStyle{line: []string{"'", "REM "}}
	case "Batch":
		return commentStyle{line: []string{"REM ", "rem ", "::", "@REM", "@rem"}}
	case "Fortran":
		return commentStyle{line: []string{"!"}, column1: true}
	case "COBOL", "COBOL Copybook":
		return commentStyle{line: []string{"*>"}, column7: true}
	case "RPG", "CL", "DDS":
		return commentStyle{line: []string{"//", "*"}, blockStart: "/*", blockEnd: "*/"}
	case "OCaml":
		return commentStyle{blockStart: "(*", blockEnd: "*)"}
	case "Pascal":
		return commentStyle{line: []string{"//"}, blockStart: "{", blockEnd: "}"}
	case "Vim Script":
		return commentStyle{line: []string{"\""}}
	case "ERB", "Pug":
		return commentStyle{line: []string{"//"}, blockStart: "<%#", blockEnd: "%>"}
	case "AutoIt", "AutoHotkey":
		return commentStyle{line: []string{";"}}
	case "Natural", "ABAP":
		return commentStyle{line: []string{"*", "\""}}
	case "JCL":
		return commentStyle{line: []string{"//*"}}
	}
	return commentStyle{line: []string{"#", "//"}}
}

// lineCounter classifies code lines as code, comment or blank.
type lineCounter struct {
	style   commentStyle
	inBlock bool
	code    int
	comment int
	blank   int
}

func (c *lineCounter) add(raw []byte) {
	line := strings.TrimSpace(string(raw))
	if line == "" {
		c.blank++
		return
	}
	if c.inBlock {
		c.comment++
		if c.style.blockEnd != "" && strings.Contains(line, c.style.blockEnd) {
			c.inBlock = false
		}
		return
	}
	if c.style.column7 && len(raw) >= 7 && (raw[6] == '*' || raw[6] == '/') {
		c.comment++
		return
	}
	if c.style.column1 && len(raw) > 0 && (raw[0] == 'C' || raw[0] == 'c' || raw[0] == '*' || raw[0] == '!') {
		c.comment++
		return
	}
	for _, m := range c.style.line {
		if strings.HasPrefix(line, m) {
			c.comment++
			return
		}
	}
	if c.style.blockStart != "" && strings.HasPrefix(line, c.style.blockStart) {
		c.comment++
		rest := line[len(c.style.blockStart):]
		if !strings.Contains(rest, c.style.blockEnd) {
			c.inBlock = true
		}
		return
	}
	c.code++
}

// langSample collects up to 64 KB of text to guess its script and language.
type langSample struct {
	buf []byte
}

func (l *langSample) add(b []byte) {
	if len(l.buf) < 64<<10 {
		l.buf = append(l.buf, b...)
		l.buf = append(l.buf, '\n')
	}
}

var stopwords = map[string][]string{
	"English":    {"the", "and", "of", "to", "is", "in", "that", "it", "for", "with", "was", "this", "are", "on", "be"},
	"Spanish":    {"el", "la", "de", "que", "y", "en", "los", "del", "las", "por", "una", "para", "con", "es", "se"},
	"French":     {"le", "la", "les", "de", "et", "des", "est", "une", "dans", "que", "pour", "qui", "pas", "sur", "du"},
	"German":     {"der", "die", "und", "das", "ist", "nicht", "ein", "eine", "mit", "den", "zu", "von", "sich", "auf", "dem"},
	"Portuguese": {"de", "que", "não", "uma", "os", "do", "da", "em", "para", "com", "por", "as", "dos", "mais", "como"},
	"Italian":    {"il", "di", "che", "la", "per", "non", "una", "sono", "della", "con", "del", "gli", "le", "anche", "è"},
	"Dutch":      {"de", "het", "een", "van", "en", "is", "dat", "niet", "op", "te", "zijn", "voor", "met", "die", "ook"},
	"Indonesian": {"yang", "dan", "di", "ini", "itu", "dengan", "untuk", "tidak", "dari", "dalam", "akan", "pada", "juga", "ada", "saya"},
}

// guess returns the dominant script and, for Latin text, a likely language.
func (l *langSample) guess() (script, language string) {
	counts := map[string]int{}
	letters := 0
	for _, r := range string(l.buf) {
		if !unicode.IsLetter(r) {
			continue
		}
		letters++
		switch {
		case r < 0x250:
			counts["Latin"]++
		case unicode.Is(unicode.Cyrillic, r):
			counts["Cyrillic"]++
		case unicode.Is(unicode.Greek, r):
			counts["Greek"]++
		case unicode.Is(unicode.Arabic, r):
			counts["Arabic"]++
		case unicode.Is(unicode.Hebrew, r):
			counts["Hebrew"]++
		case unicode.Is(unicode.Devanagari, r):
			counts["Devanagari"]++
		case unicode.Is(unicode.Bengali, r):
			counts["Bengali"]++
		case unicode.Is(unicode.Tamil, r):
			counts["Tamil"]++
		case unicode.Is(unicode.Telugu, r):
			counts["Telugu"]++
		case unicode.Is(unicode.Gujarati, r):
			counts["Gujarati"]++
		case unicode.Is(unicode.Gurmukhi, r):
			counts["Gurmukhi"]++
		case unicode.Is(unicode.Kannada, r):
			counts["Kannada"]++
		case unicode.Is(unicode.Malayalam, r):
			counts["Malayalam"]++
		case unicode.Is(unicode.Thai, r):
			counts["Thai"]++
		case unicode.Is(unicode.Hangul, r):
			counts["Hangul"]++
		case unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
			counts["Japanese kana"]++
		case unicode.Is(unicode.Han, r):
			counts["Han"]++
		default:
			counts["Other"]++
		}
	}
	if letters == 0 {
		return "", ""
	}
	best, bestN := "", 0
	for k, v := range counts {
		if v > bestN || (v == bestN && k < best) {
			best, bestN = k, v
		}
	}
	script = best
	switch script {
	case "Cyrillic":
		return script, "Cyrillic-script language"
	case "Devanagari":
		return script, "Hindi or another Devanagari language"
	case "Hangul":
		return script, "Korean"
	case "Japanese kana":
		return script, "Japanese"
	case "Han":
		if counts["Japanese kana"]*10 > counts["Han"] {
			return script, "Japanese"
		}
		return script, "Chinese"
	case "Thai":
		return script, "Thai"
	case "Greek":
		return script, "Greek"
	case "Arabic":
		return script, "Arabic-script language"
	case "Hebrew":
		return script, "Hebrew"
	case "Latin":
	default:
		return script, ""
	}
	words := strings.FieldsFunc(strings.ToLower(string(l.buf)), func(r rune) bool { return !unicode.IsLetter(r) })
	set := map[string]int{}
	for _, w := range words {
		set[w]++
	}
	bestLang, bestScore, second := "", 0, 0
	for lang, sw := range stopwords {
		score := 0
		for _, w := range sw {
			score += set[w]
		}
		if score > bestScore || (score == bestScore && lang < bestLang) {
			second = bestScore
			bestLang, bestScore = lang, score
		} else if score > second {
			second = score
		}
	}
	if bestScore >= 5 && float64(bestScore) >= 1.3*float64(second) {
		return script, bestLang
	}
	return script, ""
}

// OpenText is openText for other packages.
func OpenText(path string) (io.ReadCloser, string, error) { return openText(path) }

// EachLine is eachLine for other packages.
func EachLine(r io.Reader, fn func(line []byte)) (int64, error) { return eachLine(r, fn) }
