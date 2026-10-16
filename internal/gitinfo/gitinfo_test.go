package gitinfo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	d := t.TempDir()
	g := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", d}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2024-03-01T10:00:00Z", "GIT_COMMITTER_DATE=2024-03-01T10:00:00Z")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	g("init", "-q", "-b", "main")
	g("config", "user.email", "a@example.com")
	g("config", "user.name", "A")
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("1"), 0o644)
	g("add", ".")
	g("commit", "-q", "-m", "Merge pull request #3 from someone/feature-x")
	g("config", "user.email", "b@example.com")
	os.WriteFile(filepath.Join(d, "a.txt"), []byte("2"), 0o644)
	g("commit", "-q", "-am", "Fix bug reported by jane@corp.com see https://corp.example/x")
	g("tag", "v1")
	g("remote", "add", "origin", "git@github.com:acme/widgets.git")

	gi := Read(d, true)
	if gi == nil || gi.Commits != 2 || gi.Contributors != 2 || gi.Tags != 1 || gi.LocalBranches != 1 {
		t.Fatalf("got %+v", gi)
	}
	if gi.FirstCommit != "2024-03-01" || gi.ActiveMonths != 1 || gi.GitHubRepo != "acme/widgets" {
		t.Errorf("dates/remote %+v", gi)
	}
	all := strings.Join(gi.CommitMessages, "\n")
	if strings.Contains(all, "jane@corp.com") || strings.Contains(all, "someone/feature-x") || strings.Contains(all, "https://") {
		t.Errorf("messages not scrubbed: %q", all)
	}
	if noMsg := Read(d, false); len(noMsg.CommitMessages) != 0 {
		t.Error("messages kept without asking")
	}
	if Read(t.TempDir(), false) != nil {
		t.Error("non-repo should give nil")
	}
}

func TestGitHubRepo(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/a/b.git": "a/b", "git@github.com:a/b": "a/b", "ssh://git@github.com/a/b.c.git": "a/b.c",
		"https://gitlab.com/a/b": "",
	} {
		if got := GitHubRepo(in); got != want {
			t.Errorf("%s -> %q, want %q", in, got, want)
		}
	}
}
