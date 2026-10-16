// Package analyze measures every file in its type's unit and records the
// type-specific facts that go into the metadata.
package analyze

import (
	"fmt"
	"os/exec"
	"runtime"
	"sync"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/tokens"
)

// Tools holds the optional external programs found on this machine.
type Tools struct {
	FFprobe string
	FFmpeg  string
}

// FindTools looks for ffprobe and ffmpeg unless disabled.
func FindTools(disabled bool) Tools {
	if disabled {
		return Tools{}
	}
	var t Tools
	t.FFprobe, _ = exec.LookPath("ffprobe")
	t.FFmpeg, _ = exec.LookPath("ffmpeg")
	return t
}

// Run analyses every file of the dataset that needs it.
func Run(ds *model.Dataset, tools Tools, opt *model.Options) {
	if err := tokens.Ready(); err != nil {
		ds.Note("Token counts are estimates: " + err.Error())
	}
	workers := opt.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	var todo []*model.File
	for _, f := range ds.Files {
		if needsAnalysis(f) {
			todo = append(todo, f)
		}
	}
	jobs := make(chan *model.File)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				one(f, tools)
				mu.Lock()
				done++
				if done%1000 == 0 {
					opt.Say(fmt.Sprintf("Analysed %d of %d files", done, len(todo)))
				}
				mu.Unlock()
			}
		}()
	}
	for _, f := range todo {
		jobs <- f
	}
	close(jobs)
	wg.Wait()

	// Duplicates take the measurements of the copy that stays eligible.
	byPath := map[string]*model.File{}
	for _, f := range ds.Files {
		byPath[f.Path] = f
	}
	for _, f := range ds.Files {
		if f.Excluded == model.ExDuplicate {
			if o := byPath[f.DuplicateOf]; o != nil {
				f.Type, f.Subtype, f.Unit, f.Units, f.Details = o.Type, o.Subtype, o.Unit, o.Units, o.Details
			}
		}
	}
}

// needsAnalysis is false for files whose contents we never measure: files in
// vendored or build folders, secret files, unreadable files and duplicates.
func needsAnalysis(f *model.File) bool {
	switch f.Excluded {
	case "", model.ExGenerated, model.ExMinified, model.ExLockfile:
		return f.Error == ""
	}
	return false
}

func one(f *model.File, tools Tools) {
	defer func() {
		if r := recover(); r != nil {
			fallback(f, fmt.Sprint("analyser failed: ", r))
		}
	}()
	var err error
	switch f.Type {
	case model.Code, model.Text:
		err = analyzeText(f)
	case model.Document:
		err = analyzeDocument(f)
	case model.Table:
		err = analyzeTable(f)
	case model.Image:
		err = analyzeImage(f)
	case model.Audio, model.Video:
		err = analyzeMedia(f, tools)
	case model.CAD:
		err = analyzeCAD(f)
	default:
		err = analyzeOther(f)
	}
	if err != nil {
		fallback(f, err.Error())
	}
}

// fallback keeps a file that could not be measured: it is counted as one
// file and can still be sampled whole.
func fallback(f *model.File, msg string) {
	f.SetDetail("analysis_error", msg)
	f.Unit = model.Files
	f.Units = 1
	f.Cuttable = false
}

// asFiles marks a file whose type has no measurable unit for this format.
func asFiles(f *model.File) {
	f.Unit = model.Files
	f.Units = 1
	f.Cuttable = false
}
