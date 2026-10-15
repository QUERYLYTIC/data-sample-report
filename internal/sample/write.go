package sample

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/parquet-go/parquet-go"
	pdfapi "github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/xuri/excelize/v2"

	"github.com/QUERYLYTIC/data-sample-report/internal/analyze"
	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/privacy"
	"github.com/QUERYLYTIC/data-sample-report/internal/tokens"
)

// Result is what writing the sample found.
type Result struct {
	PII   map[string]map[string]int // personal data counts by sampled path
	Notes []string
}

type writer struct {
	root  string // folder holding sample/
	tools analyze.Tools
	res   *Result
	mask  func(string) string // masks table names used as file names, or nil
}

// Write copies or cuts every sampled file into dir/sample. mask, if not nil,
// is applied to names the writer makes up (SQLite table files).
func Write(ds *model.Dataset, p *Plan, dir string, tools analyze.Tools, opt *model.Options, mask func(string) string) *Result {
	w := &writer{root: dir, tools: tools, res: &Result{PII: map[string]map[string]int{}}, mask: mask}
	var todo []*model.File
	for _, f := range ds.Files {
		if f.Sampled {
			todo = append(todo, f)
		}
	}
	for i, f := range todo {
		if i%200 == 0 && i > 0 {
			opt.Say(fmt.Sprintf("Wrote %d of %d sample items", i, len(todo)))
		}
		cut, isCut := p.Cuts[f]
		var err error
		if isCut {
			err = w.cut(f, cut)
		} else {
			err = w.whole(f)
		}
		if err != nil {
			w.drop(f, err.Error())
			continue
		}
		w.check(f)
	}
	return w.res
}

func (w *writer) note(s string) { w.res.Notes = append(w.res.Notes, s) }

// drop takes a file back out of the sample after a failure.
func (w *writer) drop(f *model.File, why string) {
	if f.SamplePath != "" {
		os.RemoveAll(filepath.Join(w.root, filepath.FromSlash(f.SamplePath)))
	}
	f.Sampled, f.SampleUnits, f.Slice, f.SamplePath = false, 0, "", ""
	w.note(fmt.Sprintf("%s was left out of the sample: %s", f.Path, why))
}

func (w *writer) dest(rel string) (string, error) {
	p := filepath.Join(w.root, filepath.FromSlash(rel))
	return p, os.MkdirAll(filepath.Dir(p), 0o755)
}

func (w *writer) whole(f *model.File) error {
	f.SamplePath = "sample/" + f.Path
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return err
	}
	return copyFile(f.Abs, dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (w *writer) cut(f *model.File, c Cut) error {
	r := rand.New(rand.NewPCG(c.Seed, 0x5eed))
	f.SamplePath = "sample/" + f.Path
	switch {
	case f.Type == model.Table:
		return w.cutTable(f, c, r)
	case f.Type == model.Code || f.Type == model.Text:
		return w.cutText(f, c, r)
	case f.Type == model.Document && strings.HasPrefix(f.Subtype, "PDF"):
		return w.cutPDF(f, c, r)
	case f.Type == model.Audio || f.Type == model.Video:
		return w.cutMedia(f, c, r)
	}
	return fmt.Errorf("%s files cannot be cut", f.Subtype)
}

// window picks a run of consecutive items (lines or pages) whose sizes add up
// to at least need, starting at a random place.
func window(sizes []int, need float64, r *rand.Rand) (int, int) {
	n := len(sizes)
	suffix := make([]int, n+1)
	for i := n - 1; i >= 0; i-- {
		suffix[i] = suffix[i+1] + sizes[i]
	}
	last := 0
	for i := 0; i < n; i++ {
		if float64(suffix[i]) >= need {
			last = i
		}
	}
	start := 0
	if last > 0 {
		start = r.IntN(last + 1)
	}
	end, sum := start, 0
	for end < n && float64(sum) < need {
		sum += sizes[end]
		end++
	}
	// Stop one item earlier when that lands closer to what is needed.
	if end-start > 1 && need-float64(sum-sizes[end-1]) < float64(sum)-need {
		end--
	}
	return start, end
}

func (w *writer) cutText(f *model.File, c Cut, r *rand.Rand) error {
	in, _, err := analyze.OpenText(f.Abs)
	if err != nil {
		return err
	}
	var lines [][]byte
	var sizes []int
	_, err = analyze.EachLine(in, func(line []byte) {
		l := append([]byte(nil), line...)
		lines = append(lines, l)
		sizes = append(sizes, tokens.Count(string(l)+"\n"))
	})
	in.Close()
	if err != nil {
		return err
	}
	start, end := window(sizes, c.Need, r)
	join := func(a, b int) string {
		var buf bytes.Buffer
		for _, l := range lines[a:b] {
			buf.Write(l)
			buf.WriteByte('\n')
		}
		return buf.String()
	}
	// Per-line counts run a little high against the joined text, so adjust
	// the end with exact counts until the run is within 1% of the need.
	text := join(start, end)
	got := float64(tokens.Count(text))
	for i := 0; i < 6 && got < c.Need*0.99 && end < len(lines); i++ {
		avg := got / float64(max(end-start, 1))
		end = min(len(lines), end+max(1, int(math.Ceil((c.Need-got)/math.Max(avg, 1)))))
		text = join(start, end)
		got = float64(tokens.Count(text))
	}
	for got > c.Need*1.01 && end-start > 1 {
		shorter := join(start, end-1)
		g := float64(tokens.Count(shorter))
		if math.Abs(g-c.Need) > math.Abs(got-c.Need) {
			break
		}
		end, text, got = end-1, shorter, g
	}
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, []byte(text), 0o644); err != nil {
		return err
	}
	f.SampleUnits = got
	f.Slice = fmt.Sprintf("lines %d-%d of %d", start+1, end, len(lines))
	return nil
}

func (w *writer) cutPDF(f *model.File, c Cut, r *rand.Rand) error {
	pages, err := analyze.PageTexts(f.Abs)
	if err != nil {
		return err
	}
	sizes := make([]int, len(pages))
	for i, p := range pages {
		sizes[i] = tokens.Count(p)
	}
	start, end := window(sizes, c.Need, r)
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return err
	}
	sel := []string{fmt.Sprintf("%d-%d", start+1, end)}
	if err := pdfapi.TrimFile(context.Background(), f.Abs, dst, sel, nil); err != nil {
		return err
	}
	taken := 0
	for _, s := range sizes[start:end] {
		taken += s
	}
	f.SampleUnits = float64(taken)
	f.Slice = fmt.Sprintf("pages %d-%d of %d", start+1, end, len(pages))
	return nil
}

func clock(s float64) string {
	t := time.Duration(s * float64(time.Second))
	h := int(t.Hours())
	m := int(t.Minutes()) % 60
	sec := t.Seconds() - float64(h*3600+m*60)
	return fmt.Sprintf("%02d:%02d:%04.1f", h, m, sec)
}

func (w *writer) cutMedia(f *model.File, c Cut, r *rand.Rand) error {
	dur := f.Units
	need := math.Min(c.Need, dur)
	offset := 0.0
	if dur > need {
		offset = r.Float64() * (dur - need)
	}
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return err
	}
	var taken float64
	if f.Subtype == "WAV" && (w.tools.FFmpeg == "" || isPCM(f)) {
		taken, err = cutWAV(f.Abs, dst, offset, need)
	} else if w.tools.FFmpeg != "" {
		taken, err = w.ffmpegCut(f.Abs, dst, offset, need, lossless[f.Subtype])
	} else {
		err = fmt.Errorf("ffmpeg is needed to cut %s files", f.Subtype)
	}
	if err != nil {
		return err
	}
	f.SampleUnits = math.Round(taken*1000) / 1000
	f.Slice = fmt.Sprintf("%s to %s of %s", clock(offset), clock(offset+taken), clock(dur))
	return nil
}

// Lossless audio is re-encoded to the same format, which keeps it exact and
// keeps its length header right (a stream copy would keep the old length).
var lossless = map[string]bool{"FLAC": true, "WAV": true, "AIFF": true, "ALAC": true, "APE": true, "WavPack": true}

func isPCM(f *model.File) bool {
	c, _ := f.Details["audio_codec"].(string)
	return strings.HasPrefix(c, "pcm")
}

// cutWAV copies a slice of a PCM WAV file, keeping its format chunk.
func cutWAV(src, dst string, offset, need float64) (float64, error) {
	in, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	wv, err := analyze.ReadWAV(in)
	if err != nil {
		return 0, err
	}
	align := int64(wv.BlockAlign)
	if align == 0 {
		align = 1
	}
	from := int64(offset*float64(wv.ByteRate)) / align * align
	length := int64(need*float64(wv.ByteRate)) / align * align
	if from+length > wv.DataSize {
		length = (wv.DataSize - from) / align * align
	}
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	bw := bufio.NewWriter(out)
	fmtLen := len(wv.FmtChunk) + len(wv.FmtChunk)%2
	riff := 4 + 8 + fmtLen + 8 + int(length) + int(length%2)
	bw.WriteString("RIFF")
	binary.Write(bw, binary.LittleEndian, uint32(riff))
	bw.WriteString("WAVEfmt ")
	binary.Write(bw, binary.LittleEndian, uint32(len(wv.FmtChunk)))
	bw.Write(wv.FmtChunk)
	if len(wv.FmtChunk)%2 == 1 {
		bw.WriteByte(0)
	}
	bw.WriteString("data")
	binary.Write(bw, binary.LittleEndian, uint32(length))
	if _, err := in.Seek(wv.DataOffset+from, io.SeekStart); err != nil {
		return 0, err
	}
	if _, err := io.CopyN(bw, in, length); err != nil {
		return 0, err
	}
	if length%2 == 1 {
		bw.WriteByte(0)
	}
	if err := bw.Flush(); err != nil {
		return 0, err
	}
	return float64(length) / float64(wv.ByteRate), nil
}

func (w *writer) ffmpegCut(src, dst string, offset, need float64, reencode bool) (float64, error) {
	run := func(args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		base := []string{"-nostdin", "-v", "error", "-y", "-ss", strconv.FormatFloat(offset, 'f', 3, 64), "-i", src, "-t", strconv.FormatFloat(need, 'f', 3, 64)}
		out, err := exec.CommandContext(ctx, w.tools.FFmpeg, append(append(base, args...), dst)...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("ffmpeg: %v %s", err, firstLine(string(out)))
		}
		return nil
	}
	// A stream copy keeps the original encoding but starts at a keyframe, so
	// it can run long. If it is more than 10% off, re-encode the clip with
	// ffmpeg's defaults for the file type, which cuts exactly.
	if !reencode {
		if err := run("-map", "0", "-c", "copy", "-avoid_negative_ts", "make_zero"); err == nil {
			if d := w.probe(dst); d > 0 && d <= need*1.1+0.5 {
				return d, nil
			}
		}
	}
	if err := run(); err != nil {
		return 0, err
	}
	if d := w.probe(dst); d > 0 {
		return math.Min(d, need+0.5), nil
	}
	return need, nil
}

// probe returns a file's duration, or 0 when it can't tell.
func (w *writer) probe(p string) float64 {
	if w.tools.FFprobe == "" {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, w.tools.FFprobe, "-v", "error", "-show_entries", "format=duration", "-of", "default=nw=1:nk=1", p).Output()
	if err != nil {
		return 0
	}
	d, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	return d
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// picker yields true for the rows chosen by systematic sampling: k rows out
// of n, evenly spread, from a random start.
type picker struct {
	idx []int
	pos int
}

func newPicker(n, k int, r *rand.Rand) *picker {
	if k > n {
		k = n
	}
	p := &picker{}
	if k <= 0 {
		return p
	}
	step := float64(n) / float64(k)
	start := r.Float64() * step
	for i := 0; i < k; i++ {
		p.idx = append(p.idx, int(start+float64(i)*step))
	}
	return p
}

func (p *picker) take(i int) bool {
	for p.pos < len(p.idx) && p.idx[p.pos] < i {
		p.pos++
	}
	return p.pos < len(p.idx) && p.idx[p.pos] == i
}

func (w *writer) cutTable(f *model.File, c Cut, r *rand.Rand) error {
	n := int(f.Units)
	k := int(c.Need)
	pii := map[string]int{}
	var taken int
	var err error
	switch f.Subtype {
	case "CSV", "TSV":
		taken, err = w.csvRows(f, newPicker(n, k, r), pii)
	case "JSONL":
		taken, err = w.jsonlRows(f, newPicker(n, k, r), pii)
	case "JSON array":
		taken, err = w.jsonArrayRows(f, newPicker(n, k, r), pii)
	case "SQL dump":
		taken, err = w.dumpRows(f, newPicker(n, k, r), pii)
	case "Parquet":
		taken, err = w.parquetRows(f, newPicker(n, k, r), pii)
	case "XLSX":
		taken, err = w.xlsxRows(f, r, pii)
	case "SQLite":
		taken, err = w.sqliteRows(f, r, pii)
	default:
		err = fmt.Errorf("%s tables cannot be cut", f.Subtype)
	}
	if err != nil {
		return err
	}
	f.SampleUnits = float64(taken)
	f.Slice = fmt.Sprintf("%d of %d rows, evenly spread", taken, n)
	if len(pii) > 0 {
		w.res.PII[f.Path] = pii
	}
	return nil
}

func (w *writer) csvRows(f *model.File, pk *picker, pii map[string]int) (int, error) {
	delim := analyze.Delimiter(f.Subtype, analyze.FirstLine(f.Abs))
	in, _, err := analyze.OpenText(f.Abs)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return 0, err
	}
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	cr := analyze.NewCSVReader(in, delim)
	cw := csv.NewWriter(out)
	cw.Comma = delim
	header, err := cr.Read()
	if err != nil {
		return 0, err
	}
	cw.Write(header)
	taken := 0
	for i := 0; ; i++ {
		rec, err := cr.Read()
		if err != nil {
			break
		}
		if pk.take(i) {
			cw.Write(rec)
			privacy.ScanPII(strings.Join(rec, "\t"), pii)
			taken++
		}
	}
	cw.Flush()
	return taken, cw.Error()
}

func (w *writer) jsonlRows(f *model.File, pk *picker, pii map[string]int) (int, error) {
	in, _, err := analyze.OpenText(f.Abs)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return 0, err
	}
	var buf bytes.Buffer
	i, taken := 0, 0
	_, err = analyze.EachLine(in, func(line []byte) {
		if len(bytes.TrimSpace(line)) == 0 {
			return
		}
		if pk.take(i) {
			buf.Write(line)
			buf.WriteByte('\n')
			privacy.ScanPII(string(line), pii)
			taken++
		}
		i++
	})
	if err != nil {
		return 0, err
	}
	return taken, os.WriteFile(dst, buf.Bytes(), 0o644)
}

func (w *writer) jsonArrayRows(f *model.File, pk *picker, pii map[string]int) (int, error) {
	in, _, err := analyze.OpenText(f.Abs)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return 0, err
	}
	var buf bytes.Buffer
	buf.WriteString("[\n")
	i, taken := 0, 0
	err = analyze.EachJSONElement(in, func(raw json.RawMessage) error {
		if pk.take(i) {
			if taken > 0 {
				buf.WriteString(",\n")
			}
			buf.Write(raw)
			privacy.ScanPII(string(raw), pii)
			taken++
		}
		i++
		return nil
	})
	if err != nil && taken == 0 {
		return 0, err
	}
	buf.WriteString("\n]\n")
	return taken, os.WriteFile(dst, buf.Bytes(), 0o644)
}

// dumpRows keeps every schema statement and the chosen INSERT tuples and COPY
// rows of a SQL dump.
func (w *writer) dumpRows(f *model.File, pk *picker, pii map[string]int) (int, error) {
	in, err := os.Open(f.Abs)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return 0, err
	}
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	bw := bufio.NewWriter(out)
	row, taken := 0, 0
	err = analyze.EachStatement(in, func(s analyze.DumpStatement) error {
		switch s.Kind {
		case analyze.StmtInsert:
			var keep [][]byte
			for _, t := range s.Tuples {
				if pk.take(row) {
					keep = append(keep, s.Text[t[0]:t[1]])
				}
				row++
			}
			if len(keep) == 0 || len(s.Tuples) == 0 {
				return nil
			}
			bw.Write(s.Text[:s.Tuples[0][0]])
			bw.Write(bytes.Join(keep, []byte(",")))
			bw.WriteString(";\n")
			for _, k := range keep {
				privacy.ScanPII(string(k), pii)
			}
			taken += len(keep)
		case analyze.StmtCopyRow:
			if pk.take(row) {
				bw.Write(s.Text)
				privacy.ScanPII(string(s.Text), pii)
				taken++
			}
			row++
		default:
			bw.Write(s.Text)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return taken, bw.Flush()
}

func (w *writer) parquetRows(f *model.File, pk *picker, pii map[string]int) (int, error) {
	in, err := os.Open(f.Abs)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	pf, err := parquet.OpenFile(in, f.Size)
	if err != nil {
		return 0, err
	}
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return 0, err
	}
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	rd := parquet.NewReader(in, pf.Schema())
	defer rd.Close()
	wr := parquet.NewWriter(out, pf.Schema())
	buf := make([]parquet.Row, 256)
	i, taken := 0, 0
	for {
		n, rerr := rd.ReadRows(buf)
		var keep []parquet.Row
		for _, row := range buf[:n] {
			if pk.take(i) {
				keep = append(keep, row.Clone())
				for _, v := range row {
					if v.Kind() == parquet.ByteArray {
						privacy.ScanPII(string(v.ByteArray()), pii)
					}
				}
			}
			i++
		}
		if len(keep) > 0 {
			if _, err := wr.WriteRows(keep); err != nil {
				return 0, err
			}
			taken += len(keep)
		}
		if rerr != nil {
			break
		}
	}
	return taken, wr.Close()
}

func cellValue(s string) any {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && len(s) < 16 {
		return n
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil && len(s) < 24 {
		return v
	}
	return s
}

// xlsxRows takes 10% of the rows of every sheet into a new workbook.
func (w *writer) xlsxRows(f *model.File, r *rand.Rand, pii map[string]int) (int, error) {
	x, err := excelize.OpenFile(f.Abs)
	if err != nil {
		return 0, err
	}
	defer x.Close()
	outBook := excelize.NewFile()
	defer outBook.Close()
	taken := 0
	first := true
	for _, name := range x.GetSheetList() {
		all, err := x.GetRows(name)
		if err != nil {
			return 0, err
		}
		for len(all) > 0 && len(all[0]) == 0 {
			all = all[1:]
		}
		if first {
			outBook.SetSheetName("Sheet1", name)
			first = false
		} else if _, err := outBook.NewSheet(name); err != nil {
			return 0, err
		}
		if len(all) == 0 {
			continue
		}
		header, rows := all[0], all[1:]
		k := int(model.Target(model.Rows, float64(len(rows))))
		pk := newPicker(len(rows), k, r)
		toAny := func(cells []string) []any {
			out := make([]any, len(cells))
			for i, c := range cells {
				out[i] = cellValue(c)
			}
			return out
		}
		hdr := toAny(header)
		outBook.SetSheetRow(name, "A1", &hdr)
		line := 2
		for i, row := range rows {
			if !pk.take(i) {
				continue
			}
			vals := toAny(row)
			cell, _ := excelize.CoordinatesToCellName(1, line)
			outBook.SetSheetRow(name, cell, &vals)
			privacy.ScanPII(strings.Join(row, "\t"), pii)
			line++
			taken++
		}
	}
	dst, err := w.dest(f.SamplePath)
	if err != nil {
		return 0, err
	}
	return taken, outBook.SaveAs(dst)
}

// sqliteRows writes 10% of each table's rows as one CSV per table, in a
// folder named after the database file.
func (w *writer) sqliteRows(f *model.File, r *rand.Rand, pii map[string]int) (int, error) {
	db, err := sql.Open("sqlite", analyze.SQLiteDSN(f.Abs))
	if err != nil {
		return 0, err
	}
	defer db.Close()
	names, err := analyze.SQLiteTables(db)
	if err != nil {
		return 0, err
	}
	f.SamplePath = "sample/" + f.Path + ".tables"
	taken := 0
	sort.Strings(names)
	for i, name := range names {
		var n int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + analyze.QuoteIdent(name)).Scan(&n); err != nil {
			continue
		}
		if n == 0 {
			continue
		}
		pk := newPicker(n, int(model.Target(model.Rows, float64(n))), r)
		rows, err := db.Query("SELECT * FROM " + analyze.QuoteIdent(name))
		if err != nil {
			continue
		}
		cols, _ := rows.Columns()
		label := safeFile(name)
		if w.mask != nil {
			label = w.mask(name)
		}
		dst, err := w.dest(path.Join(f.SamplePath, fmt.Sprintf("%02d-%s.csv", i+1, label)))
		if err != nil {
			rows.Close()
			return 0, err
		}
		out, err := os.Create(dst)
		if err != nil {
			rows.Close()
			return 0, err
		}
		cw := csv.NewWriter(out)
		cw.Write(cols)
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for j := range vals {
			ptrs[j] = &vals[j]
		}
		for j := 0; rows.Next(); j++ {
			if !pk.take(j) {
				continue
			}
			if rows.Scan(ptrs...) != nil {
				continue
			}
			rec := make([]string, len(vals))
			for c, v := range vals {
				rec[c] = sqlString(v)
			}
			cw.Write(rec)
			privacy.ScanPII(strings.Join(rec, "\t"), pii)
			taken++
		}
		rows.Close()
		cw.Flush()
		out.Close()
	}
	return taken, nil
}

func sqlString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case []byte:
		if isPrintable(t) {
			return string(t)
		}
		return fmt.Sprintf("(%d bytes of binary data)", len(t))
	case time.Time:
		return t.Format(time.RFC3339)
	}
	return fmt.Sprint(v)
}

func isPrintable(b []byte) bool {
	for _, c := range b {
		if c < 9 || (c > 13 && c < 32) {
			return false
		}
	}
	return true
}

func safeFile(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '/' || r == '\\' || r == ':' || r < 32 {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var textOutput = map[model.Type]bool{model.Code: true, model.Text: true}

// check scans a written sample item for personal data, and for secrets once
// more; an item with a secret is removed.
func (w *writer) check(f *model.File) {
	full := filepath.Join(w.root, filepath.FromSlash(f.SamplePath))
	counts := w.res.PII[f.Path]
	if counts == nil {
		counts = map[string]int{}
	}
	var secrets []string
	scan := func(text string) {
		for _, line := range strings.Split(text, "\n") {
			privacy.ScanPII(line, counts)
			if h := privacy.ScanLine(line); len(h) > 0 {
				secrets = append(secrets, h...)
			}
		}
	}
	switch {
	case textOutput[f.Type]:
		data, err := os.ReadFile(full)
		if err == nil {
			scan(string(data))
		}
	case f.Type == model.Document:
		if text, err := analyze.ExtractText(full, f.Subtype); err == nil {
			scan(text)
		}
	case f.Type == model.Image:
		if gps, _ := f.Details["gps"].(bool); gps {
			counts[privacy.PIIGPS]++
		}
	}
	if len(secrets) > 0 {
		f.SecretRules = privacy.Merge(f.SecretRules, secrets...)
		f.Excluded = model.ExSecret
		w.drop(f, "a secret was found in the sampled part")
		return
	}
	if len(counts) > 0 {
		w.res.PII[f.Path] = counts
	}
}
