package analyze

import (
	"encoding/json"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/privacy"
	"github.com/QUERYLYTIC/data-sample-report/internal/tokens"
)

// tokenBuffer counts tokens over a stream of lines in chunks.
type tokenBuffer struct {
	buf   []byte
	total int
}

const tokenChunk = 128 << 10

func (t *tokenBuffer) add(line []byte) {
	if len(t.buf)+len(line)+1 > tokenChunk && len(t.buf) > 0 {
		t.flush()
	}
	t.buf = append(t.buf, line...)
	t.buf = append(t.buf, '\n')
}

func (t *tokenBuffer) flush() int {
	if len(t.buf) > 0 {
		t.total += tokens.Count(string(t.buf))
		t.buf = t.buf[:0]
	}
	return t.total
}

var minifiable = map[string]bool{"JavaScript": true, "CSS": true, "JSON": true, "HTML": true, "SCSS": true, "Less": true, "TypeScript": true}

func analyzeText(f *model.File) error {
	if f.Subtype == "Jupyter Notebook" {
		return analyzeNotebook(f)
	}
	if f.Type == model.Code && (f.Subtype == "SQL" || f.Subtype == "PL/SQL") {
		if ok, err := trySQLDump(f); ok || err != nil {
			return err
		}
	}
	r, enc, err := openText(f.Abs)
	if err != nil {
		return err
	}
	defer r.Close()

	var (
		tb      tokenBuffer
		lc      = lineCounter{style: styleFor(f.Subtype)}
		ls      langSample
		lines   int
		words   int
		maxLine int
		secrets []string
		bad     bool
	)
	isCode := f.Type == model.Code
	n, err := eachLine(r, func(line []byte) {
		lines++
		if len(line) > maxLine {
			maxLine = len(line)
		}
		if isCode {
			lc.add(line)
		} else {
			words += countWords(line)
			ls.add(line)
		}
		if !bad && !isValidUTF8(line) {
			bad = true
		}
		if hits := privacy.ScanLine(string(line)); len(hits) > 0 {
			secrets = append(secrets, hits...)
		}
		tb.add(line)
	})
	if err != nil {
		return err
	}
	f.Units = float64(tb.flush())
	f.Unit = model.Tokens
	f.Cuttable = true
	if bad && enc == encUTF8 {
		enc = encOther
	}
	f.SetDetail("lines", lines)
	f.SetDetail("tokens", int(f.Units))
	if enc != encUTF8 {
		f.SetDetail("encoding", enc)
	}
	if isCode {
		f.SetDetail("code_lines", lc.code)
		f.SetDetail("comment_lines", lc.comment)
		f.SetDetail("blank_lines", lc.blank)
		if isTestPath(f.Path) {
			f.SetDetail("test", true)
		}
		if minifiable[f.Subtype] && lines > 0 && ((lines <= 3 && n > 3000) || (n/int64(lines) > 400 && maxLine > 2000)) {
			if f.Excluded == "" {
				f.Excluded = model.ExMinified
			}
		}
		addManifest(f)
	} else {
		f.SetDetail("words", words)
		if s, l := ls.guess(); s != "" {
			f.SetDetail("script", s)
			if l != "" {
				f.SetDetail("language", l)
			}
		}
	}
	if lic := licenseOf(f); lic != "" {
		f.SetDetail("license", lic)
	}
	if len(secrets) > 0 {
		f.SecretRules = privacy.Merge(f.SecretRules, secrets...)
		f.Excluded = model.ExSecret
	}
	return nil
}

func isValidUTF8(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return utf8.Valid(b)
		}
	}
	return true
}

func countWords(b []byte) int {
	n, in := 0, false
	for _, r := range string(b) {
		if unicode.IsSpace(r) {
			in = false
		} else if !in {
			in = true
			n++
		}
	}
	return n
}

var testPath = regexp.MustCompile(`(?i)(^|/)(tests?|__tests__|spec|specs|testing|e2e|cypress|androidTest|testFixtures)/|(_test\.(go|py|rb|exs?|dart)|_spec\.rb|\.test\.[jt]sx?|\.spec\.[jt]sx?|^test_[^/]*\.py|/test_[^/]*\.py|Tests?\.(java|kt|cs|swift|scala|php)|_tests?\.rs)$`)

func isTestPath(p string) bool { return testPath.MatchString(p) }

func analyzeNotebook(f *model.File) error {
	data, err := os.ReadFile(f.Abs)
	if err != nil {
		return err
	}
	var nb struct {
		Cells []struct {
			CellType string          `json:"cell_type"`
			Source   json.RawMessage `json:"source"`
			Outputs  []any           `json:"outputs"`
		} `json:"cells"`
	}
	if err := json.Unmarshal(data, &nb); err != nil {
		return err
	}
	var text strings.Builder
	code, md, outputs := 0, 0, 0
	for _, c := range nb.Cells {
		switch c.CellType {
		case "code":
			code++
		case "markdown":
			md++
		}
		outputs += len(c.Outputs)
		var lines []string
		if json.Unmarshal(c.Source, &lines) != nil {
			var s string
			json.Unmarshal(c.Source, &s)
			lines = []string{s}
		}
		for _, l := range lines {
			text.WriteString(l)
		}
		text.WriteString("\n")
		for _, l := range lines {
			if hits := privacy.ScanLine(l); len(hits) > 0 {
				f.SecretRules = privacy.Merge(f.SecretRules, hits...)
			}
		}
	}
	f.Unit = model.Tokens
	f.Units = float64(tokens.Count(text.String()))
	f.Cuttable = false // cutting would break the notebook's JSON
	f.SetDetail("cells", len(nb.Cells))
	f.SetDetail("code_cells", code)
	f.SetDetail("markdown_cells", md)
	f.SetDetail("outputs", outputs)
	f.SetDetail("tokens", int(f.Units))
	f.SetDetail("tokens_counted", "cell sources only")
	if len(f.SecretRules) > 0 {
		f.Excluded = model.ExSecret
	}
	return nil
}

// Manifests: dependency files and how many dependencies they declare.
var depLine = map[string]*regexp.Regexp{
	"requirements.txt": regexp.MustCompile(`(?m)^\s*[A-Za-z0-9][A-Za-z0-9._\-\[\]]*\s*([=<>!~;]|$)`),
	"gemfile":          regexp.MustCompile(`(?m)^\s*gem\s+['"]`),
	"go.mod":           regexp.MustCompile(`(?m)^\s*(require\s+)?[a-z0-9.\-]+\.[a-z]{2,}/\S+\s+v\d`),
	"pom.xml":          regexp.MustCompile(`<dependency>`),
	"build.gradle":     regexp.MustCompile(`(?m)^\s*(implementation|api|compile|compileOnly|runtimeOnly|testImplementation|kapt|ksp|annotationProcessor|classpath)\s*[\('"]`),
	"build.gradle.kts": regexp.MustCompile(`(?m)^\s*(implementation|api|compileOnly|runtimeOnly|testImplementation|kapt|ksp|annotationProcessor|classpath)\s*\(`),
	".csproj":          regexp.MustCompile(`<PackageReference\s`),
	"podfile":          regexp.MustCompile(`(?m)^\s*pod\s+['"]`),
	"mix.exs":          regexp.MustCompile(`\{:\w+,`),
	"cmakelists.txt":   regexp.MustCompile(`(?m)^\s*(find_package|FetchContent_Declare)\s*\(`),
	"conanfile.txt":    regexp.MustCompile(`(?m)^[A-Za-z0-9_\-]+/[0-9]`),
}

func addManifest(f *model.File) {
	base := strings.ToLower(path.Base(f.Path))
	kind := ""
	var re *regexp.Regexp
	switch {
	case base == "package.json", base == "composer.json":
		kind = base
	case base == "cargo.toml", base == "pyproject.toml", base == "pubspec.yaml", base == "pipfile":
		kind = base
	case strings.HasSuffix(base, ".csproj") || strings.HasSuffix(base, ".fsproj") || strings.HasSuffix(base, ".vbproj"):
		kind, re = path.Ext(base), depLine[".csproj"]
	case strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt"):
		kind, re = "requirements.txt", depLine["requirements.txt"]
	default:
		if r, ok := depLine[base]; ok {
			kind, re = base, r
		}
	}
	if kind == "" || f.Size > 4<<20 {
		return
	}
	data, err := os.ReadFile(f.Abs)
	if err != nil {
		return
	}
	s := string(data)
	n := 0
	switch {
	case re != nil:
		n = len(re.FindAllStringIndex(s, -1))
	case kind == "package.json" || kind == "composer.json":
		var m map[string]json.RawMessage
		if json.Unmarshal(data, &m) == nil {
			for _, k := range []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies", "require", "require-dev"} {
				var deps map[string]any
				if json.Unmarshal(m[k], &deps) == nil {
					n += len(deps)
				}
			}
		}
	default: // TOML and YAML sections
		n = countSectionDeps(s, kind)
	}
	f.SetDetail("manifest", kind)
	f.SetDetail("dependencies", n)
}

// countSectionDeps counts "name = ..." or "name: ..." entries under the
// dependency sections of Cargo.toml, pyproject.toml, Pipfile and pubspec.yaml.
func countSectionDeps(s, kind string) int {
	n := 0
	in := false
	inArray := false
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		switch kind {
		case "pubspec.yaml":
			if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
				in = strings.HasPrefix(t, "dependencies:") || strings.HasPrefix(t, "dev_dependencies:")
				continue
			}
			if in && strings.Count(line[:len(line)-len(strings.TrimLeft(line, " "))], " ") <= 2 && strings.Contains(t, ":") {
				n++
			}
		default:
			if strings.HasPrefix(t, "[") && !inArray {
				sec := strings.ToLower(strings.Trim(t, "[] "))
				in = strings.HasSuffix(sec, "dependencies") || sec == "packages" || sec == "dev-packages" || strings.HasSuffix(sec, "dependencies.dev")
				continue
			}
			if kind == "pyproject.toml" && (strings.HasPrefix(t, "dependencies") || strings.HasPrefix(t, "optional-dependencies")) && strings.Contains(t, "[") {
				inArray = !strings.Contains(t, "]")
				n += strings.Count(t, `"`) / 2
				continue
			}
			if inArray {
				if strings.HasPrefix(t, "]") {
					inArray = false
					continue
				}
				n += strings.Count(t, `"`) / 2
				continue
			}
			if in && strings.Contains(t, "=") {
				n++
			}
		}
	}
	return n
}

var licenseMarkers = []struct{ id, needle string }{
	{"AGPL-3.0", "GNU AFFERO GENERAL PUBLIC LICENSE"},
	{"LGPL-3.0", "GNU LESSER GENERAL PUBLIC LICENSE\n                       Version 3"},
	{"LGPL", "GNU LESSER GENERAL PUBLIC LICENSE"},
	{"LGPL", "GNU LIBRARY GENERAL PUBLIC LICENSE"},
	{"GPL-3.0", "GNU GENERAL PUBLIC LICENSE\n                       Version 3"},
	{"GPL-2.0", "GNU GENERAL PUBLIC LICENSE\n                       Version 2"},
	{"GPL", "GNU GENERAL PUBLIC LICENSE"},
	{"Apache-2.0", "Apache License"},
	{"MPL-2.0", "Mozilla Public License Version 2.0"},
	{"MPL", "Mozilla Public License"},
	{"EPL", "Eclipse Public License"},
	{"BSL-1.0", "Boost Software License"},
	{"Unlicense", "This is free and unencumbered software released into the public domain"},
	{"ISC", "ISC License"},
	{"MIT", "Permission is hereby granted, free of charge"},
	{"BSD-3-Clause", "Neither the name of"},
	{"BSD-2-Clause", "Redistribution and use in source and binary forms"},
	{"CC0-1.0", "CC0 1.0 Universal"},
	{"CC-BY", "Creative Commons Attribution"},
	{"Proprietary", "All rights reserved"},
}

func licenseOf(f *model.File) string {
	base := strings.ToLower(path.Base(f.Path))
	if !(strings.HasPrefix(base, "license") || strings.HasPrefix(base, "licence") || strings.HasPrefix(base, "copying") || strings.HasPrefix(base, "unlicense")) {
		return ""
	}
	fh, err := os.Open(f.Abs)
	if err != nil {
		return ""
	}
	defer fh.Close()
	buf := make([]byte, 16<<10)
	n, _ := fh.Read(buf)
	text := strings.ReplaceAll(string(buf[:n]), "\r\n", "\n")
	for _, m := range licenseMarkers {
		if strings.Contains(text, m.needle) || strings.Contains(strings.ToLower(text), strings.ToLower(m.needle)) {
			return m.id
		}
	}
	return "unknown"
}
