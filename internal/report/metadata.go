// Package report turns a scanned dataset into metadata.json, inventory.csv,
// the HTML, PDF and XLSX summaries and the final zip.
package report

import (
	"path"
	"sort"
	"strings"
	"time"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// Tool names and versions the build. Version is set from main.
var (
	ToolName    = "data-sample-report"
	ToolVersion = "dev"
	Brand       = "CODERCOPS"
)

// Metadata is the complete-data description written to metadata.json and used
// by every other report.
type Metadata struct {
	Tool       ToolInfo          `json:"tool"`
	Dataset    DatasetInfo       `json:"dataset"`
	SampleRate float64           `json:"sample_rate"`
	Seed       int64             `json:"seed"`
	Totals     Totals            `json:"totals"`
	Groups     []*Group          `json:"groups"`
	Excluded   []*Count          `json:"excluded"`
	Duplicates Duplicates        `json:"duplicates"`
	Extensions []*Count          `json:"extensions"`
	Folders    []*Count          `json:"top_level_folders"`
	SizeBands  []*Count          `json:"size_bands"`
	Modified   DateRange         `json:"modified"`
	Largest    []FileRef         `json:"largest_files"`
	Code       *CodeInfo         `json:"code,omitempty"`
	Git        *model.GitInfo    `json:"git,omitempty"`
	GitHub     *model.GitHubInfo `json:"github,omitempty"`
	AI         *AIInfo           `json:"ai_description,omitempty"`
	Privacy    Privacy           `json:"privacy"`
	Sample     SampleInfo        `json:"sample"`
	Notes      []string          `json:"notes,omitempty"`
	Errors     []string          `json:"errors,omitempty"`
	Files      []*model.File     `json:"files"`
}

type ToolInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Generated string `json:"generated_at"`
	Brand     string `json:"brand"`
}

type DatasetInfo struct {
	Name        string `json:"name"`
	NamesMasked bool   `json:"names_masked"`
	FFmpeg      bool   `json:"ffmpeg_available"`
}

type Totals struct {
	Files         int   `json:"files"`
	Bytes         int64 `json:"bytes"`
	EligibleFiles int   `json:"eligible_files"`
	EligibleBytes int64 `json:"eligible_bytes"`
	SampledFiles  int   `json:"sampled_files"`
	SampledBytes  int64 `json:"sampled_source_bytes"`
}

// Group is one type measured in one unit. A type normally has one group; files
// the analyser could not measure in the type's unit fall back to "files".
type Group struct {
	Type          model.Type `json:"type"`
	Unit          model.Unit `json:"unit"`
	Files         int        `json:"files"`
	Bytes         int64      `json:"bytes"`
	Units         float64    `json:"units"`
	EligibleFiles int        `json:"eligible_files"`
	EligibleUnits float64    `json:"eligible_units"`
	TargetUnits   float64    `json:"target_units"`
	SampledFiles  int        `json:"sampled_files"`
	SampledUnits  float64    `json:"sampled_units"`
	Percent       float64    `json:"sampled_percent_of_eligible"`
	Subtypes      []*Sub     `json:"subtypes"`
}

type Sub struct {
	Name          string  `json:"name"`
	Files         int     `json:"files"`
	Bytes         int64   `json:"bytes"`
	Units         float64 `json:"units"`
	EligibleUnits float64 `json:"eligible_units"`
	SampledUnits  float64 `json:"sampled_units"`
}

type Count struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

type Duplicates struct {
	Groups int   `json:"groups"`
	Files  int   `json:"extra_copies"`
	Bytes  int64 `json:"extra_bytes"`
}

type DateRange struct {
	Oldest string `json:"oldest,omitempty"`
	Newest string `json:"newest,omitempty"`
}

type FileRef struct {
	Path string     `json:"path"`
	Type model.Type `json:"type"`
	Size int64      `json:"size"`
}

// CodeInfo sums up code-specific facts across the dataset.
type CodeInfo struct {
	TestFiles  int           `json:"test_files"`
	TestTokens float64       `json:"test_tokens"`
	Manifests  []ManifestRef `json:"dependency_manifests"`
	Licenses   []LicenseRef  `json:"license_files"`
}

type ManifestRef struct {
	Path         string `json:"path"`
	Kind         string `json:"kind"`
	Dependencies int    `json:"dependencies"`
}

type LicenseRef struct {
	Path    string `json:"path"`
	License string `json:"license"`
}

type AIInfo struct {
	Text string `json:"text,omitempty"`
	Note string `json:"note,omitempty"`
}

type Privacy struct {
	SecretFiles  []SecretRef    `json:"secret_files"`
	PersonalData []PIIRef       `json:"personal_data_in_sample"`
	PIITotals    map[string]int `json:"personal_data_totals"`
}

type SecretRef struct {
	Path  string   `json:"path"`
	Rules []string `json:"rules"`
}

type PIIRef struct {
	Path   string         `json:"path"`
	Counts map[string]int `json:"counts"`
}

type SampleInfo struct {
	Items int      `json:"items"`
	Cuts  int      `json:"cut_files"`
	Notes []string `json:"notes,omitempty"`
}

// PII holds personal-data counts per sampled path, filled by the privacy step.
type PII map[string]map[string]int

// Build summarises a dataset.
func Build(ds *model.Dataset, masked, ffmpeg bool, pii PII, sampleNotes []string) *Metadata {
	m := &Metadata{
		Tool:       ToolInfo{ToolName, ToolVersion, time.Now().UTC().Format(time.RFC3339), Brand},
		Dataset:    DatasetInfo{Name: ds.Name, NamesMasked: masked, FFmpeg: ffmpeg},
		SampleRate: model.SampleRate,
		Seed:       ds.Seed,
		Git:        ds.Git,
		GitHub:     ds.GitHub,
		Notes:      ds.Notes,
		Errors:     ds.Errors,
		Files:      ds.Files,
		Privacy:    Privacy{SecretFiles: []SecretRef{}, PersonalData: []PIIRef{}, PIITotals: map[string]int{}},
	}
	if ds.AI != "" || ds.AINote != "" {
		m.AI = &AIInfo{Text: ds.AI, Note: ds.AINote}
	}

	groups := map[string]*Group{}
	subs := map[string]map[string]*Sub{}
	excluded := map[string]*Count{}
	exts := map[string]*Count{}
	folders := map[string]*Count{}
	bands := newBands()
	dupGroups := map[string]bool{}
	var oldest, newest time.Time

	for _, f := range ds.Files {
		m.Totals.Files++
		m.Totals.Bytes += f.Size
		key := string(f.Type) + "|" + string(f.Unit)
		g := groups[key]
		if g == nil {
			g = &Group{Type: f.Type, Unit: f.Unit}
			groups[key] = g
			subs[key] = map[string]*Sub{}
		}
		s := subs[key][f.Subtype]
		if s == nil {
			s = &Sub{Name: f.Subtype}
			subs[key][f.Subtype] = s
		}
		g.Files++
		g.Bytes += f.Size
		g.Units += f.Units
		s.Files++
		s.Bytes += f.Size
		s.Units += f.Units
		if f.Eligible() {
			m.Totals.EligibleFiles++
			m.Totals.EligibleBytes += f.Size
			g.EligibleFiles++
			g.EligibleUnits += f.Units
			s.EligibleUnits += f.Units
		} else {
			add(excluded, f.Excluded, f.Size)
			if f.Excluded == model.ExDuplicate {
				dupGroups[f.SHA256] = true
				m.Duplicates.Files++
				m.Duplicates.Bytes += f.Size
			}
			if len(f.SecretRules) > 0 {
				m.Privacy.SecretFiles = append(m.Privacy.SecretFiles, SecretRef{f.Path, f.SecretRules})
			}
		}
		if f.Sampled {
			m.Totals.SampledFiles++
			m.Totals.SampledBytes += f.Size
			g.SampledFiles++
			g.SampledUnits += f.SampleUnits
			s.SampledUnits += f.SampleUnits
			m.Sample.Items++
			if f.Slice != "" {
				m.Sample.Cuts++
			}
		}
		if f.Details != nil && f.Excluded != model.ExDuplicate {
			addCode(m, f)
		}
		e := extOf(f.Path)
		add(exts, e, f.Size)
		top := "(root)"
		if i := strings.IndexByte(f.Path, '/'); i >= 0 {
			top = f.Path[:i]
		}
		add(folders, top, f.Size)
		bands.add(f.Size)
		if !f.ModTime.IsZero() {
			if oldest.IsZero() || f.ModTime.Before(oldest) {
				oldest = f.ModTime
			}
			if f.ModTime.After(newest) {
				newest = f.ModTime
			}
		}
	}
	m.Duplicates.Groups = len(dupGroups)
	if !oldest.IsZero() {
		m.Modified = DateRange{oldest.Format(time.RFC3339), newest.Format(time.RFC3339)}
	}

	for key, g := range groups {
		g.TargetUnits = Target(g.Unit, g.EligibleUnits, g.EligibleFiles)
		if g.EligibleUnits > 0 {
			g.Percent = round2(100 * g.SampledUnits / g.EligibleUnits)
		}
		for _, s := range subs[key] {
			g.Subtypes = append(g.Subtypes, s)
		}
		sort.Slice(g.Subtypes, func(i, j int) bool {
			if g.Subtypes[i].Units != g.Subtypes[j].Units {
				return g.Subtypes[i].Units > g.Subtypes[j].Units
			}
			return g.Subtypes[i].Bytes > g.Subtypes[j].Bytes
		})
		m.Groups = append(m.Groups, g)
	}
	order := map[model.Type]int{}
	for i, t := range model.Types {
		order[t] = i
	}
	sort.Slice(m.Groups, func(i, j int) bool {
		a, b := m.Groups[i], m.Groups[j]
		if a.Type != b.Type {
			return order[a.Type] < order[b.Type]
		}
		return a.Unit < b.Unit
	})

	m.Excluded = sortedCounts(excluded, 0)
	m.Extensions = sortedCounts(exts, 60)
	m.Folders = sortedCounts(folders, 60)
	m.SizeBands = bands.list()

	largest := append([]*model.File(nil), ds.Files...)
	sort.Slice(largest, func(i, j int) bool { return largest[i].Size > largest[j].Size })
	for i := 0; i < len(largest) && i < 20; i++ {
		m.Largest = append(m.Largest, FileRef{largest[i].Path, largest[i].Type, largest[i].Size})
	}

	paths := make([]string, 0, len(pii))
	for p := range pii {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		m.Privacy.PersonalData = append(m.Privacy.PersonalData, PIIRef{p, pii[p]})
		for k, v := range pii[p] {
			m.Privacy.PIITotals[k] += v
		}
	}
	m.Sample.Notes = sampleNotes
	return m
}

func addCode(m *Metadata, f *model.File) {
	d := f.Details
	_, test := d["test"]
	kind, manifest := d["manifest"].(string)
	lic, hasLic := d["license"].(string)
	if !test && !manifest && !hasLic {
		return
	}
	if m.Code == nil {
		m.Code = &CodeInfo{Manifests: []ManifestRef{}, Licenses: []LicenseRef{}}
	}
	if test {
		m.Code.TestFiles++
		m.Code.TestTokens += f.Units
	}
	if manifest {
		n, _ := d["dependencies"].(int)
		m.Code.Manifests = append(m.Code.Manifests, ManifestRef{f.Path, kind, n})
	}
	if hasLic {
		m.Code.Licenses = append(m.Code.Licenses, LicenseRef{f.Path, lic})
	}
}

// Target is the number of units the sample aims for: 10% of the eligible
// units, and for whole-file units at least one file when any exist.
func Target(u model.Unit, eligibleUnits float64, eligibleFiles int) float64 {
	t := eligibleUnits * model.SampleRate
	if u == model.Files || u == model.Rows {
		t = float64(int64(t + 0.5))
		if t < 1 && eligibleUnits > 0 {
			t = 1
		}
	}
	return t
}

func add(m map[string]*Count, k string, size int64) {
	c := m[k]
	if c == nil {
		c = &Count{Name: k}
		m[k] = c
	}
	c.Files++
	c.Bytes += size
}

func sortedCounts(m map[string]*Count, limit int) []*Count {
	out := make([]*Count, 0, len(m))
	for _, c := range m {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes != out[j].Bytes {
			return out[i].Bytes > out[j].Bytes
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func extOf(p string) string {
	e := strings.ToLower(path.Ext(path.Base(p)))
	if e == "" {
		return "(none)"
	}
	return e
}

func round2(x float64) float64 { return float64(int64(x*100+0.5)) / 100 }

type sizeBands struct{ counts []*Count }

var bandLimits = []struct {
	label string
	max   int64
}{
	{"under 1 KB", 1 << 10}, {"1 KB to 100 KB", 100 << 10}, {"100 KB to 1 MB", 1 << 20},
	{"1 MB to 100 MB", 100 << 20}, {"100 MB to 1 GB", 1 << 30}, {"1 GB and over", 1 << 62},
}

func newBands() *sizeBands {
	b := &sizeBands{}
	for _, l := range bandLimits {
		b.counts = append(b.counts, &Count{Name: l.label})
	}
	return b
}

func (b *sizeBands) add(size int64) {
	for i, l := range bandLimits {
		if size < l.max {
			b.counts[i].Files++
			b.counts[i].Bytes += size
			return
		}
	}
}

func (b *sizeBands) list() []*Count { return b.counts }
