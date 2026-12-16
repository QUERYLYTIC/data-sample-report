package report

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

func TestMasker(t *testing.T) {
	m := NewMasker()
	a := m.Path("acme-client/src/billing.py")
	parts := strings.Split(a, "/")
	if len(parts) != 3 || !strings.HasSuffix(a, ".py") || strings.Contains(a, "acme") || strings.Contains(a, "billing") {
		t.Errorf("masked %q", a)
	}
	if m.Path("acme-client/README.md") == "acme-client/README.md" || !strings.HasPrefix(m.Path("acme-client/x"), parts[0]+"/") {
		t.Error("same folder must mask the same way")
	}
	if NewMasker().Path("acme-client") == m.Path("acme-client") {
		t.Error("salt should differ between runs")
	}
	ds := &model.Dataset{Name: "acme", Files: []*model.File{{Path: "acme/x.csv", DuplicateOf: "acme/y.csv",
		Details: map[string]any{"sheets": []map[string]any{{"name": "Acme Payroll"}}}}}}
	m.Apply(ds)
	if strings.Contains(ds.Name, "acme") || strings.Contains(ds.Files[0].Path, "acme") || strings.Contains(ds.Files[0].DuplicateOf, "acme") {
		t.Errorf("not masked: %+v", ds.Files[0])
	}
	if ds.Files[0].Details["sheets"].([]map[string]any)[0]["name"] == "Acme Payroll" {
		t.Error("sheet name not masked")
	}
}

func TestZip(t *testing.T) {
	d := filepath.Join(t.TempDir(), "run")
	os.MkdirAll(filepath.Join(d, "sample", "a"), 0o755)
	os.WriteFile(filepath.Join(d, "metadata.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(d, "sample", "a", "x.png"), []byte("png"), 0o644)
	out, err := Zip(d)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(out)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		if strings.HasSuffix(f.Name, ".png") && f.Method != zip.Store {
			t.Error("png should be stored")
		}
	}
	if strings.Join(names, ",") != "run/metadata.json,run/sample/a/x.png" {
		t.Errorf("entries %v", names)
	}
}

func TestReports(t *testing.T) {
	d := t.TempDir()
	ds := &model.Dataset{Name: "x", Seed: 1, Files: []*model.File{
		{Path: "a.go", Type: model.Code, Subtype: "Go", Unit: model.Tokens, Units: 900, Size: 10, Sampled: true, SampleUnits: 90, Slice: "lines 1-9 of 90", SamplePath: "sample/a.go"},
		{Path: "ünïcode/файл.txt", Type: model.Text, Subtype: "Plain text", Unit: model.Tokens, Units: 50, Size: 5},
	}, Git: &model.GitInfo{Commits: 3}}
	m := Build(ds, false, false, PII{"a.go": {"email": 1}}, []string{"a note"})
	for _, w := range []func(string, *Metadata) error{WriteJSON, WriteHTML, WritePDF, WriteXLSX} {
		if err := w(d, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"metadata.json", "report.html", "report.pdf", "report.xlsx"} {
		if st, err := os.Stat(filepath.Join(d, n)); err != nil || st.Size() == 0 {
			t.Errorf("%s missing or empty", n)
		}
	}
	html, _ := os.ReadFile(filepath.Join(d, "report.html"))
	if !strings.Contains(string(html), "CODERCOPS") || !strings.Contains(string(html), "a note") {
		t.Error("html content")
	}
}

func TestSplit(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "x.zip")
	body := make([]byte, 10000)
	for i := range body {
		body[i] = byte(i * 7)
	}
	os.WriteFile(p, body, 0o644)
	if parts, err := Split(p, 20000); err != nil || parts != nil {
		t.Fatalf("small zip split: %v %v", parts, err)
	}
	parts, err := Split(p, 3000)
	if err != nil || len(parts) != 4 {
		t.Fatalf("parts %v %v", parts, err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("whole zip should be removed after splitting")
	}
	var joined []byte
	for i, part := range parts {
		if filepath.Base(part) != "x.zip.00"+string(rune('1'+i)) {
			t.Errorf("part name %s", part)
		}
		b, _ := os.ReadFile(part)
		joined = append(joined, b...)
	}
	if string(joined) != string(body) {
		t.Error("joined parts differ from the original")
	}
	exact := filepath.Join(d, "y.zip")
	os.WriteFile(exact, body[:6000], 0o644)
	if parts, _ := Split(exact, 3000); len(parts) != 2 {
		t.Errorf("exact multiple gave %d parts", len(parts))
	}
}
