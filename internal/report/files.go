package report

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// WriteJSON writes metadata.json.
func WriteJSON(dir string, m *Metadata) error {
	f, err := os.Create(filepath.Join(dir, "metadata.json"))
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// InventoryHeader is the column list of inventory.csv.
var InventoryHeader = []string{
	"path", "type", "subtype", "size_bytes", "modified", "sha256", "unit", "units",
	"excluded", "duplicate_of", "sampled", "sample_units", "slice", "details",
}

// WriteInventory writes inventory.csv, one row per file of the complete data.
func WriteInventory(dir string, files []*model.File) error {
	f, err := os.Create(filepath.Join(dir, "inventory.csv"))
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Write(InventoryHeader)
	for _, x := range files {
		w.Write(InventoryRow(x))
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// InventoryRow formats one file for inventory.csv and report.xlsx.
func InventoryRow(x *model.File) []string {
	mod := ""
	if !x.ModTime.IsZero() {
		mod = x.ModTime.Format(time.RFC3339)
	}
	return []string{
		x.Path, string(x.Type), x.Subtype, strconv.FormatInt(x.Size, 10), mod, x.SHA256,
		string(x.Unit), num(x.Units), x.Excluded, x.DuplicateOf, yesNo(x.Sampled), num(x.SampleUnits),
		x.Slice, Details(x.Details),
	}
}

// WriteSampleIndex writes sample-index.csv, one row per sampled item.
func WriteSampleIndex(dir string, files []*model.File) error {
	f, err := os.Create(filepath.Join(dir, "sample-index.csv"))
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Write([]string{"path", "sample_path", "type", "subtype", "unit", "units_in_file", "units_taken", "whole_or_cut", "range"})
	for _, x := range files {
		if !x.Sampled {
			continue
		}
		kind := "whole"
		if x.Slice != "" {
			kind = "cut"
		}
		w.Write([]string{x.Path, x.SamplePath, string(x.Type), x.Subtype, string(x.Unit), num(x.Units), num(x.SampleUnits), kind, x.Slice})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Details renders a file's type-specific facts as "key=value; key=value".
func Details(d map[string]any) string {
	if len(d) == 0 {
		return ""
	}
	keys := make([]string, 0, len(d))
	for k := range d {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+fmtAny(d[k]))
	}
	return strings.Join(parts, "; ")
}

func fmtAny(v any) string {
	switch t := v.(type) {
	case float64:
		return num(t)
	case float32:
		return num(float64(t))
	case []string:
		return strings.Join(t, ",")
	case map[string]int:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s:%d", k, t[k]))
		}
		return strings.Join(parts, ",")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	s := string(b)
	return strings.Trim(s, `"`)
}

func num(f float64) string {
	if f == float64(int64(f)) {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'f', 2, 64)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
