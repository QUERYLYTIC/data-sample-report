package scan

import (
	"os"
	"path/filepath"
	"testing"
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
