package sample

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QUERYLYTIC/data-sample-report/internal/analyze"
	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/walk"
)

func write(t *testing.T, root, rel string, body []byte) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func wav(seconds int) []byte {
	rate := 8000
	data := make([]byte, rate*2*seconds)
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+len(data)))
	b.WriteString("WAVEfmt ")
	for _, v := range []any{uint32(16), uint16(1), uint16(1), uint32(rate), uint32(rate * 2), uint16(2), uint16(16)} {
		binary.Write(&b, binary.LittleEndian, v)
	}
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(len(data)))
	b.Write(data)
	return b.Bytes()
}

func dataset(t *testing.T) string {
	root := t.TempDir()
	for i := 0; i < 40; i++ {
		var src strings.Builder
		for j := 0; j < 20+i*7; j++ {
			fmt.Fprintf(&src, "def f%d_%d(x):\n    return x * %d + %d\n\n", i, j, j, i)
		}
		write(t, root, fmt.Sprintf("pkg%d/mod%d.py", i%4, i), []byte(src.String()))
	}
	write(t, root, "pkg0/copy.py", []byte("def f0_0(x):\n    return x * 0 + 0\n\n"))
	fakeToken := "ghp" + "_aBcDeFgHiJkLmNoPqRsTuVwXyZ0123456789" // split for secret scanners
	write(t, root, "a/secret.py", []byte(`TOKEN = "`+fakeToken+`"`+"\n"+strings.Repeat("x = 1\n", 400)))
	write(t, root, "node_modules/x/index.js", []byte(strings.Repeat("var a = 1;\n", 500)))
	var csv strings.Builder
	csv.WriteString("id,email\n")
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&csv, "%d,user%d@example.com\n", i, i)
	}
	write(t, root, "data/users.csv", []byte(csv.String()))
	for i := 0; i < 6; i++ {
		write(t, root, fmt.Sprintf("audio/t%d.wav", i), wav(10+i*5))
	}
	for i := 0; i < 23; i++ {
		write(t, root, fmt.Sprintf("img/%02d.bin", i), []byte{byte(i), 0, 1, 2})
	}
	return root
}

func scan(t *testing.T, root string, seed int64) (*model.Dataset, *Plan, *Result, string) {
	t.Helper()
	opt := &model.Options{}
	ds, err := walk.Walk(root, nil, opt)
	if err != nil {
		t.Fatal(err)
	}
	ds.Seed = seed
	analyze.Run(ds, analyze.Tools{}, opt)
	p := Select(ds)
	out := t.TempDir()
	res := Write(ds, p, out, analyze.Tools{}, opt, nil)
	return ds, p, res, out
}

func TestTenPercent(t *testing.T) {
	root := dataset(t)
	ds, _, res, out := scan(t, root, 42)
	type tot struct{ eligible, sampled float64 }
	by := map[model.Type]*tot{}
	for _, f := range ds.Files {
		if f.Sampled && !f.Eligible() {
			t.Errorf("%s sampled but excluded (%s)", f.Path, f.Excluded)
		}
		if !f.Eligible() {
			continue
		}
		if by[f.Type] == nil {
			by[f.Type] = &tot{}
		}
		by[f.Type].eligible += f.Units
		if f.Sampled {
			by[f.Type].sampled += f.SampleUnits
			if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(f.SamplePath))); err != nil {
				t.Errorf("%s: sample file missing: %v", f.Path, err)
			}
		}
	}
	for typ, x := range by {
		share := x.sampled / x.eligible
		tol := 0.001
		if typ == model.Other {
			tol = 1 / x.eligible // whole files: within one file
		}
		if math.Abs(share-0.10) > tol {
			t.Errorf("%s: sampled %.0f of %.0f (%.3f%%)", typ, x.sampled, x.eligible, 100*share)
		}
	}
	for _, f := range ds.Files {
		switch {
		case f.Path == "a/secret.py" && f.Excluded != model.ExSecret:
			t.Error("secret file not excluded")
		case f.Path == "data/users.csv":
			body, _ := os.ReadFile(filepath.Join(out, "sample/data/users.csv"))
			lines := strings.Split(strings.TrimSpace(string(body)), "\n")
			if lines[0] != "id,email" || len(lines) != 101 {
				t.Errorf("csv sample has %d lines, header %q", len(lines), lines[0])
			}
		}
	}
	if res.PII["data/users.csv"]["email"] != 100 {
		t.Errorf("PII %v", res.PII)
	}
	if len(res.Notes) > 0 {
		t.Errorf("unexpected notes %v", res.Notes)
	}
}

func TestSameSeedSameSample(t *testing.T) {
	root := dataset(t)
	pick := func(seed int64) string {
		ds, _, _, _ := scan(t, root, seed)
		var b strings.Builder
		for _, f := range ds.Files {
			if f.Sampled {
				fmt.Fprintf(&b, "%s %v %s\n", f.Path, f.SampleUnits, f.Slice)
			}
		}
		return b.String()
	}
	a, b, c := pick(7), pick(7), pick(8)
	if a != b {
		t.Error("same seed gave a different sample")
	}
	if a == c {
		t.Error("different seeds gave the same sample")
	}
}

func TestCutWAV(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "a.wav")
	os.WriteFile(src, wav(20), 0o644)
	got, err := cutWAV(src, filepath.Join(d, "b.wav"), 5, 3)
	if err != nil || got != 3 {
		t.Fatalf("got %v %v", got, err)
	}
	fh, _ := os.Open(filepath.Join(d, "b.wav"))
	defer fh.Close()
	w, err := analyze.ReadWAV(fh)
	if err != nil || w.Duration() != 3 {
		t.Errorf("cut file: %v %v", w.Duration(), err)
	}
}

func TestPicker(t *testing.T) {
	p := newPicker(1000, 100, nil2())
	n := 0
	for i := 0; i < 1000; i++ {
		if p.take(i) {
			n++
		}
	}
	if n != 100 {
		t.Errorf("picked %d rows", n)
	}
}

func TestWindow(t *testing.T) {
	sizes := []int{100, 100, 100, 100, 100}
	s, e := window(sizes, 150, nil2())
	if e-s != 1 && e-s != 2 {
		t.Errorf("window %d-%d", s, e)
	}
	s, e = window(sizes, 1000, nil2())
	if s != 0 || e != 5 {
		t.Errorf("whole window %d-%d", s, e)
	}
}

func nil2() *rand.Rand { return rand.New(rand.NewPCG(1, 2)) }

func TestTinyDatasetGetsSomething(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.py", []byte("def f():\n    return 1\n\ndef g():\n    return 2\n"))
	ds, _, _, _ := scan(t, root, 3)
	n := 0
	for _, f := range ds.Files {
		if f.Sampled {
			n++
			if f.SampleUnits <= 0 {
				t.Errorf("%s sampled with %v units", f.Path, f.SampleUnits)
			}
		}
	}
	if n != 1 {
		t.Errorf("sampled %d files", n)
	}
}
