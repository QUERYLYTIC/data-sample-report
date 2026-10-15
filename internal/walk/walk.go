// Package walk lists every file of a dataset, hashes it, classifies it and
// marks the files that must stay out of the sample.
package walk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/QUERYLYTIC/data-sample-report/internal/model"
)

// HeadSize is how many leading bytes are kept for classification.
const HeadSize = 4096

var vcsDirs = map[string]bool{".git": true, ".svn": true, ".hg": true, ".bzr": true, "_darcs": true, ".jj": true}

var vendoredDirs = map[string]bool{
	"node_modules": true, "bower_components": true, "jspm_packages": true, "vendor": true, "pods": true,
	"carthage": true, ".venv": true, "venv": true, "virtualenv": true, "site-packages": true, ".bundle": true,
	"third_party": true, "third-party": true, "3rdparty": true, ".yarn": true, ".pnpm-store": true, "elm-stuff": true,
	".pub-cache": true, "packages.lock": true,
}

var buildDirs = map[string]bool{
	"dist": true, "build": true, "target": true, "obj": true, "coverage": true, "htmlcov": true, ".next": true,
	".nuxt": true, ".svelte-kit": true, ".angular": true, ".parcel-cache": true, ".turbo": true, ".vercel": true,
	".output": true, "storybook-static": true, "deriveddata": true, ".gradle": true, ".dart_tool": true,
	"__pycache__": true, ".mypy_cache": true, ".pytest_cache": true, ".ruff_cache": true, ".tox": true, ".nox": true,
	".eggs": true, ".terraform": true, ".serverless": true, ".expo": true, ".idea": true, ".vs": true, "_build": true,
	".cache": true, ".sass-cache": true, ".docusaurus": true, ".webpack": true, "bazel-out": true, "bazel-bin": true,
}

var lockfiles = map[string]bool{
	"package-lock.json": true, "npm-shrinkwrap.json": true, "yarn.lock": true, "pnpm-lock.yaml": true, "bun.lockb": true,
	"bun.lock": true, "gemfile.lock": true, "composer.lock": true, "cargo.lock": true, "poetry.lock": true,
	"pipfile.lock": true, "uv.lock": true, "pdm.lock": true, "go.sum": true, "pubspec.lock": true,
	"packages.lock.json": true, "mix.lock": true, "podfile.lock": true, "flake.lock": true, "deno.lock": true,
	"gradle.lockfile": true, "conan.lock": true, "paket.lock": true, "shard.lock": true, "manifest.toml": false,
}

var systemFiles = map[string]bool{".ds_store": true, "thumbs.db": true, "desktop.ini": true, "ehthumbs.db": true, "icon\r": true}

// Walk lists the files under root. skip holds absolute folders to leave out:
// the tool's own output folder, and in multi mode the datasets that get their
// own report.
func Walk(root string, skip []string, opt *model.Options) (*model.Dataset, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", root)
	}
	ds := &model.Dataset{Name: filepath.Base(root), Root: root}

	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if err != nil {
			ds.Errors = append(ds.Errors, fmt.Sprintf("%s: %v", rel, err))
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if p == root {
				return nil
			}
			for _, s := range skip {
				if p == s {
					return filepath.SkipDir
				}
			}
			if vcsDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			ds.Errors = append(ds.Errors, fmt.Sprintf("%s: %v", rel, ierr))
			return nil
		}
		f := &model.File{Path: rel, Abs: p, Size: info.Size(), ModTime: info.ModTime().UTC()}
		if info.Mode()&fs.ModeSymlink != 0 {
			f.Size = 0
			f.Type, f.Subtype, f.Unit = model.Other, "Symlink", model.Files
			f.Excluded = model.ExSymlink
		} else if !info.Mode().IsRegular() {
			return nil
		} else if r := dirReason(root, rel); r != "" {
			f.Excluded = r
		}
		ds.Files = append(ds.Files, f)
		if len(ds.Files)%5000 == 0 {
			opt.Say(fmt.Sprintf("Listed %d files", len(ds.Files)))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(ds.Files, func(i, j int) bool { return ds.Files[i].Path < ds.Files[j].Path })
	opt.Say(fmt.Sprintf("Listed %d files; reading and classifying", len(ds.Files)))

	readAll(ds, opt)
	for _, f := range ds.Files {
		if f.Type == "" {
			f.Type, f.Subtype = Classify(f.Path, f.Head)
		}
		if f.Unit == "" {
			f.Unit = model.DefaultUnit(f.Type)
		}
		if f.Unit == model.Files {
			f.Units = 1
		}
		if f.Excluded == "" {
			f.Excluded = nameReason(f)
		}
		f.Head = nil // analysers reopen files; keeping heads costs memory on big datasets
	}
	markDuplicates(ds)
	return ds, nil
}

var venvCache sync.Map

// dirReason returns why a file's folder keeps it out of the sample.
func dirReason(root, rel string) string {
	parts := strings.Split(rel, "/")
	for i, part := range parts[:len(parts)-1] {
		low := strings.ToLower(part)
		if vendoredDirs[low] {
			return model.ExVendored
		}
		if buildDirs[low] || strings.HasSuffix(low, ".egg-info") || strings.HasPrefix(low, "cmake-build-") {
			return model.ExBuild
		}
		dir := filepath.Join(root, filepath.FromSlash(strings.Join(parts[:i+1], "/")))
		isVenv, ok := venvCache.Load(dir)
		if !ok {
			_, err := os.Stat(filepath.Join(dir, "pyvenv.cfg"))
			isVenv = err == nil
			venvCache.Store(dir, isVenv)
		}
		if isVenv.(bool) {
			return model.ExVendored
		}
	}
	return ""
}

// readAll hashes every file that could be sampled and keeps its first bytes.
func readAll(ds *model.Dataset, opt *model.Options) {
	workers := opt.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	jobs := make(chan *model.File)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 1<<20)
			for f := range jobs {
				if err := hashFile(f, buf); err != nil {
					f.Error = err.Error()
					f.Excluded = model.ExUnreadable
				}
				mu.Lock()
				done++
				if done%2000 == 0 {
					opt.Say(fmt.Sprintf("Read %d of %d files", done, len(ds.Files)))
				}
				mu.Unlock()
			}
		}()
	}
	for _, f := range ds.Files {
		if f.Excluded == "" {
			jobs <- f
		}
	}
	close(jobs)
	wg.Wait()
}

func hashFile(f *model.File, buf []byte) error {
	fh, err := os.Open(f.Abs)
	if err != nil {
		return err
	}
	defer fh.Close()
	h := sha256.New()
	head := make([]byte, 0, HeadSize)
	for {
		n, err := fh.Read(buf)
		if n > 0 {
			if len(head) < HeadSize {
				take := min(n, HeadSize-len(head))
				head = append(head, buf[:take]...)
			}
			h.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	f.Head = head
	f.SHA256 = hex.EncodeToString(h.Sum(nil))
	return nil
}

var generatedSuffixes = []string{
	".pb.go", "_pb2.py", "_pb2_grpc.py", ".pb.h", ".pb.cc", ".g.dart", ".freezed.dart", ".designer.cs",
	".generated.cs", ".g.cs", "_generated.go", ".gen.go", ".pb.ts", "_pb.js", "_grpc_pb.js",
}

var minifiedSuffixes = []string{".min.js", ".min.css", "-min.js", ".min.mjs", ".bundle.js", ".chunk.js", ".min.map"}

// nameReason applies the exclusion rules that need only the name and the
// first bytes. Content rules (minified by line length, secrets inside files)
// run in the analysers.
func nameReason(f *model.File) string {
	base := path.Base(f.Path)
	low := strings.ToLower(base)
	switch {
	case systemFiles[low] || strings.HasPrefix(low, "._"):
		return model.ExSystem
	case isSecretName(f.Path, f.Head):
		f.SecretRules = append(f.SecretRules, "secret file name")
		return model.ExSecret
	case lockfiles[low]:
		return model.ExLockfile
	case f.Subtype == "Build output" || f.Subtype == "Object file":
		return model.ExBuild
	case f.Size == 0:
		return model.ExEmpty
	}
	for _, s := range minifiedSuffixes {
		if strings.HasSuffix(low, s) {
			return model.ExMinified
		}
	}
	for _, s := range generatedSuffixes {
		if strings.HasSuffix(low, s) {
			return model.ExGenerated
		}
	}
	if (f.Type == model.Code || f.Type == model.Text) && isGeneratedHead(f.Head) {
		return model.ExGenerated
	}
	return ""
}

func isGeneratedHead(h []byte) bool {
	// Only the first few lines count; a later mention is usually prose.
	lines := bytes.SplitN(h, []byte("\n"), 8)
	if len(lines) > 7 {
		lines = lines[:7]
	}
	top := strings.ToLower(string(bytes.Join(lines, []byte("\n"))))
	switch {
	case strings.Contains(top, "@generated"):
		return true
	case strings.Contains(top, "do not edit") && (strings.Contains(top, "generated") || strings.Contains(top, "autogenerated")):
		return true
	case strings.Contains(top, "<auto-generated"):
		return true
	case strings.Contains(top, "this file was automatically generated"), strings.Contains(top, "this file is automatically generated"):
		return true
	}
	return false
}

var secretNames = map[string]bool{
	".env": true, "id_rsa": true, "id_dsa": true, "id_ecdsa": true, "id_ed25519": true, "credentials.json": true,
	".git-credentials": true, ".htpasswd": true, "secrets.yml": true, "secrets.yaml": true, "secrets.json": true,
	"master.key": true, "credentials.yml.enc": true, ".dockercfg": true, "keystore.properties": true,
	"local.properties": false, "google-services.json": false,
}

var secretExt = map[string]bool{".pem": true, ".p12": true, ".pfx": true, ".jks": true, ".keystore": true, ".kdbx": true, ".ppk": true, ".p8": true}

var envTemplates = []string{".example", ".sample", ".template", ".dist", ".tmpl", ".defaults.example"}

func isSecretName(rel string, head []byte) bool {
	low := strings.ToLower(path.Base(rel))
	if secretNames[low] {
		return true
	}
	if strings.HasPrefix(low, ".env.") {
		for _, t := range envTemplates {
			if strings.HasSuffix(low, t) {
				return false
			}
		}
		return true
	}
	e := path.Ext(low)
	if secretExt[e] {
		return true
	}
	if e == ".key" && bytes.Contains(head, []byte("-----BEGIN")) {
		return true
	}
	if strings.HasPrefix(low, "client_secret") && e == ".json" {
		return true
	}
	if strings.Contains(low, "service-account") && e == ".json" && bytes.Contains(head, []byte("private_key")) {
		return true
	}
	if strings.HasSuffix(strings.ToLower(rel), ".aws/credentials") {
		return true
	}
	switch low {
	case ".npmrc", ".yarnrc.yml", ".pypirc", ".netrc", "_netrc", "pip.conf", ".gem/credentials":
		lh := bytes.ToLower(head)
		return bytes.Contains(lh, []byte("auth")) || bytes.Contains(lh, []byte("password")) || bytes.Contains(lh, []byte("token"))
	}
	return false
}

func markDuplicates(ds *model.Dataset) {
	first := map[string]string{}
	for _, f := range ds.Files { // already sorted by path
		if f.Excluded != "" || f.SHA256 == "" {
			continue
		}
		if orig, ok := first[f.SHA256]; ok {
			f.Excluded = model.ExDuplicate
			f.DuplicateOf = orig
			continue
		}
		first[f.SHA256] = f.Path
	}
}
