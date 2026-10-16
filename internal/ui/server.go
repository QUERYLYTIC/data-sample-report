// Package ui serves the local page data owners use: pick a folder, make the
// report, download the zip. It listens on 127.0.0.1 only and every request
// needs a random token, so no website can reach it.
package ui

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QUERYLYTIC/data-sample-report/internal/ai"
	"github.com/QUERYLYTIC/data-sample-report/internal/analyze"
	"github.com/QUERYLYTIC/data-sample-report/internal/brand"
	"github.com/QUERYLYTIC/data-sample-report/internal/github"
	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/report"
	"github.com/QUERYLYTIC/data-sample-report/internal/scan"
)

// UploadURL is the form the page links to after the zip is made: the
// CODERCOPS upload form. A build can point it at another form with
// -ldflags "-X github.com/QUERYLYTIC/data-sample-report/internal/ui.UploadURL=https://...".
var UploadURL = "https://forms.gle/NDiJ8coDwcdkAvG9A"

//go:embed page.html
var pageHTML string

// themedPage is the page with the CODERCOPS theme, banner and icon filled in.
var themedPage = strings.NewReplacer(
	"/*THEME*/", brand.DarkCSS,
	"/*BANNER*/", brand.BannerURI(),
	"/*ICON*/", brand.IconURI(),
).Replace(pageHTML)

type job struct {
	mu     sync.Mutex
	id     string
	state  string // running, done, error
	lines  []string
	err    string
	result *scan.Result
}

func (j *job) say(s string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.lines = append(j.lines, time.Now().Format("15:04:05")+"  "+s)
	if len(j.lines) > 300 {
		j.lines = j.lines[len(j.lines)-300:]
	}
}

// Server is the local page.
type Server struct {
	token string
	host  string
	out   string
	mu    sync.Mutex
	jobs  map[string]*job
	busy  bool
	quit  chan struct{}
}

// Run starts the page, opens it in the browser and blocks until the page asks
// to quit. out is where reports are written.
func Run(out string, openBrowser bool) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	s := &Server{token: randomHex(16), host: ln.Addr().String(), out: out, jobs: map[string]*job{}, quit: make(chan struct{})}
	url := fmt.Sprintf("http://%s/?t=%s", s.host, s.token)
	srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	fmt.Println("The page is open at:")
	fmt.Println("  " + url)
	fmt.Println("Keep this window open while you use it. Close it (or press Ctrl+C) when you are done.")
	if openBrowser {
		Open(url)
	}
	<-s.quit
	return srv.Close()
}

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Open opens a URL or folder with the system's default program.
func Open(target string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", target).Start()
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start()
	}
	return exec.Command("xdg-open", target).Start()
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.page)
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("GET /api/ls", s.list)
	mux.HandleFunc("POST /api/scan", s.start)
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/download", s.download)
	mux.HandleFunc("POST /api/reveal", s.reveal)
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"ok": true})
		go func() { time.Sleep(200 * time.Millisecond); close(s.quit) }()
	})
	return s.guard(mux)
}

// guard rejects requests that do not come from this page: wrong Host header
// (DNS rebinding), a foreign Origin, or a missing token.
func (s *Server) guard(next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(s.host)
	okHosts := map[string]bool{s.host: true, "localhost:" + port: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !okHosts[r.Host] {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		tok := r.Header.Get("X-Token")
		if tok == "" {
			tok = r.URL.Query().Get("t")
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(s.token)) != 1 {
			http.Error(w, "this page only works from the link the program printed", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'")
	w.Write([]byte(themedPage))
}

func (s *Server) config(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	tools := analyze.FindTools(false)
	keys := map[string]bool{}
	for p := range ai.Defaults {
		keys[p] = ai.Key(p) != ""
	}
	writeJSON(w, map[string]any{
		"version":   report.ToolVersion,
		"brand":     report.Brand,
		"uploadUrl": UploadURL,
		"home":      home,
		"out":       s.out,
		"ffmpeg":    tools.FFmpeg != "",
		"github":    github.Token() != "",
		"aiKeys":    keys,
		"aiModels":  ai.Defaults,
	})
}

type dirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" {
		p, _ = os.UserHomeDir()
	}
	p = filepath.Clean(p)
	entries, err := os.ReadDir(p)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]string{"error": err.Error()})
		return
	}
	var dirs []dirEntry
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dirs = append(dirs, dirEntry{e.Name(), filepath.Join(p, e.Name())})
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name) })
	parent := filepath.Dir(p)
	if parent == p {
		parent = ""
	}
	writeJSON(w, map[string]any{"path": p, "parent": parent, "dirs": dirs, "roots": roots()})
}

// roots lists the drives on Windows and the home and root folders elsewhere.
func roots() []dirEntry {
	home, _ := os.UserHomeDir()
	out := []dirEntry{{"Home", home}}
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			d := string(c) + `:\`
			if _, err := os.Stat(d); err == nil {
				out = append(out, dirEntry{d, d})
			}
		}
		return out
	}
	out = append(out, dirEntry{"Computer", "/"})
	if runtime.GOOS == "darwin" {
		out = append(out, dirEntry{"Volumes", "/Volumes"})
	}
	return out
}

type scanRequest struct {
	Path      string `json:"path"`
	MaskNames bool   `json:"maskNames"`
	GitHub    bool   `json:"github"`
	AI        bool   `json:"ai"`
	LLM       string `json:"llm"`
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "expected JSON", http.StatusUnsupportedMediaType)
		return
	}
	var req scanRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if st, err := os.Stat(req.Path); err != nil || !st.IsDir() {
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]string{"error": "That folder does not exist."})
		return
	}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		w.WriteHeader(http.StatusConflict)
		writeJSON(w, map[string]string{"error": "A report is already being made."})
		return
	}
	s.busy = true
	j := &job{id: randomHex(8), state: "running"}
	s.jobs[j.id] = j
	s.mu.Unlock()

	llm := req.LLM
	if _, ok := ai.Defaults[llm]; !ok {
		llm = "anthropic"
	}
	opt := &model.Options{Out: s.out, Mode: "auto", MaskNames: req.MaskNames, GitHub: req.GitHub, AI: req.AI, LLM: llm, Progress: j.say}
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				j.mu.Lock()
				j.state, j.err = "error", fmt.Sprint(rec)
				j.mu.Unlock()
			}
			s.mu.Lock()
			s.busy = false
			s.mu.Unlock()
		}()
		j.say("Reading " + req.Path)
		res, err := scan.Run(req.Path, opt)
		j.mu.Lock()
		defer j.mu.Unlock()
		if err != nil {
			j.state, j.err = "error", err.Error()
			return
		}
		j.state, j.result = "done", res
	}()
	writeJSON(w, map[string]string{"id": j.id})
}

func (s *Server) job(r *http.Request) (*job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j := s.jobs[r.URL.Query().Get("id")]
	if j == nil {
		return nil, errors.New("unknown job")
	}
	return j, nil
}

type groupView struct {
	Type     string  `json:"type"`
	Unit     string  `json:"unit"`
	Eligible string  `json:"eligible"`
	Sampled  string  `json:"sampled"`
	Percent  float64 `json:"percent"`
}

type datasetView struct {
	Name     string      `json:"name"`
	Files    int         `json:"files"`
	Size     string      `json:"size"`
	Items    int         `json:"items"`
	Secrets  int         `json:"secrets"`
	Personal int         `json:"personal"`
	Notes    []string    `json:"notes"`
	AI       string      `json:"ai"`
	Groups   []groupView `json:"groups"`
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	j, err := s.job(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	out := map[string]any{"state": j.state, "lines": j.lines, "error": j.err}
	if j.result != nil {
		var ds []datasetView
		for _, d := range j.result.Datasets {
			m := d.Meta
			v := datasetView{Name: d.Name, Files: m.Totals.Files, Size: report.Bytes(m.Totals.Bytes), Items: m.Sample.Items,
				Secrets: len(m.Privacy.SecretFiles), Personal: len(m.Privacy.PersonalData), Notes: m.Sample.Notes}
			if m.AI != nil {
				v.AI = m.AI.Text
			}
			for _, g := range m.Groups {
				if g.EligibleUnits == 0 {
					continue
				}
				v.Groups = append(v.Groups, groupView{string(g.Type), string(g.Unit), report.Units(g.EligibleUnits, g.Unit), report.Units(g.SampledUnits, g.Unit), g.Percent})
			}
			ds = append(ds, v)
		}
		var files []map[string]any
		for i, p := range resultFiles(j.result) {
			size := int64(0)
			if st, err := os.Stat(p); err == nil {
				size = st.Size()
			}
			files = append(files, map[string]any{"index": i, "name": filepath.Base(p), "size": report.Bytes(size)})
		}
		where := j.result.Zip
		if where == "" && len(j.result.Parts) > 0 {
			where = filepath.Dir(j.result.Parts[0])
		}
		out["result"] = map[string]any{"files": files, "split": len(j.result.Parts) > 0, "where": where, "folder": j.result.RunDir, "datasets": ds}
		if len(j.result.Parts) > 0 {
			out["result"].(map[string]any)["joinHelp"] = report.JoinHelp(strings.TrimSuffix(filepath.Base(j.result.Parts[0]), ".001"))
		}
	}
	writeJSON(w, out)
}

// resultFiles lists what the owner downloads: the zip, or its parts.
func resultFiles(r *scan.Result) []string {
	if len(r.Parts) > 0 {
		return r.Parts
	}
	return []string{r.Zip}
}

func (s *Server) download(w http.ResponseWriter, r *http.Request) {
	j, err := s.job(r)
	if err != nil || j.result == nil {
		http.Error(w, "no zip yet", http.StatusNotFound)
		return
	}
	files := resultFiles(j.result)
	i := 0
	if v := r.URL.Query().Get("part"); v != "" {
		if _, err := fmt.Sscan(v, &i); err != nil || i < 0 || i >= len(files) {
			http.Error(w, "no such part", http.StatusNotFound)
			return
		}
	}
	name := filepath.Base(files[i])
	w.Header().Set("Content-Type", "application/octet-stream")
	if strings.HasSuffix(name, ".zip") {
		w.Header().Set("Content-Type", "application/zip")
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename=%q`, name))
	http.ServeFile(w, r, files[i])
}

func (s *Server) reveal(w http.ResponseWriter, r *http.Request) {
	j, err := s.job(r)
	if err != nil || j.result == nil {
		http.Error(w, "no result yet", http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]bool{"ok": Open(filepath.Dir(resultFiles(j.result)[0])) == nil})
}
