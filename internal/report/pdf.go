package report

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"

	"github.com/QUERYLYTIC/data-sample-report/internal/brand"
	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

type pdfDoc struct {
	*fpdf.Fpdf
	w float64 // usable width
}

const (
	pdfMargin = 16.0
	pdfLine   = 5.6
)

// WritePDF writes report.pdf, a printable summary.
func WritePDF(dir string, m *Metadata) error {
	f := fpdf.New("P", "mm", "A4", "")
	f.AddUTF8FontFromBytes("go", "", goregular.TTF)
	f.AddUTF8FontFromBytes("go", "B", gobold.TTF)
	f.SetMargins(pdfMargin, pdfMargin, pdfMargin)
	f.SetAutoPageBreak(true, 18)
	pw, _ := f.GetPageSize()
	d := &pdfDoc{f, pw - 2*pdfMargin}
	f.SetFooterFunc(func() {
		f.SetY(-12)
		f.SetFont("go", "", 8)
		f.SetTextColor(13, 58, 110)
		f.CellFormat(0, 4, fmt.Sprintf("%s · %s %s · page %d", m.Tool.Brand, m.Tool.Name, m.Tool.Version, f.PageNo()), "", 0, "C", false, 0, "")
	})
	f.AddPage()

	// CODERCOPS banner across the top of the first page.
	f.RegisterImageOptionsReader("banner", fpdf.ImageOptions{ImageType: "JPG"}, bytes.NewReader(brand.Banner))
	bannerH := d.w * 300 / 1200
	f.ImageOptions("banner", pdfMargin, pdfMargin, d.w, bannerH, false, fpdf.ImageOptions{ImageType: "JPG"}, 0, "")
	f.SetY(pdfMargin + bannerH + 6)
	f.SetTextColor(13, 58, 110)
	f.SetFont("go", "B", 20)
	f.CellFormat(0, 10, "Data sample report", "", 1, "L", false, 0, "")
	f.SetFont("go", "", 10)
	name := m.Dataset.Name
	if m.Dataset.NamesMasked {
		name += " (names masked)"
	}
	d.muted(fmt.Sprintf("%s · made %s · sample seed %d", name, strings.SplitN(m.Tool.Generated, "T", 2)[0], m.Seed))
	f.Ln(3)

	d.table([]string{"Files", "Total size", "Can be sampled", "Items in sample"}, [][]string{{
		Thousands(int64(m.Totals.Files)), Bytes(m.Totals.Bytes), Thousands(int64(m.Totals.EligibleFiles)), Thousands(int64(m.Sample.Items)),
	}}, []float64{1, 1, 1, 1}, nil)

	if m.AI != nil && m.AI.Text != "" {
		d.heading("Description")
		d.para(m.AI.Text)
		d.muted("Written by AI from names and counts only.")
	}

	d.heading("The 10% sample by type")
	var rows [][]string
	for _, g := range m.Groups {
		rows = append(rows, []string{typeTitle(g.Type), string(g.Unit), Units(g.Units, g.Unit), Units(g.EligibleUnits, g.Unit), Units(g.SampledUnits, g.Unit), fmt.Sprintf("%.2f%%", g.Percent)})
	}
	d.table([]string{"Type", "Unit", "All", "Can be sampled", "Sampled", "Share"}, rows, []float64{1.2, 1, 1.3, 1.4, 1.3, 0.9}, []bool{false, false, true, true, true, true})
	d.muted("Tokens are o200k_base. Files are taken whole where possible; when a whole file would pass 10%, part of it is taken instead.")
	for _, n := range m.Sample.Notes {
		d.para("Note: " + n)
	}

	d.heading("What the data holds")
	for _, g := range m.Groups {
		if len(g.Subtypes) == 0 {
			continue
		}
		var rows [][]string
		for i, s := range g.Subtypes {
			if i == 8 {
				break
			}
			rows = append(rows, []string{s.Name, Thousands(int64(s.Files)), Units(s.Units, g.Unit)})
		}
		d.sub(fmt.Sprintf("%s (%s)", typeTitle(g.Type), g.Unit))
		d.table([]string{"Kind", "Files", strings.ToUpper(string(g.Unit)[:1]) + string(g.Unit)[1:]}, rows, []float64{2, 1, 1}, []bool{false, true, true})
	}

	if m.Git != nil {
		d.heading("Git history")
		if m.Git.Note != "" {
			d.muted(m.Git.Note)
		}
		d.table([]string{"Commits", "Merges", "Contributors", "Active months", "First commit", "Last commit"}, [][]string{{
			Thousands(int64(m.Git.Commits)), Thousands(int64(m.Git.Merges)), Thousands(int64(m.Git.Contributors)),
			Thousands(int64(m.Git.ActiveMonths)), m.Git.FirstCommit, m.Git.LastCommit,
		}}, []float64{1, 1, 1, 1, 1.2, 1.2}, nil)
	}
	if m.GitHub != nil {
		d.sub("GitHub")
		if m.GitHub.Note != "" {
			d.muted(m.GitHub.Note)
		} else {
			d.table([]string{"PRs merged", "PRs closed", "PRs open", "Issues closed", "Issues open"}, [][]string{{
				Thousands(int64(m.GitHub.PullRequestsMerged)), Thousands(int64(m.GitHub.PullRequestsClosed)), Thousands(int64(m.GitHub.PullRequestsOpen)),
				Thousands(int64(m.GitHub.IssuesClosed)), Thousands(int64(m.GitHub.IssuesOpen)),
			}}, []float64{1, 1, 1, 1, 1}, nil)
		}
	}

	d.heading("Privacy checks")
	if n := len(m.Privacy.SecretFiles); n > 0 {
		d.para(fmt.Sprintf("%d files with secrets were kept out of the sample. Only the matching rule is listed.", n))
		var rows [][]string
		for i, s := range m.Privacy.SecretFiles {
			if i == 25 {
				rows = append(rows, []string{fmt.Sprintf("... %d more in metadata.json", n-25), ""})
				break
			}
			rows = append(rows, []string{s.Path, strings.Join(s.Rules, ", ")})
		}
		d.table([]string{"File", "Rule"}, rows, []float64{2.2, 1}, nil)
	} else {
		d.muted("No secrets were found.")
	}
	if n := len(m.Privacy.PersonalData); n > 0 {
		d.para("Personal data was found in the sample. Nothing was changed; check these files before sending.")
		var rows [][]string
		for i, p := range m.Privacy.PersonalData {
			if i == 25 {
				rows = append(rows, []string{fmt.Sprintf("... %d more in metadata.json", n-25), ""})
				break
			}
			rows = append(rows, []string{p.Path, kvText(p.Counts)})
		}
		d.table([]string{"Sampled file", "Found"}, rows, []float64{2, 1.2}, nil)
	} else {
		d.muted("No personal data was found in the sample.")
	}

	d.heading("Left out of the sample")
	if len(m.Excluded) == 0 {
		d.muted("Every file could be sampled.")
	} else {
		var rows [][]string
		for _, c := range m.Excluded {
			rows = append(rows, []string{c.Name, Thousands(int64(c.Files)), Bytes(c.Bytes)})
		}
		d.table([]string{"Reason", "Files", "Size"}, rows, []float64{2, 1, 1}, []bool{false, true, true})
	}

	d.heading("Largest files")
	rows = nil
	for i, l := range m.Largest {
		if i == 12 {
			break
		}
		rows = append(rows, []string{l.Path, string(l.Type), Bytes(l.Size)})
	}
	d.table([]string{"File", "Type", "Size"}, rows, []float64{3, 0.8, 0.8}, []bool{false, false, true})

	if len(m.Notes) > 0 {
		d.heading("Notes")
		for _, n := range m.Notes {
			d.para(n)
		}
	}
	return f.OutputFileAndClose(filepath.Join(dir, "report.pdf"))
}

func typeTitle(t model.Type) string {
	if t == model.CAD {
		return "CAD"
	}
	s := string(t)
	return strings.ToUpper(s[:1]) + s[1:]
}

func kvText(m map[string]int) string { return funcs["kv"].(func(map[string]int) string)(m) }

func (d *pdfDoc) heading(s string) {
	d.Ln(4)
	if _, y := d.GetXY(); y > 250 {
		d.AddPage()
	}
	d.SetFont("go", "B", 13)
	d.SetTextColor(13, 58, 110)
	d.CellFormat(0, 8, s, "", 1, "L", false, 0, "")
	d.SetTextColor(11, 12, 15)
	d.SetFont("go", "", 10)
}

func (d *pdfDoc) sub(s string) {
	d.Ln(1)
	d.SetFont("go", "B", 10.5)
	d.CellFormat(0, 6, s, "", 1, "L", false, 0, "")
	d.SetFont("go", "", 10)
}

func (d *pdfDoc) para(s string) {
	d.SetFont("go", "", 10)
	d.SetTextColor(11, 12, 15)
	d.MultiCell(0, pdfLine, s, "", "L", false)
	d.Ln(1)
}

func (d *pdfDoc) muted(s string) {
	d.SetFont("go", "", 9)
	d.SetTextColor(91, 97, 112)
	d.MultiCell(0, 4.8, s, "", "L", false)
	d.SetTextColor(11, 12, 15)
	d.SetFont("go", "", 10)
	d.Ln(1)
}

// fit shortens s with an ellipsis so it fits in width w.
func (d *pdfDoc) fit(s string, w float64) string {
	if d.GetStringWidth(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && d.GetStringWidth("…"+string(r)) > w {
		r = r[1:]
	}
	return "…" + string(r)
}

// table draws a simple ruled table; weights set relative column widths and
// right marks right-aligned (numeric) columns.
func (d *pdfDoc) table(head []string, rows [][]string, weights []float64, right []bool) {
	total := 0.0
	for _, w := range weights {
		total += w
	}
	widths := make([]float64, len(weights))
	for i, w := range weights {
		widths[i] = d.w * w / total
	}
	align := func(i int) string {
		if right != nil && i < len(right) && right[i] {
			return "R"
		}
		return "L"
	}
	d.SetFont("go", "B", 8.5)
	d.SetFillColor(13, 58, 110)
	d.SetDrawColor(215, 222, 232)
	d.SetTextColor(255, 255, 255)
	for i, h := range head {
		d.CellFormat(widths[i], 7, " "+strings.ToUpper(h)+" ", "B", 0, align(i), true, 0, "")
	}
	d.Ln(-1)
	d.SetFont("go", "", 9.5)
	d.SetTextColor(11, 12, 15)
	for _, row := range rows {
		if _, y := d.GetXY(); y > 270 {
			d.AddPage()
		}
		for i, c := range row {
			if i >= len(widths) {
				break
			}
			d.CellFormat(widths[i], 6.5, " "+d.fit(c, widths[i]-3)+" ", "B", 0, align(i), false, 0, "")
		}
		d.Ln(-1)
	}
	d.Ln(2)
}
