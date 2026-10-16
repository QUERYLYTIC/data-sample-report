package scan

import (
	"encoding/csv"
	"fmt"
	"html/template"
	"os"
	"path/filepath"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/report"
)

// writeSummary writes summary.csv and summary.html for a multi-dataset run.
func writeSummary(runDir string, res *Result) error {
	f, err := os.Create(filepath.Join(runDir, "summary.csv"))
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	head := []string{"dataset", "folder", "files", "bytes", "eligible_files", "sampled_items"}
	for _, t := range model.Types {
		head = append(head, string(t)+"_eligible", string(t)+"_sampled", string(t)+"_unit")
	}
	w.Write(head)
	type row struct {
		Name, Folder string
		Files        int
		Size         string
		Items        int
		Cells        []string
	}
	var rows []row
	for _, d := range res.Datasets {
		m := d.Meta
		folder, _ := filepath.Rel(runDir, d.Dir)
		rec := []string{d.Name, folder, fmt.Sprint(m.Totals.Files), fmt.Sprint(m.Totals.Bytes), fmt.Sprint(m.Totals.EligibleFiles), fmt.Sprint(m.Sample.Items)}
		var cells []string
		for _, t := range model.Types {
			var g *report.Group
			for _, x := range m.Groups {
				if x.Type == t && x.Unit == model.DefaultUnit(t) {
					g = x
				}
			}
			if g == nil {
				rec = append(rec, "0", "0", string(model.DefaultUnit(t)))
				cells = append(cells, "")
				continue
			}
			rec = append(rec, fmt.Sprint(g.EligibleUnits), fmt.Sprint(g.SampledUnits), string(g.Unit))
			if g.EligibleUnits > 0 {
				cells = append(cells, report.Units(g.SampledUnits, g.Unit)+" of "+report.Units(g.EligibleUnits, g.Unit))
			} else {
				cells = append(cells, "")
			}
		}
		w.Write(rec)
		rows = append(rows, row{d.Name, filepath.ToSlash(folder), m.Totals.Files, report.Bytes(m.Totals.Bytes), m.Sample.Items, cells})
	}
	w.Flush()
	f.Close()
	if err := w.Error(); err != nil {
		return err
	}
	h, err := os.Create(filepath.Join(runDir, "summary.html"))
	if err != nil {
		return err
	}
	defer h.Close()
	var types []string
	for _, t := range model.Types {
		types = append(types, string(t))
	}
	return summaryTmpl.Execute(h, map[string]any{"Rows": rows, "Types": types, "Brand": report.Brand, "Version": report.ToolVersion})
}

var summaryTmpl = template.Must(template.New("s").Parse(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Data sample summary</title>
<style>body{margin:0;background:#fbfcfd;color:#0b0c0f;font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif}main{max-width:1280px;margin:0 auto;padding:36px 24px}
.brand{font-weight:700;letter-spacing:.08em;font-size:13px;color:#1d6ef2}h1{font-size:26px;font-weight:600;margin:6px 0 18px}
table{border-collapse:collapse;width:100%;background:#fff;border:1px solid #e4e7ec}th,td{padding:7px 10px;border-bottom:1px solid #e4e7ec;text-align:left;white-space:nowrap}th{font-size:12px;color:#5b6170;text-transform:uppercase;background:#f6f7f9}td.n{text-align:right}a{color:#1d6ef2}p{color:#5b6170}</style></head>
<body><main><div class="brand">{{.Brand}}</div><h1>Data sample summary</h1><p>One row per dataset. Each column shows sampled of what can be sampled. Open a dataset's report for details.</p>
<div style="overflow-x:auto"><table><tr><th>Dataset</th><th class="n">Files</th><th class="n">Size</th><th class="n">Sample items</th>{{range .Types}}<th class="n">{{.}}</th>{{end}}</tr>
{{range .Rows}}<tr><td><a href="{{.Folder}}/report.html">{{.Name}}</a></td><td class="n">{{.Files}}</td><td class="n">{{.Size}}</td><td class="n">{{.Items}}</td>{{range .Cells}}<td class="n">{{.}}</td>{{end}}</tr>{{end}}
</table></div><p>Made with data-sample-report {{.Version}}. Review everything before sending.</p></main></body></html>`))
