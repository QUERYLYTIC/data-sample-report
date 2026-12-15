package scan

import (
	"github.com/QUERYLYTIC/data-sample-report/internal/ai"
	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/report"
)

// aiSummary holds only names and counts from the metadata: no paths below the
// top level, no file contents, no commit messages.
func aiSummary(m *report.Metadata) map[string]any {
	var groups []map[string]any
	for _, g := range m.Groups {
		var subs []map[string]any
		for i, s := range g.Subtypes {
			if i == 12 {
				break
			}
			subs = append(subs, map[string]any{"kind": s.Name, "files": s.Files, string(g.Unit): s.Units})
		}
		groups = append(groups, map[string]any{
			"type": g.Type, "unit": g.Unit, "files": g.Files, "units": g.Units,
			"units_that_can_be_sampled": g.EligibleUnits, "kinds": subs,
		})
	}
	var folders []map[string]any
	for i, f := range m.Folders {
		if i == 15 {
			break
		}
		folders = append(folders, map[string]any{"name": f.Name, "files": f.Files})
	}
	var left []map[string]any
	for _, e := range m.Excluded {
		left = append(left, map[string]any{"reason": e.Name, "files": e.Files})
	}
	s := map[string]any{
		"dataset_name":           m.Dataset.Name,
		"names_masked":           m.Dataset.NamesMasked,
		"total_files":            m.Totals.Files,
		"total_bytes":            m.Totals.Bytes,
		"by_type":                groups,
		"top_level_folders":      folders,
		"left_out_of_the_sample": left,
	}
	if m.Git != nil {
		s["git"] = map[string]any{"commits": m.Git.Commits, "merges": m.Git.Merges, "contributors": m.Git.Contributors,
			"first_commit": m.Git.FirstCommit, "last_commit": m.Git.LastCommit, "active_months": m.Git.ActiveMonths}
	}
	if m.GitHub != nil && m.GitHub.Note == "" {
		s["github"] = m.GitHub
	}
	if m.Code != nil {
		var lic []string
		for _, l := range m.Code.Licenses {
			lic = append(lic, l.License)
		}
		s["code"] = map[string]any{"test_files": m.Code.TestFiles, "dependency_manifests": len(m.Code.Manifests), "licenses": lic}
	}
	return s
}

func addAI(m *report.Metadata, opt *model.Options) {
	opt.Say("Asking " + opt.LLM + " for a short description (names and counts only)")
	text, err := ai.Describe(opt.LLM, opt.Model, aiSummary(m))
	if err != nil {
		m.AI = &report.AIInfo{Note: "skipped: " + err.Error()}
		return
	}
	m.AI = &report.AIInfo{Text: text}
}
