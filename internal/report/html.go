package report

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/QUERYLYTIC/data-sample-report/internal/brand"
	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

var funcs = template.FuncMap{
	"bytes":     Bytes,
	"thousands": func(n int) string { return Thousands(int64(n)) },
	"units":     func(v float64, u model.Unit) string { return Units(v, u) },
	"pct": func(a, b float64) string {
		if b == 0 {
			return "0"
		}
		return fmt.Sprintf("%.1f", 100*a/b)
	},
	"bar": func(a, b float64) string {
		if b <= 0 {
			return "0"
		}
		w := 100 * a / b
		if w > 100 {
			w = 100
		}
		return fmt.Sprintf("%.2f", w)
	},
	"title": func(t model.Type) string {
		s := string(t)
		if s == "cad" {
			return "CAD"
		}
		return strings.ToUpper(s[:1]) + s[1:]
	},
	"top": func(list []*Sub, n int) []*Sub {
		if len(list) > n {
			return list[:n]
		}
		return list
	},
	"maxUnits": func(list []*Sub) float64 {
		m := 0.0
		for _, s := range list {
			if s.Units > m {
				m = s.Units
			}
		}
		return m
	},
	"kv": func(m map[string]int) string {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s: %d", strings.ReplaceAll(k, "_", " "), m[k]))
		}
		return strings.Join(parts, ", ")
	},
	"files": func(n int) string {
		if n == 1 {
			return "1 file"
		}
		return Thousands(int64(n)) + " files"
	},
	"join":  strings.Join,
	"date":  func(s string) string { return strings.SplitN(s, "T", 2)[0] },
	"first": func(n int, s []SecretRef) []SecretRef { return s[:min(n, len(s))] },
	"firstPII": func(n int, s []PIIRef) []PIIRef {
		return s[:min(n, len(s))]
	},
	"more": func(n, total int) int { return total - n },
}

// css adds the report layout to the shared CODERCOPS dark theme.
var css = brand.DarkCSS + `
main{max-width:1080px;margin:0 auto;padding:32px 24px 64px}
header.head{display:flex;justify-content:space-between;align-items:flex-end;gap:16px;border-bottom:1px solid var(--line);padding:22px 0 18px;margin-bottom:24px;flex-wrap:wrap}
h1{font-size:28px;margin:0 0 4px;font-weight:600}h2{font-size:19px;margin:36px 0 12px;font-weight:600}h3{font-size:15px;margin:20px 0 8px}
.small{font-size:13px}
.cards{display:grid;grid-template-columns:repeat(auto-fit,minmax(170px,1fr));gap:12px}
.card{background:var(--panel);border:1px solid var(--line);border-radius:12px;padding:14px 16px}
.card b{display:block;font-size:22px;font-weight:600;margin-top:2px;color:#f3f6fa}
.ai{background:var(--panel);border:1px solid var(--line);border-left:3px solid var(--glow);border-radius:8px;padding:12px 16px}
.grid2{display:grid;grid-template-columns:1fr 1fr;gap:16px}@media(max-width:760px){.grid2{grid-template-columns:1fr}}
footer{margin-top:48px;padding-top:16px;border-top:1px solid var(--line);color:var(--muted);font-size:13px}
@media print{.card b{color:#0b0c0f}}
`

var page = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<link rel="icon" href="` + brand.IconURI() + `">
<title>{{.Dataset.Name}} · data sample report</title><style>` + css + `</style></head><body><main>
<img class="banner" src="` + brand.BannerURI() + `" alt="{{.Tool.Brand}}">
<header class="head"><div><h1>Data sample report</h1>
<div class="muted">{{.Dataset.Name}}{{if .Dataset.NamesMasked}} <span class="pill">names masked</span>{{end}}</div></div>
<div class="muted small">Made {{date .Tool.Generated}} with {{.Tool.Name}} {{.Tool.Version}}<br>Sample seed {{.Seed}}</div></header>

<div class="cards">
<div class="card"><span class="muted small">Files</span><b>{{thousands .Totals.Files}}</b></div>
<div class="card"><span class="muted small">Total size</span><b>{{bytes .Totals.Bytes}}</b></div>
<div class="card"><span class="muted small">Can be sampled</span><b>{{thousands .Totals.EligibleFiles}}</b></div>
<div class="card"><span class="muted small">Items in the sample</span><b>{{thousands .Sample.Items}}</b></div>
</div>

{{if .AI}}{{if .AI.Text}}<h2>Description</h2><div class="ai">{{.AI.Text}}</div><p class="muted small">Written by AI from names and counts only.</p>{{end}}{{end}}

<h2>The 10% sample by type</h2>
<table><tr><th>Type</th><th>Unit</th><th class="n">All</th><th class="n">Can be sampled</th><th class="n">Sampled</th><th class="n">Share</th><th style="width:22%"></th></tr>
{{range .Groups}}<tr><td>{{title .Type}}</td><td class="muted">{{.Unit}}</td><td class="n">{{units .Units .Unit}}</td><td class="n">{{units .EligibleUnits .Unit}}</td><td class="n">{{units .SampledUnits .Unit}}</td><td class="n">{{printf "%.2f" .Percent}}%</td><td><div class="bar"><i style="width:{{bar .Percent 10}}%"></i></div></td></tr>
{{end}}</table>
<p class="muted small">The bar fills when a type reaches its 10%. Tokens are o200k_base. Files are taken whole where possible; when a whole file would pass 10%, part of it is taken instead.</p>
{{range .Sample.Notes}}<div class="note">{{.}}</div>{{end}}

<h2>What the data holds</h2>
<div class="grid2">{{range .Groups}}{{if .Subtypes}}<div><h3>{{title .Type}} <span class="muted small">({{.Unit}})</span></h3>
<table>{{$max := maxUnits .Subtypes}}{{$u := .Unit}}{{range top .Subtypes 10}}<tr><td>{{.Name}}</td><td class="n">{{files .Files}}</td><td class="n">{{units .Units $u}}</td><td style="width:30%"><div class="bar"><i style="width:{{bar .Units $max}}%"></i></div></td></tr>{{end}}</table></div>{{end}}{{end}}</div>

{{if .Code}}<h2>Code</h2>
<div class="cards"><div class="card"><span class="muted small">Test files</span><b>{{thousands .Code.TestFiles}}</b></div>
<div class="card"><span class="muted small">Dependency manifests</span><b>{{len .Code.Manifests}}</b></div>
<div class="card"><span class="muted small">License files</span><b>{{len .Code.Licenses}}</b></div></div>
{{if .Code.Licenses}}<h3>Licenses found</h3><table>{{range .Code.Licenses}}<tr><td><code>{{.Path}}</code></td><td>{{.License}}</td></tr>{{end}}</table>{{end}}
{{end}}

{{if .Git}}<h2>Git history</h2>
{{if .Git.Note}}<p class="muted">{{.Git.Note}}</p>{{end}}
<div class="cards"><div class="card"><span class="muted small">Commits</span><b>{{thousands .Git.Commits}}</b></div>
<div class="card"><span class="muted small">Merges</span><b>{{thousands .Git.Merges}}</b></div>
<div class="card"><span class="muted small">Contributors</span><b>{{thousands .Git.Contributors}}</b></div>
<div class="card"><span class="muted small">Active months</span><b>{{thousands .Git.ActiveMonths}}</b></div>
<div class="card"><span class="muted small">First and last commit</span><b style="font-size:16px">{{.Git.FirstCommit}} to {{.Git.LastCommit}}</b></div>
<div class="card"><span class="muted small">Branches and tags</span><b style="font-size:16px">{{.Git.LocalBranches}} local, {{.Git.RemoteBranches}} remote, {{.Git.Tags}} tags</b></div></div>{{end}}
{{if .GitHub}}<h3>GitHub</h3>{{if .GitHub.Note}}<p class="muted">{{.GitHub.Note}}</p>{{else}}
<table><tr><th>Pull requests</th><th class="n">Merged</th><th class="n">Closed</th><th class="n">Open</th><th>Issues</th><th class="n">Closed</th><th class="n">Open</th></tr>
<tr><td></td><td class="n">{{thousands .GitHub.PullRequestsMerged}}</td><td class="n">{{thousands .GitHub.PullRequestsClosed}}</td><td class="n">{{thousands .GitHub.PullRequestsOpen}}</td><td></td><td class="n">{{thousands .GitHub.IssuesClosed}}</td><td class="n">{{thousands .GitHub.IssuesOpen}}</td></tr></table>{{end}}{{end}}

<h2>Privacy checks</h2>
{{if .Privacy.SecretFiles}}<p><span class="pill warn">{{len .Privacy.SecretFiles}} files with secrets</span> These were kept out of the sample. Only the rule that matched is listed, never the value.</p>
<table>{{range first 40 .Privacy.SecretFiles}}<tr><td><code>{{.Path}}</code></td><td class="muted">{{join .Rules ", "}}</td></tr>{{end}}</table>
{{if gt (len .Privacy.SecretFiles) 40}}<p class="muted small">{{more 40 (len .Privacy.SecretFiles)}} more in metadata.json.</p>{{end}}
{{else}}<p class="muted">No secrets were found.</p>{{end}}
{{if .Privacy.PersonalData}}<p><span class="pill warn">Personal data in the sample</span> Nothing was changed. Check these files before sending: {{kv .Privacy.PIITotals}}.</p>
<table>{{range firstPII 40 .Privacy.PersonalData}}<tr><td><code>{{.Path}}</code></td><td class="muted">{{kv .Counts}}</td></tr>{{end}}</table>
{{if gt (len .Privacy.PersonalData) 40}}<p class="muted small">{{more 40 (len .Privacy.PersonalData)}} more in metadata.json.</p>{{end}}
{{else}}<p class="muted">No personal data (emails, phone numbers, card numbers, public IP addresses, GPS locations) was found in the sample.</p>{{end}}

<h2>Left out of the sample</h2>
{{if .Excluded}}<table><tr><th>Reason</th><th class="n">Files</th><th class="n">Size</th></tr>{{range .Excluded}}<tr><td>{{.Name}}</td><td class="n">{{thousands .Files}}</td><td class="n">{{bytes .Bytes}}</td></tr>{{end}}</table>
{{if .Duplicates.Files}}<p class="muted small">{{thousands .Duplicates.Files}} duplicate copies in {{thousands .Duplicates.Groups}} groups ({{bytes .Duplicates.Bytes}}). One copy of each can be sampled.</p>{{end}}
{{else}}<p class="muted">Every file could be sampled.</p>{{end}}

<div class="grid2"><div><h2>Top-level folders</h2><table>{{range top2 .Folders 15}}<tr><td><code>{{.Name}}</code></td><td class="n">{{thousands .Files}}</td><td class="n">{{bytes .Bytes}}</td></tr>{{end}}</table></div>
<div><h2>File sizes</h2><table>{{range .SizeBands}}<tr><td>{{.Name}}</td><td class="n">{{thousands .Files}}</td><td class="n">{{bytes .Bytes}}</td></tr>{{end}}</table>
{{if .Modified.Oldest}}<p class="muted small">Files last changed between {{date .Modified.Oldest}} and {{date .Modified.Newest}}.</p>{{end}}</div></div>

<h2>Largest files</h2><table>{{range .Largest}}<tr><td><code>{{.Path}}</code></td><td class="muted">{{.Type}}</td><td class="n">{{bytes .Size}}</td></tr>{{end}}</table>

{{if .Notes}}<h2>Notes</h2>{{range .Notes}}<div class="note">{{.}}</div>{{end}}{{end}}
{{if .Errors}}<h2>Files that could not be read</h2><table>{{range .Errors}}<tr><td><code>{{.}}</code></td></tr>{{end}}</table>{{end}}

<footer>{{.Tool.Brand}} · {{.Tool.Name}} {{.Tool.Version}}. The tool ran on the owner's computer and uploaded nothing. inventory.csv lists every file; sample-index.csv lists what was taken.</footer>
</main></body></html>`

var pageTmpl = template.Must(template.New("report").Funcs(funcs).Funcs(template.FuncMap{
	"top2": func(list []*Count, n int) []*Count { return list[:min(n, len(list))] },
}).Parse(page))

// WriteHTML writes report.html.
func WriteHTML(dir string, m *Metadata) error {
	f, err := os.Create(filepath.Join(dir, "report.html"))
	if err != nil {
		return err
	}
	if err := pageTmpl.Execute(f, m); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
