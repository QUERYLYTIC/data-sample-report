package report

import (
	"fmt"
	"path/filepath"
	"strconv"

	"github.com/xuri/excelize/v2"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// WriteXLSX writes report.xlsx with Summary, Types, Inventory, Sample and
// Privacy sheets. Big sheets are streamed so large datasets stay fast.
func WriteXLSX(dir string, m *Metadata) error {
	x := excelize.NewFile()
	defer x.Close()
	// CODERCOPS navy for the title and the header rows.
	bold, _ := x.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 14, Color: "0D3A6E"}})
	head, _ := x.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"0D3A6E"}, Pattern: 1}})

	x.SetSheetName("Sheet1", "Summary")
	rows := [][]any{
		{m.Tool.Brand + " data sample report"},
		{"Dataset", m.Dataset.Name},
		{"Names masked", yesNo(m.Dataset.NamesMasked)},
		{"Made", m.Tool.Generated},
		{"Tool", m.Tool.Name + " " + m.Tool.Version},
		{"Sample seed", strconv.FormatInt(m.Seed, 10)},
		{"Files", m.Totals.Files},
		{"Total bytes", m.Totals.Bytes},
		{"Files that can be sampled", m.Totals.EligibleFiles},
		{"Items in the sample", m.Sample.Items},
		{"Items cut to fit", m.Sample.Cuts},
		{},
		{"Type", "Unit", "Files", "All units", "Units that can be sampled", "Target (10%)", "Sampled units", "Sampled share of what can be sampled (%)"},
	}
	for _, g := range m.Groups {
		rows = append(rows, []any{string(g.Type), string(g.Unit), g.Files, g.Units, g.EligibleUnits, g.TargetUnits, g.SampledUnits, g.Percent})
	}
	if m.Git != nil {
		rows = append(rows, []any{}, []any{"Git"},
			[]any{"Commits", m.Git.Commits}, []any{"Merges", m.Git.Merges}, []any{"Contributors", m.Git.Contributors},
			[]any{"Active months", m.Git.ActiveMonths}, []any{"First commit", m.Git.FirstCommit}, []any{"Last commit", m.Git.LastCommit})
	}
	if m.GitHub != nil && m.GitHub.Note == "" {
		rows = append(rows, []any{}, []any{"GitHub"},
			[]any{"Pull requests merged", m.GitHub.PullRequestsMerged}, []any{"Pull requests closed", m.GitHub.PullRequestsClosed},
			[]any{"Pull requests open", m.GitHub.PullRequestsOpen}, []any{"Issues closed", m.GitHub.IssuesClosed}, []any{"Issues open", m.GitHub.IssuesOpen})
	}
	if m.AI != nil && m.AI.Text != "" {
		rows = append(rows, []any{}, []any{"Description (AI, from names and counts)", m.AI.Text})
	}
	for _, n := range m.Sample.Notes {
		rows = append(rows, []any{"Note", n})
	}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		x.SetSheetRow("Summary", cell, &r)
	}
	x.SetCellStyle("Summary", "A1", "A1", bold)
	x.SetCellStyle("Summary", "A13", "H13", head)
	x.SetColWidth("Summary", "A", "A", 34)
	x.SetColWidth("Summary", "B", "H", 18)

	// Subtypes.
	x.NewSheet("Kinds")
	kinds := [][]any{{"Type", "Unit", "Kind", "Files", "Bytes", "Units", "Units that can be sampled", "Sampled units"}}
	for _, g := range m.Groups {
		for _, s := range g.Subtypes {
			kinds = append(kinds, []any{string(g.Type), string(g.Unit), s.Name, s.Files, s.Bytes, s.Units, s.EligibleUnits, s.SampledUnits})
		}
	}
	for i, r := range kinds {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		x.SetSheetRow("Kinds", cell, &r)
	}
	x.SetCellStyle("Kinds", "A1", "H1", head)
	x.SetColWidth("Kinds", "A", "H", 16)

	if err := streamSheet(x, "Inventory", InventoryHeader, head, len(m.Files), func(i int) []any {
		row := InventoryRow(m.Files[i])
		out := make([]any, len(row))
		for j, v := range row {
			out[j] = v
		}
		out[3] = m.Files[i].Size
		out[7] = m.Files[i].Units
		out[11] = m.Files[i].SampleUnits
		return out
	}); err != nil {
		return err
	}

	var sampled []*model.File
	for _, f := range m.Files {
		if f.Sampled {
			sampled = append(sampled, f)
		}
	}
	if err := streamSheet(x, "Sample", []string{"path", "sample_path", "type", "subtype", "unit", "units_in_file", "units_taken", "whole_or_cut", "range"}, head, len(sampled), func(i int) []any {
		f := sampled[i]
		kind := "whole"
		if f.Slice != "" {
			kind = "cut"
		}
		return []any{f.Path, f.SamplePath, string(f.Type), f.Subtype, string(f.Unit), f.Units, f.SampleUnits, kind, f.Slice}
	}); err != nil {
		return err
	}

	type prow struct{ kind, path, what string }
	var priv []prow
	for _, s := range m.Privacy.SecretFiles {
		priv = append(priv, prow{"secret (kept out of sample)", s.Path, fmt.Sprint(s.Rules)})
	}
	for _, p := range m.Privacy.PersonalData {
		priv = append(priv, prow{"personal data in sample", p.Path, kvText(p.Counts)})
	}
	if err := streamSheet(x, "Privacy", []string{"finding", "path", "details"}, head, len(priv), func(i int) []any {
		return []any{priv[i].kind, priv[i].path, priv[i].what}
	}); err != nil {
		return err
	}
	return x.SaveAs(filepath.Join(dir, "report.xlsx"))
}

func streamSheet(x *excelize.File, name string, header []string, style, n int, row func(int) []any) error {
	if _, err := x.NewSheet(name); err != nil {
		return err
	}
	sw, err := x.NewStreamWriter(name)
	if err != nil {
		return err
	}
	sw.SetColWidth(1, 1, 48)
	sw.SetColWidth(2, len(header), 16)
	h := make([]any, len(header))
	for i, v := range header {
		h[i] = excelize.Cell{Value: v, StyleID: style}
	}
	if err := sw.SetRow("A1", h); err != nil {
		return err
	}
	const maxRows = 1048575 // Excel's limit, minus the header
	for i := 0; i < n && i < maxRows; i++ {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := sw.SetRow(cell, row(i)); err != nil {
			return err
		}
	}
	return sw.Flush()
}
