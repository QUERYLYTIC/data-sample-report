// Package gitinfo reads counts from a local git repository with read-only git
// commands. It records no names, emails, branch names or messages unless
// commit messages are asked for, and then only scrubbed subjects.
package gitinfo

import (
	"bufio"
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/privacy"
)

// MaxMessages caps how many commit subjects are kept.
const MaxMessages = 20000

// IsRepo reports whether root has its own .git folder or file.
func IsRepo(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}

// Read collects the counts. It returns nil when root is not a git repo.
func Read(root string, withMessages bool) *model.GitInfo {
	if !IsRepo(root) {
		return nil
	}
	gi := &model.GitInfo{GitDirBytes: dirSize(filepath.Join(root, ".git"))}
	if _, err := exec.LookPath("git"); err != nil {
		gi.Note = "git is not installed, so history counts are missing"
		return gi
	}
	run := func(args ...string) (string, error) { return git(root, args...) }

	if out, err := run("rev-list", "--all", "--count"); err == nil {
		gi.Commits = atoi(out)
	} else {
		gi.Note = "could not read history: " + firstLine(err.Error())
		return gi
	}
	if out, err := run("rev-list", "--count", "HEAD"); err == nil {
		gi.CommitsOnHead = atoi(out)
	}
	if out, err := run("rev-list", "--all", "--merges", "--count"); err == nil {
		gi.Merges = atoi(out)
	}
	if out, err := run("log", "--all", "--format=%at %ae"); err == nil {
		people := map[string]bool{}
		months := map[string]bool{}
		var first, last int64
		sc := bufio.NewScanner(strings.NewReader(out))
		sc.Buffer(make([]byte, 1<<16), 1<<20)
		for sc.Scan() {
			ts, email, _ := strings.Cut(sc.Text(), " ")
			t, err := strconv.ParseInt(ts, 10, 64)
			if err != nil {
				continue
			}
			if first == 0 || t < first {
				first = t
			}
			if t > last {
				last = t
			}
			months[time.Unix(t, 0).UTC().Format("2006-01")] = true
			people[strings.ToLower(strings.TrimSpace(email))] = true
		}
		if first > 0 {
			gi.FirstCommit = time.Unix(first, 0).UTC().Format("2006-01-02")
			gi.LastCommit = time.Unix(last, 0).UTC().Format("2006-01-02")
		}
		gi.ActiveMonths = len(months)
		gi.Contributors = len(people)
	}
	if out, err := run("for-each-ref", "--format=%(refname)"); err == nil {
		for _, ref := range strings.Split(out, "\n") {
			switch {
			case strings.HasPrefix(ref, "refs/heads/"):
				gi.LocalBranches++
			case strings.HasPrefix(ref, "refs/remotes/") && !strings.HasSuffix(ref, "/HEAD"):
				gi.RemoteBranches++
			case strings.HasPrefix(ref, "refs/tags/"):
				gi.Tags++
			}
		}
	}
	if out, err := run("remote", "get-url", "origin"); err == nil {
		gi.GitHubRepo = GitHubRepo(strings.TrimSpace(out))
	}
	if withMessages {
		if out, err := run("log", "--all", "--format=%s"); err == nil {
			for _, s := range strings.Split(out, "\n") {
				if len(gi.CommitMessages) >= MaxMessages {
					break
				}
				if s = Scrub(s); s != "" {
					gi.CommitMessages = append(gi.CommitMessages, s)
				}
			}
		}
	}
	return gi
}

func git(root string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	full := append([]string{"-C", root, "-c", "safe.directory=" + root, "-c", "core.quotepath=off", "--no-pager"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if stderr.Len() > 0 {
			return "", &gitError{stderr.String()}
		}
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}

type gitError struct{ msg string }

func (e *gitError) Error() string { return strings.TrimSpace(e.msg) }

var ghRemote = regexp.MustCompile(`github\.com[:/]+([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+?)(?:\.git)?/?$`)

// GitHubRepo turns a remote URL into owner/name, or "" if it is not GitHub.
func GitHubRepo(url string) string {
	m := ghRemote.FindStringSubmatch(url)
	if m == nil {
		return ""
	}
	return m[1] + "/" + m[2]
}

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	urlRe   = regexp.MustCompile(`(?i)\b(?:https?|ssh|git)://\S+|\bwww\.\S+`)
	// "Merge pull request #12 from someone/branch" names an account.
	mergeFrom = regexp.MustCompile(`(?i)\b(from|into)\s+[A-Za-z0-9_.-]+/[^\s]+`)
)

// Scrub removes emails, links and account/branch names from a commit
// subject. Subjects that look like they hold a secret are dropped.
func Scrub(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(privacy.ScanLine(s)) > 0 {
		return ""
	}
	s = emailRe.ReplaceAllString(s, "[email]")
	s = urlRe.ReplaceAllString(s, "[link]")
	s = mergeFrom.ReplaceAllString(s, "$1 [branch]")
	return s
}

func dirSize(p string) int64 {
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() {
		return 0
	}
	var n int64
	filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				n += info.Size()
			}
		}
		return nil
	})
	return n
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
