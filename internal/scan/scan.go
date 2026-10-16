// Package scan runs the whole pipeline for one folder: find the datasets,
// walk and analyse each, pick the sample, and write the reports.
package scan

import (
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/QUERYLYTIC/data-sample-report/internal/analyze"
	"github.com/QUERYLYTIC/data-sample-report/internal/github"
	"github.com/QUERYLYTIC/data-sample-report/internal/gitinfo"
	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/report"
	"github.com/QUERYLYTIC/data-sample-report/internal/sample"
	"github.com/QUERYLYTIC/data-sample-report/internal/walk"
)

// Result describes a finished run.
type Result struct {
	RunDir   string
	Zip      string   // the zip, or "" when it was split into Parts
	Parts    []string // name.zip.001, .002 ... when the zip was too big for one upload
	Multi    bool
	Datasets []*DatasetResult
}

// DatasetResult is one dataset's output.
type DatasetResult struct {
	Name string
	Dir  string
	Meta *report.Metadata
}

// Target is one folder that gets its own report.
type Target struct {
	Name string
	Root string
	Skip []string // folders under Root that belong to other targets
}

// Run scans root and writes everything under opt.Out.
func Run(root string, opt *model.Options) (*Result, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", root)
	}
	out := opt.Out
	if out == "" {
		out = "data-sample-reports"
	}
	if out, err = filepath.Abs(out); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}

	targets, multi := FindTargets(root, opt.Mode)
	var masker *report.Masker
	label := filepath.Base(root)
	if opt.MaskNames {
		masker = report.NewMasker()
		label = masker.Name(label)
	}
	runDir, err := freshDir(out, safeName(label)+"-data-sample-report")
	if err != nil {
		return nil, err
	}
	res := &Result{RunDir: runDir, Multi: multi}
	tools := analyze.FindTools(opt.NoFFmpeg)

	for i, t := range targets {
		if multi {
			opt.Say(fmt.Sprintf("Dataset %d of %d: %s", i+1, len(targets), t.Name))
		}
		dir := runDir
		if multi {
			name := t.Name
			if masker != nil {
				name = masker.Name(name)
			}
			dir = filepath.Join(runDir, safeName(name))
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, err
			}
		}
		dr, err := one(t, dir, append([]string{out}, t.Skip...), tools, masker, multi, opt)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.Name, err)
		}
		res.Datasets = append(res.Datasets, dr)
	}
	if multi {
		if err := writeSummary(runDir, res); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(runDir, "README.txt"), []byte(report.ReadmeText(multi)), 0o644); err != nil {
		return nil, err
	}
	opt.Say("Packing the zip")
	if res.Zip, err = report.Zip(runDir); err != nil {
		return nil, err
	}
	parts, err := report.Split(res.Zip, report.PartSize)
	if err != nil {
		return nil, err
	}
	if parts != nil {
		opt.Say(fmt.Sprintf("The zip is over %s, so it was split into %d parts", report.Bytes(report.PartSize), len(parts)))
		res.Parts, res.Zip = parts, ""
	}
	return res, nil
}

func one(t Target, dir string, skip []string, tools analyze.Tools, masker *report.Masker, multi bool, opt *model.Options) (*DatasetResult, error) {
	ds, err := walk.Walk(t.Root, skip, opt)
	if err != nil {
		return nil, err
	}
	ds.Name = t.Name
	ds.Seed = opt.Seed
	if ds.Seed == 0 {
		ds.Seed = deriveSeed(ds)
	}
	opt.Say(fmt.Sprintf("Measuring %d files", len(ds.Files)))
	analyze.Run(ds, tools, opt)
	if len(t.Skip) == 0 || !gitinfo.IsRepo(t.Root) {
		ds.Git = gitinfo.Read(t.Root, opt.CommitMessages)
	}
	if opt.GitHub {
		addGitHub(ds, opt)
	}

	opt.Say("Picking the 10% sample")
	plan := sample.Select(ds)
	var mask func(string) string
	if masker != nil {
		masker.Apply(ds)
		mask = masker.Segment
	}
	opt.Say("Writing the sample")
	sr := sample.Write(ds, plan, dir, tools, opt, mask)
	notes := append(plan.Notes, sr.Notes...)

	m := report.Build(ds, masker != nil, tools.FFmpeg != "", sr.PII, notes)
	if opt.AI {
		addAI(m, opt)
	}
	opt.Say("Writing the reports")
	for _, write := range []func(string, *report.Metadata) error{report.WriteJSON, report.WriteHTML, report.WritePDF, report.WriteXLSX} {
		if err := write(dir, m); err != nil {
			return nil, err
		}
	}
	if err := report.WriteInventory(dir, ds.Files); err != nil {
		return nil, err
	}
	if err := report.WriteSampleIndex(dir, ds.Files); err != nil {
		return nil, err
	}
	if multi {
		if err := os.WriteFile(filepath.Join(dir, "README.txt"), []byte(report.ReadmeText(false)), 0o644); err != nil {
			return nil, err
		}
	}
	return &DatasetResult{Name: ds.Name, Dir: dir, Meta: m}, nil
}

func addGitHub(ds *model.Dataset, opt *model.Options) {
	if ds.Git == nil || ds.Git.GitHubRepo == "" {
		ds.GitHub = &model.GitHubInfo{Note: "skipped: no GitHub remote named origin"}
		return
	}
	opt.Say("Reading pull request and issue counts from GitHub")
	gh, err := github.Counts(ds.Git.GitHubRepo, github.Token())
	if err != nil {
		ds.GitHub = &model.GitHubInfo{Note: "skipped: " + err.Error()}
		return
	}
	ds.GitHub = gh
}

// FindTargets decides between one report and one report per dataset.
// mode is "auto", "single" or "multi".
func FindTargets(root, mode string) ([]Target, bool) {
	single := []Target{{Name: filepath.Base(root), Root: root}}
	if mode == "single" || (mode != "multi" && isRepo(root)) {
		return single, false
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return single, false
	}
	var children []string
	repos := 0
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(root, e.Name())
		if isRepo(p) {
			repos++
			children = append(children, p)
		} else if mode == "multi" {
			children = append(children, p)
		}
	}
	if mode != "multi" && repos < 2 {
		return single, false
	}
	sort.Strings(children)
	var targets []Target
	for _, c := range children {
		targets = append(targets, Target{Name: filepath.Base(c), Root: c})
	}
	// Everything else under the root (loose files, folders that are not
	// repos) is reported together so nothing is left out.
	if hasOtherFiles(root, children) {
		targets = append(targets, Target{Name: filepath.Base(root) + " (other files)", Root: root, Skip: children})
	}
	return targets, true
}

func isRepo(p string) bool {
	for _, v := range []string{".git", ".hg", ".svn"} {
		if _, err := os.Stat(filepath.Join(p, v)); err == nil {
			return true
		}
	}
	return false
}

func hasOtherFiles(root string, children []string) bool {
	taken := map[string]bool{}
	for _, c := range children {
		taken[c] = true
	}
	entries, _ := os.ReadDir(root)
	for _, e := range entries {
		p := filepath.Join(root, e.Name())
		if taken[p] || (e.IsDir() && strings.HasPrefix(e.Name(), ".")) {
			continue
		}
		return true
	}
	return false
}

// freshDir creates a new folder under out, never reusing an earlier run's
// folder, so old results can't end up in a new zip.
func freshDir(out, name string) (string, error) {
	for i := 1; ; i++ {
		p := filepath.Join(out, name)
		if i > 1 {
			p = filepath.Join(out, fmt.Sprintf("%s-%d", name, i))
		}
		err := os.Mkdir(p, 0o755)
		if err == nil {
			return p, nil
		}
		if !os.IsExist(err) {
			return "", err
		}
	}
}

func deriveSeed(ds *model.Dataset) int64 {
	h := fnv.New64a()
	fmt.Fprint(h, ds.Name, len(ds.Files))
	for _, f := range ds.Files {
		fmt.Fprint(h, f.Path, f.Size)
	}
	s := int64(h.Sum64() & 0x7fffffffffffffff)
	if s == 0 {
		s = 1
	}
	return s
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case r == ' ' || r == '(' || r == ')':
			b.WriteRune('-')
		default:
			if r > 127 {
				b.WriteRune(r)
			} else {
				b.WriteRune('-')
			}
		}
	}
	out := strings.Trim(b.String(), "-.")
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	if out == "" {
		return "dataset"
	}
	return out
}
