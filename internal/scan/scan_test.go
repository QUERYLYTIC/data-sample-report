package scan

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/report"
)

func mk(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestFindTargets(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "a", ".git"))
	mk(t, filepath.Join(root, "b", ".git"))
	mk(t, filepath.Join(root, "docs"))
	os.WriteFile(filepath.Join(root, "docs", "x.md"), []byte("x"), 0o644)

	ts, multi := FindTargets(root, "auto")
	if !multi || len(ts) != 3 {
		t.Fatalf("auto: multi=%v targets=%d", multi, len(ts))
	}
	if ts[2].Root != root || len(ts[2].Skip) != 2 {
		t.Errorf("other-files target wrong: %+v", ts[2])
	}
	if ts, multi := FindTargets(root, "single"); multi || len(ts) != 1 {
		t.Errorf("single mode ignored")
	}
	one := t.TempDir()
	mk(t, filepath.Join(one, "a", ".git"))
	if _, multi := FindTargets(one, "auto"); multi {
		t.Error("one repo inside should stay single")
	}
	if ts, multi := FindTargets(one, "multi"); !multi || len(ts) != 1 {
		t.Errorf("forced multi: %v %d", multi, len(ts))
	}
	repo := t.TempDir()
	mk(t, filepath.Join(repo, ".git"))
	mk(t, filepath.Join(repo, "x", ".git"))
	mk(t, filepath.Join(repo, "y", ".git"))
	if _, multi := FindTargets(repo, "auto"); multi {
		t.Error("a repo root should stay single")
	}
}

func TestFreshDir(t *testing.T) {
	out := t.TempDir()
	a, err := freshDir(out, "x")
	if err != nil {
		t.Fatal(err)
	}
	b, err := freshDir(out, "x")
	if err != nil {
		t.Fatal(err)
	}
	if a == b || filepath.Base(b) != "x-2" {
		t.Errorf("got %s and %s", a, b)
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{"my repo (other files)": "my-repo-other-files", "a/b": "a-b", "...": "dataset", "naïve": "naïve"} {
		if got := safeName(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestRunMasked(t *testing.T) {
	root := filepath.Join(t.TempDir(), "acmecorp-data")
	for i := 0; i < 30; i++ {
		p := filepath.Join(root, "acmepayroll", "module"+strings.Repeat("x", i%3)+string(rune('a'+i))+".py")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(strings.Repeat("print('hello world')\n", 50+i)), 0o644)
	}
	out := t.TempDir()
	res, err := Run(root, &model.Options{Out: out, MaskNames: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Zip == "" || strings.Contains(res.Zip, "acme") {
		t.Fatalf("zip %q", res.Zip)
	}
	z, err := zip.OpenReader(res.Zip)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	for _, f := range z.File {
		if strings.Contains(f.Name, "acme") || strings.Contains(f.Name, "module") {
			t.Errorf("name leaked in entry %s", f.Name)
		}
		rc, _ := f.Open()
		body, _ := io.ReadAll(rc)
		rc.Close()
		if !strings.Contains(f.Name, "/sample/") && (strings.Contains(string(body), "acme") || strings.Contains(string(body), "module")) {
			t.Errorf("name leaked inside %s", f.Name)
		}
	}
}

func TestRunSplitsBigZip(t *testing.T) {
	old := report.PartSize
	report.PartSize = 2048
	defer func() { report.PartSize = old }()
	root := filepath.Join(t.TempDir(), "data")
	os.MkdirAll(root, 0o755)
	for i := 0; i < 5; i++ {
		os.WriteFile(filepath.Join(root, string(rune('a'+i))+".txt"), []byte(strings.Repeat("some words here\n", 400+i)), 0o644)
	}
	res, err := Run(root, &model.Options{Out: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if res.Zip != "" || len(res.Parts) < 2 {
		t.Fatalf("zip %q parts %v", res.Zip, res.Parts)
	}
	var joined []byte
	for _, p := range res.Parts {
		b, _ := os.ReadFile(p)
		joined = append(joined, b...)
	}
	z, err := zip.NewReader(bytes.NewReader(joined), int64(len(joined)))
	if err != nil {
		t.Fatalf("joined parts are not a zip: %v", err)
	}
	if len(z.File) == 0 {
		t.Error("joined zip is empty")
	}
}
