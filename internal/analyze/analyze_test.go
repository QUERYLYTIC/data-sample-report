package analyze

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-pdf/fpdf"
	"github.com/parquet-go/parquet-go"
	"github.com/xuri/excelize/v2"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

func file(t *testing.T, dir, name string, body []byte, typ model.Type, sub string) *model.File {
	t.Helper()
	p := filepath.Join(dir, name)
	if body != nil {
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	return &model.File{Path: name, Abs: p, Size: st.Size(), Type: typ, Subtype: sub, Unit: model.DefaultUnit(typ)}
}

func run(t *testing.T, f *model.File) {
	t.Helper()
	one(f, Tools{})
	if e, ok := f.Details["analysis_error"]; ok {
		t.Fatalf("%s: %v", f.Path, e)
	}
}

func TestCode(t *testing.T) {
	d := t.TempDir()
	src := "package main\n\n// comment\n/* block\nstill */\nfunc main() {}\n"
	f := file(t, d, "main.go", []byte(src), model.Code, "Go")
	run(t, f)
	if f.Unit != model.Tokens || f.Units == 0 || !f.Cuttable {
		t.Fatalf("unit %s %v cut %v", f.Unit, f.Units, f.Cuttable)
	}
	if f.Details["code_lines"] != 2 || f.Details["comment_lines"] != 3 || f.Details["blank_lines"] != 1 {
		t.Errorf("line counts %v", f.Details)
	}
	sec := file(t, d, "cfg.py", []byte("API_KEY = \"q8Zr2LkP0xYv7WmN\"\n"), model.Code, "Python")
	run(t, sec)
	if sec.Excluded != model.ExSecret || len(sec.SecretRules) == 0 {
		t.Errorf("secret not found: %v %v", sec.Excluded, sec.SecretRules)
	}
	min := file(t, d, "app.js", []byte("var a=1;"+strings.Repeat("b();", 2000)), model.Code, "JavaScript")
	run(t, min)
	if min.Excluded != model.ExMinified {
		t.Errorf("minified not detected")
	}
	cob := file(t, d, "P.cbl", []byte("       IDENTIFICATION DIVISION.\n      * a comment\n       PROGRAM-ID. P.\n"), model.Code, "COBOL")
	run(t, cob)
	if cob.Details["comment_lines"] != 1 {
		t.Errorf("COBOL comments %v", cob.Details)
	}
	utf16 := []byte{0xff, 0xfe}
	for _, r := range "hello there\n" {
		utf16 = append(utf16, byte(r), 0)
	}
	u := file(t, d, "u.txt", utf16, model.Text, "Plain text")
	run(t, u)
	if u.Details["encoding"] != encUTF16LE || u.Details["words"] != 2 {
		t.Errorf("utf-16: %v", u.Details)
	}
}

func TestManifests(t *testing.T) {
	d := t.TempDir()
	cases := map[string]struct {
		body string
		want int
	}{
		"package.json":     {`{"dependencies":{"a":"1","b":"2"},"devDependencies":{"c":"1"}}`, 3},
		"requirements.txt": {"flask==2\n# x\nrequests\n-r other.txt\n", 2},
		"go.mod":           {"module x\n\nrequire (\n\tgithub.com/a/b v1.0.0\n\tgolang.org/x/y v0.1.0\n)\n", 2},
		"Cargo.toml":       {"[package]\nname='x'\n[dependencies]\nserde = \"1\"\ntokio = { version = \"1\" }\n", 2},
		"pubspec.yaml":     {"name: x\ndependencies:\n  http: ^1.0.0\n  flutter:\n    sdk: flutter\ndev_dependencies:\n  test: any\n", 3},
	}
	for name, c := range cases {
		f := file(t, d, name, []byte(c.body), model.Code, "x")
		run(t, f)
		if f.Details["dependencies"] != c.want {
			t.Errorf("%s: dependencies %v, want %d", name, f.Details["dependencies"], c.want)
		}
	}
}

func TestTables(t *testing.T) {
	d := t.TempDir()
	var csv strings.Builder
	csv.WriteString("id;name;when\n")
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&csv, "%d;n%d;2024-02-%02d\n", i, i, 1+i%28)
	}
	c := file(t, d, "a.csv", []byte(csv.String()), model.Table, "CSV")
	run(t, c)
	if c.Units != 120 || c.Details["delimiter"] != ";" || c.Details["columns"] != 3 {
		t.Errorf("csv %v %v", c.Units, c.Details)
	}
	cols := c.Details["column_details"].([]map[string]any)
	if cols[0]["type"] != "integer" || cols[2]["type"] != "date" {
		t.Errorf("column types %v", cols)
	}

	j := file(t, d, "a.json", []byte(`[{"a":1},{"a":2,"b":"x"},{"a":null}]`), model.Table, "JSON array")
	run(t, j)
	if j.Units != 3 || j.Details["columns"] != 2 {
		t.Errorf("json array %v %v", j.Units, j.Details)
	}

	x := excelize.NewFile()
	x.SetSheetRow("Sheet1", "A1", &[]any{"k", "v"})
	for i := 0; i < 40; i++ {
		x.SetSheetRow("Sheet1", fmt.Sprintf("A%d", i+2), &[]any{i, "v"})
	}
	x.NewSheet("Other")
	x.SetSheetRow("Other", "A1", &[]any{"h"})
	x.SetSheetRow("Other", "A2", &[]any{"1"})
	xp := filepath.Join(d, "b.xlsx")
	if err := x.SaveAs(xp); err != nil {
		t.Fatal(err)
	}
	xf := file(t, d, "b.xlsx", nil, model.Table, "XLSX")
	run(t, xf)
	if xf.Units != 41 {
		t.Errorf("xlsx rows %v %v", xf.Units, xf.Details)
	}

	type row struct {
		ID   int64  `parquet:"id"`
		Name string `parquet:"name,optional"`
	}
	var rows []row
	for i := 0; i < 77; i++ {
		rows = append(rows, row{int64(i), fmt.Sprint("n", i)})
	}
	pp := filepath.Join(d, "c.parquet")
	if err := parquet.WriteFile(pp, rows); err != nil {
		t.Fatal(err)
	}
	pf := file(t, d, "c.parquet", nil, model.Table, "Parquet")
	run(t, pf)
	if pf.Units != 77 || pf.Details["columns"] != 2 {
		t.Errorf("parquet %v %v", pf.Units, pf.Details)
	}

	dbp := filepath.Join(d, "d.sqlite")
	db, err := sql.Open("sqlite", dbp)
	if err != nil {
		t.Fatal(err)
	}
	db.Exec(`create table t(a integer, b text)`)
	for i := 0; i < 33; i++ {
		db.Exec(`insert into t values(?, ?)`, i, "x")
	}
	db.Exec(`create table u(z text)`)
	db.Exec(`insert into u values(?)`, "ghp"+"_aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789") // fake token, split for secret scanners
	db.Close()
	sf := file(t, d, "d.sqlite", nil, model.Table, "SQLite")
	run(t, sf)
	if sf.Units != 34 || sf.Excluded != model.ExSecret {
		t.Errorf("sqlite %v %v %v", sf.Units, sf.Excluded, sf.Details)
	}
}

func TestSQLDump(t *testing.T) {
	d := t.TempDir()
	var b strings.Builder
	b.WriteString("-- dump\nCREATE TABLE `t` (`a` int, `b` text);\n")
	b.WriteString("INSERT INTO `t` VALUES ")
	for i := 0; i < 60; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "(%d,'it''s; (odd) \\' text')", i)
	}
	b.WriteString(";\nCOPY public.x (a) FROM stdin;\n1\n2\n3\n\\.\n")
	f := file(t, d, "dump.sql", []byte(b.String()), model.Code, "SQL")
	run(t, f)
	if f.Type != model.Table || f.Units != 63 {
		t.Errorf("dump: %s %v %v", f.Type, f.Units, f.Details)
	}
	small := file(t, d, "q.sql", []byte("SELECT 1;\n"+strings.Repeat("-- padding line for size\n", 30)), model.Code, "SQL")
	run(t, small)
	if small.Type != model.Code {
		t.Error("plain SQL turned into a table")
	}
}

func TestDocuments(t *testing.T) {
	d := t.TempDir()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("word/document.xml")
	w.Write([]byte(`<w:document xmlns:w="x"><w:body><w:p><w:r><w:t>Hello the world</w:t></w:r></w:p><w:p><w:r><w:t>and the rest</w:t></w:r></w:p></w:body></w:document>`))
	z.Close()
	f := file(t, d, "a.docx", buf.Bytes(), model.Document, "DOCX")
	run(t, f)
	if f.Details["words"] != 6 || f.Unit != model.Tokens {
		t.Errorf("docx %v", f.Details)
	}

	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetFont("Helvetica", "", 12)
	for p := 0; p < 3; p++ {
		pdf.AddPage()
		for i := 0; i < 20; i++ {
			pdf.Cell(0, 8, fmt.Sprintf("Page %d line %d of the test document and its words.", p, i))
			pdf.Ln(8)
		}
	}
	pp := filepath.Join(d, "a.pdf")
	if err := pdf.OutputFileAndClose(pp); err != nil {
		t.Fatal(err)
	}
	pf := file(t, d, "a.pdf", nil, model.Document, "PDF")
	run(t, pf)
	if pf.Details["pages"] != 3 || pf.Unit != model.Tokens || pf.Units < 300 || !pf.Cuttable {
		t.Errorf("pdf %v %v %v", pf.Unit, pf.Units, pf.Details)
	}
}

// put writes each value little-endian (binary.Write rejects []any).
func put(b *bytes.Buffer, vals ...any) {
	for _, v := range vals {
		binary.Write(b, binary.LittleEndian, v)
	}
}

func wavBytes(seconds int) []byte {
	rate, n := 8000, 8000*seconds
	data := make([]byte, n*2)
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+len(data)))
	b.WriteString("WAVEfmt ")
	put(&b, uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate*2), uint16(2), uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(len(data)))
	b.Write(data)
	return b.Bytes()
}

func TestMediaAndImages(t *testing.T) {
	d := t.TempDir()
	w := file(t, d, "a.wav", wavBytes(3), model.Audio, "WAV")
	run(t, w)
	if w.Unit != model.Seconds || w.Units != 3 || !w.Cuttable {
		t.Errorf("wav %v %v %v", w.Unit, w.Units, w.Cuttable)
	}
	img := image.NewRGBA(image.Rect(0, 0, 12, 7))
	img.Set(1, 1, color.White)
	var pb bytes.Buffer
	png.Encode(&pb, img)
	p := file(t, d, "a.png", pb.Bytes(), model.Image, "PNG")
	run(t, p)
	if p.Details["width"] != 12 || p.Details["height"] != 7 || p.Unit != model.Files {
		t.Errorf("png %v", p.Details)
	}
	u := file(t, d, "x.mid", []byte("MThd"), model.Audio, "MIDI")
	run(t, u)
	if u.Unit != model.Files {
		t.Error("unknown audio should fall back to files")
	}
}

func TestExif(t *testing.T) {
	// Little-endian TIFF: IFD0 with Make and a GPS pointer; GPS IFD with latitude.
	var b bytes.Buffer
	b.WriteString("II*\x00")
	binary.Write(&b, binary.LittleEndian, uint32(8))
	binary.Write(&b, binary.LittleEndian, uint16(2))
	put(&b, uint16(0x010f), uint16(2), uint32(6), uint32(38))
	put(&b, uint16(0x8825), uint16(4), uint32(1), uint32(44))
	binary.Write(&b, binary.LittleEndian, uint32(0))
	b.WriteString("Canon\x00")
	binary.Write(&b, binary.LittleEndian, uint16(1))
	put(&b, uint16(0x0002), uint16(5), uint32(3), uint32(0))
	ex := parseExif(b.Bytes())
	if ex.make != "Canon" || !ex.gps {
		t.Errorf("exif %+v", ex)
	}
}

func TestCAD(t *testing.T) {
	d := t.TempDir()
	dxf := "0\nSECTION\n2\nHEADER\n9\n$ACADVER\n1\nAC1027\n0\nENDSEC\n0\nSECTION\n2\nTABLES\n0\nTABLE\n2\nLAYER\n0\nLAYER\n2\nA\n0\nLAYER\n2\nB\n0\nENDTAB\n0\nENDSEC\n0\nSECTION\n2\nENTITIES\n0\nLINE\n8\nA\n0\nLINE\n8\nA\n0\nARC\n8\nB\n0\nENDSEC\n0\nEOF\n"
	f := file(t, d, "a.dxf", []byte(dxf), model.CAD, "DXF")
	run(t, f)
	if f.Details["autocad_version"] != "2013" || f.Details["layers"] != 2 || f.Details["entities"] != 3 {
		t.Errorf("dxf %v", f.Details)
	}
	ifc := "ISO-10303-21;\nHEADER;\nFILE_SCHEMA(('IFC2X3'));\nENDSEC;\nDATA;\n#1=IFCWALL('a');\n#2=IFCWALL('b');\n#3=IFCDOOR('c');\nENDSEC;\n"
	g := file(t, d, "b.ifc", []byte(ifc), model.CAD, "IFC")
	run(t, g)
	if g.Details["schema"] != "IFC2X3" || g.Details["entities"] != 3 || g.Details["wall"] != 2 {
		t.Errorf("ifc %v", g.Details)
	}
	stl := make([]byte, 84+50*4)
	binary.LittleEndian.PutUint32(stl[80:], 4)
	s := file(t, d, "c.stl", stl, model.CAD, "STL")
	run(t, s)
	if s.Details["triangles"] != 4 || s.Details["format"] != "binary" {
		t.Errorf("stl %v", s.Details)
	}
	dwg := file(t, d, "d.dwg", []byte("AC1032\x00\x00"), model.CAD, "DWG")
	run(t, dwg)
	if dwg.Details["autocad_version"] != "2018" {
		t.Errorf("dwg %v", dwg.Details)
	}
}

func TestLanguageGuess(t *testing.T) {
	var l langSample
	l.add([]byte(strings.Repeat("Der Hund und die Katze sind nicht in dem Haus, das ist ein Problem. ", 5)))
	if s, lang := l.guess(); s != "Latin" || lang != "German" {
		t.Errorf("got %s %s", s, lang)
	}
	var h langSample
	h.add([]byte("यह एक परीक्षण वाक्य है"))
	if s, _ := h.guess(); s != "Devanagari" {
		t.Errorf("got %s", s)
	}
}
