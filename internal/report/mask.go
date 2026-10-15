package report

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// Masker replaces folder and file names with short salted hashes. The salt is
// random per run and never written anywhere, so names can't be guessed back
// from common words. Extensions are kept.
type Masker struct {
	salt  []byte
	cache map[string]string
}

// NewMasker makes a masker with a fresh random salt.
func NewMasker() *Masker {
	s := make([]byte, 32)
	rand.Read(s)
	return &Masker{salt: s, cache: map[string]string{}}
}

func (m *Masker) word(s string) string {
	if v, ok := m.cache[s]; ok {
		return v
	}
	h := hmac.New(sha256.New, m.salt)
	h.Write([]byte(s))
	v := hex.EncodeToString(h.Sum(nil))[:10]
	m.cache[s] = v
	return v
}

// Segment masks one path segment, keeping its extension.
func (m *Masker) Segment(seg string) string {
	if seg == "" || seg == "." {
		return seg
	}
	lower := strings.ToLower(seg)
	ext := ""
	if strings.HasPrefix(seg, ".") && strings.Count(seg, ".") == 1 {
		ext = "" // dotfile such as .gitignore: hash the whole name
	} else {
		ext = path.Ext(seg)
		if len(ext) > 12 {
			ext = ""
		}
	}
	return m.word(strings.TrimSuffix(lower, strings.ToLower(ext))) + strings.ToLower(ext)
}

// Path masks every segment of a slash path.
func (m *Masker) Path(p string) string {
	if p == "" {
		return p
	}
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = m.Segment(s)
	}
	return strings.Join(parts, "/")
}

// Name masks a dataset name.
func (m *Masker) Name(s string) string { return "dataset-" + m.word("dataset:"+s) }

// Apply masks the names in a dataset. Call it after sampling and before
// writing the sample, so sample paths are masked too.
func (m *Masker) Apply(ds *model.Dataset) {
	ds.Name = m.Name(ds.Name)
	for _, f := range ds.Files {
		f.Path = m.Path(f.Path)
		f.DuplicateOf = m.Path(f.DuplicateOf)
		// Sheet and table names can name a client too.
		for _, k := range []string{"sheets", "tables"} {
			if list, ok := f.Details[k].([]map[string]any); ok {
				for _, item := range list {
					if n, ok := item["name"].(string); ok {
						item["name"] = m.word(k + ":" + n)
					}
				}
			}
		}
	}
	for i, e := range ds.Errors {
		if j := strings.Index(e, ": "); j > 0 {
			ds.Errors[i] = m.Path(e[:j]) + e[j:]
		}
	}
}
