package report

import (
	"archive/zip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Already-compressed formats are stored, not deflated again.
var stored = map[string]bool{
	".zip": true, ".gz": true, ".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".mp3": true,
	".mp4": true, ".m4a": true, ".mov": true, ".mkv": true, ".webm": true, ".ogg": true, ".opus": true, ".flac": true,
	".xlsx": true, ".docx": true, ".pptx": true, ".parquet": true, ".avif": true, ".heic": true, ".7z": true, ".aac": true,
	".pdf": true, ".epub": true, ".odt": true, ".ifczip": true, ".usdz": true, ".glb": true,
}

// Zip packs the folder dir into dir+".zip". Entries sit under the folder's
// own name and are written in sorted order.
func Zip(dir string) (string, error) {
	out := dir + ".zip"
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	fh, err := os.Create(out)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(fh)
	base := filepath.Base(dir)
	now := time.Now()
	for _, p := range files {
		rel, _ := filepath.Rel(dir, p)
		h := &zip.FileHeader{Name: base + "/" + filepath.ToSlash(rel), Method: zip.Deflate, Modified: now}
		if stored[strings.ToLower(filepath.Ext(p))] {
			h.Method = zip.Store
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			fh.Close()
			return "", err
		}
		in, err := os.Open(p)
		if err != nil {
			fh.Close()
			return "", err
		}
		_, err = io.Copy(w, in)
		in.Close()
		if err != nil {
			fh.Close()
			return "", err
		}
	}
	if err := zw.Close(); err != nil {
		fh.Close()
		return "", err
	}
	return out, fh.Close()
}

// PartSize is the largest piece a zip is split into. Google Forms takes files
// of up to 10 GB; 9 GiB stays under that however the form counts a gigabyte.
var PartSize int64 = 9 << 30

// Split cuts a zip larger than size into name.zip.001, name.zip.002 and so
// on, each at most size bytes, and removes the whole zip. Joined back in
// order they are the original zip byte for byte. It returns nil when the zip
// is small enough to stay whole.
func Split(zipPath string, size int64) ([]string, error) {
	st, err := os.Stat(zipPath)
	if err != nil {
		return nil, err
	}
	if st.Size() <= size {
		return nil, nil
	}
	in, err := os.Open(zipPath)
	if err != nil {
		return nil, err
	}
	var parts []string
	for i := 1; ; i++ {
		p := fmt.Sprintf("%s.%03d", zipPath, i)
		out, err := os.Create(p)
		if err != nil {
			in.Close()
			return nil, err
		}
		n, err := io.CopyN(out, in, size)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if n == 0 {
			os.Remove(p)
			break
		}
		parts = append(parts, p)
		if err == io.EOF {
			break
		}
		if err != nil {
			in.Close()
			return nil, err
		}
	}
	in.Close()
	return parts, os.Remove(zipPath)
}

// JoinHelp tells people how to put split parts back together.
func JoinHelp(name string) string {
	return fmt.Sprintf("To join the parts: on macOS or Linux run  cat %[1]s.0* > %[1]s  ; on Windows run  copy /b %[1]s.001+%[1]s.002 %[1]s  (list every part); or open %[1]s.001 with 7-Zip.", name)
}

// ReadmeText explains the zip's contents to whoever opens it.
func ReadmeText(multi bool) string {
	var b strings.Builder
	b.WriteString(Brand + " data sample report\n")
	b.WriteString(strings.Repeat("=", len(Brand)+19) + "\n\n")
	b.WriteString("Made by " + ToolName + " " + ToolVersion + ". It describes all the data in a folder and holds a\n")
	b.WriteString("10% sample of it. Nothing was uploaded by the tool. Review everything before sending.\n\n")
	if multi {
		b.WriteString("summary.csv and summary.html list every dataset. Each dataset has its own folder with\nthe files below.\n\n")
	}
	b.WriteString(`metadata.json     Everything about the complete data: totals by type, every file with its
                  details, exclusions, duplicates, git counts, privacy findings.
inventory.csv     One row per file of the complete data: path, type, size, units, why it
                  was left out of the sample (if it was), and whether it was sampled.
sample-index.csv  One row per sampled item: whole file or cut, and which part was taken.
report.html       Readable summary. Opens in any browser, works offline.
report.pdf        The same summary for printing.
report.xlsx       Summary, inventory and sample sheets for Excel.
sample/           The 10% sample, in the original folder layout.

How the 10% is measured
  code, text, documents   o200k_base tokens
  tables                  rows (each table keeps its header and 10% of its rows)
  audio, video            seconds
  images, CAD, other      files

Files are taken whole where possible. Only when a whole file would go past 10% is a part
of it taken (a run of lines, a page range, or an audio/video clip). Files with secrets,
vendored dependencies, build output, generated and minified files, lockfiles and
duplicate copies are never sampled, but they are counted in the metadata.
`)
	return b.String()
}
