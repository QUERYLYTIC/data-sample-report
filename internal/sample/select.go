// Package sample picks 10% of every type's eligible units and writes the
// picked files, or the picked parts of files, into the sample folder.
package sample

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sort"
	"strings"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// Smallest quota a subtype may have before it is pooled with the other small
// subtypes of its type, and the smallest remainder worth cutting a file for.
var (
	minQuota = map[model.Unit]float64{model.Tokens: 500, model.Seconds: 5}
	minCut   = map[model.Unit]float64{model.Tokens: 20, model.Seconds: 0.5}
)

// Cut says how much of a file to take; the writer decides exactly where.
type Cut struct {
	Need float64 // units wanted
	Seed uint64
}

// Plan is the result of Select.
type Plan struct {
	Cuts  map[*model.File]Cut
	Notes []string
	Seed  int64
}

// Select marks the files to sample. It never changes which files are
// eligible; it only sets Sampled and SampleUnits (the writer may adjust the
// latter to what was really taken).
func Select(ds *model.Dataset) *Plan {
	p := &Plan{Cuts: map[*model.File]Cut{}, Seed: ds.Seed}
	groups := map[string][]*model.File{}
	var keys []string
	for _, f := range ds.Files {
		if !f.Eligible() || f.Units <= 0 {
			continue
		}
		if f.Type == model.Table && f.Unit == model.Rows {
			p.table(f)
			continue
		}
		k := string(f.Type) + "|" + string(f.Unit)
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], f)
	}
	sort.Strings(keys)
	for _, k := range keys {
		files := groups[k]
		if files[0].Unit == model.Files {
			p.wholeFiles(k, files)
		} else {
			p.measured(k, files)
		}
	}
	return p
}

func (p *Plan) rng(key string) *rand.Rand {
	h := fnv.New64a()
	h.Write([]byte(key))
	return rand.New(rand.NewPCG(uint64(p.Seed), h.Sum64()))
}

// table takes 10% of a table's rows (at least one row).
func (p *Plan) table(f *model.File) {
	if !f.Cuttable {
		return
	}
	f.Sampled = true
	f.SampleUnits = model.Target(model.Rows, f.Units)
	p.Cuts[f] = Cut{Need: f.SampleUnits, Seed: p.rng("table|" + f.Path).Uint64()}
}

// strata splits files by subtype, pooling subtypes too small to sample on
// their own.
func strata(files []*model.File, unit model.Unit) (map[string][]*model.File, []string) {
	by := map[string][]*model.File{}
	total := map[string]float64{}
	for _, f := range files {
		by[f.Subtype] = append(by[f.Subtype], f)
		total[f.Subtype] += f.Units
	}
	if q, ok := minQuota[unit]; ok {
		for s, t := range total {
			if t*model.SampleRate < q && len(by) > 1 {
				by["(small subtypes)"] = append(by["(small subtypes)"], by[s]...)
				delete(by, s)
			}
		}
	}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return by, keys
}

// order shuffles files with the seed, then interleaves top-level folders so
// the sample is spread across the dataset.
func order(files []*model.File, r *rand.Rand) []*model.File {
	sorted := append([]*model.File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	r.Shuffle(len(sorted), func(i, j int) { sorted[i], sorted[j] = sorted[j], sorted[i] })
	byTop := map[string][]*model.File{}
	var tops []string
	for _, f := range sorted {
		t := "."
		if i := strings.IndexByte(f.Path, '/'); i >= 0 {
			t = f.Path[:i]
		}
		if _, ok := byTop[t]; !ok {
			tops = append(tops, t)
		}
		byTop[t] = append(byTop[t], f)
	}
	out := make([]*model.File, 0, len(files))
	for len(out) < len(files) {
		for _, t := range tops {
			if q := byTop[t]; len(q) > 0 {
				out = append(out, q[0])
				byTop[t] = q[1:]
			}
		}
	}
	return out
}

// wholeFiles picks 10% of the files, split across subtypes in proportion.
func (p *Plan) wholeFiles(key string, files []*model.File) {
	by, keys := strata(files, model.Files)
	target := int(model.Target(model.Files, float64(len(files))))
	quota := allocate(by, keys, float64(target), true)
	for _, k := range keys {
		r := p.rng(key + "|" + k)
		for i, f := range order(by[k], r) {
			if i >= int(quota[k]) {
				break
			}
			f.Sampled = true
			f.SampleUnits = 1
		}
	}
}

// measured fills each subtype's share of the target with whole files in
// random order, then cuts the next file to fill the rest exactly.
func (p *Plan) measured(key string, files []*model.File) {
	unit := files[0].Unit
	by, keys := strata(files, unit)
	total := 0.0
	for _, f := range files {
		total += f.Units
	}
	target := model.Target(unit, total)
	quota := allocate(by, keys, target, false)
	short := 0.0
	for _, k := range keys {
		r := p.rng(key + "|" + k)
		left := quota[k]
		var cutDone bool
		for _, f := range order(by[k], r) {
			if left < minCut[unit] {
				break
			}
			if f.Units <= left {
				f.Sampled = true
				f.SampleUnits = f.Units
				left -= f.Units
				continue
			}
			if f.Cuttable {
				f.Sampled = true
				f.SampleUnits = left
				p.Cuts[f] = Cut{Need: left, Seed: r.Uint64()}
				left = 0
				cutDone = true
				break
			}
		}
		if !cutDone && left >= minCut[unit] {
			short += left
		}
	}
	if short > 0 {
		short = p.compensate(key, files, short)
	}
	// A type with very little data still gets something: one small cut (or
	// one whole file when nothing can be cut). The report shows the real share.
	if !anySampled(files) && total > 0 {
		r := p.rng(key + "|minimum")
		for _, f := range order(files, r) {
			f.Sampled = true
			if f.Cuttable && f.Units > target {
				f.SampleUnits = math.Max(target, 1)
				p.Cuts[f] = Cut{Need: f.SampleUnits, Seed: r.Uint64()}
			} else {
				f.SampleUnits = f.Units
			}
			break
		}
		return
	}
	if target > 0 && short/target > 0.005 {
		t, _, _ := strings.Cut(key, "|")
		p.Notes = append(p.Notes, fmt.Sprintf("%s: the sample is %.1f%% short of 10%% because the remaining files could not be cut (%s)", t, 100*short/target, cutHint(model.Type(t))))
	}
}

// compensate moves a subtype's unfilled share to the rest of the type: first
// by taking more of a file that is already being cut, then by adding other
// files whole, then by cutting one more file. It returns what is still
// missing.
func (p *Plan) compensate(key string, files []*model.File, short float64) float64 {
	unit := files[0].Unit
	sorted := append([]*model.File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	for _, f := range sorted {
		c, ok := p.Cuts[f]
		if !ok || short < minCut[unit] {
			continue
		}
		add := math.Min(short, f.Units-c.Need)
		if add <= 0 {
			continue
		}
		c.Need += add
		p.Cuts[f] = c
		f.SampleUnits = c.Need
		short -= add
	}
	r := p.rng(key + "|compensate")
	for _, f := range order(files, r) {
		if short < minCut[unit] {
			break
		}
		if f.Sampled {
			continue
		}
		if f.Units <= short {
			f.Sampled, f.SampleUnits = true, f.Units
			short -= f.Units
		} else if f.Cuttable {
			f.Sampled, f.SampleUnits = true, short
			p.Cuts[f] = Cut{Need: short, Seed: r.Uint64()}
			short = 0
		}
	}
	if short < minCut[unit] {
		return 0
	}
	return short
}

func anySampled(files []*model.File) bool {
	for _, f := range files {
		if f.Sampled {
			return true
		}
	}
	return false
}

func cutHint(t model.Type) string {
	switch t {
	case model.Audio, model.Video:
		return "install ffmpeg to let the tool cut audio and video"
	case model.Document:
		return "only PDFs can be cut; other documents are taken whole"
	}
	return "these files can only be taken whole"
}

// allocate splits target across strata in proportion to their units, with
// largest-remainder rounding when whole numbers are needed.
func allocate(by map[string][]*model.File, keys []string, target float64, whole bool) map[string]float64 {
	units := map[string]float64{}
	total := 0.0
	for _, k := range keys {
		for _, f := range by[k] {
			units[k] += f.Units
		}
		total += units[k]
	}
	out := map[string]float64{}
	if total == 0 {
		return out
	}
	if !whole {
		for _, k := range keys {
			out[k] = target * units[k] / total
		}
		return out
	}
	type rem struct {
		k string
		r float64
	}
	var rems []rem
	used := 0
	for _, k := range keys {
		exact := target * units[k] / total
		fl := math.Floor(exact)
		out[k] = fl
		used += int(fl)
		rems = append(rems, rem{k, exact - fl})
	}
	sort.SliceStable(rems, func(i, j int) bool { return rems[i].r > rems[j].r })
	for i := 0; used < int(target) && i < len(rems); i++ {
		out[rems[i].k]++
		used++
	}
	return out
}
