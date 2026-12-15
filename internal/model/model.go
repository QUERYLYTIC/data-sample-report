// Package model holds the types shared by every stage of a scan.
package model

import "time"

// Type is the broad kind of a file. Each type has its own sampling unit.
type Type string

const (
	Code     Type = "code"
	Text     Type = "text"
	Document Type = "document"
	Table    Type = "table"
	Image    Type = "image"
	Audio    Type = "audio"
	Video    Type = "video"
	CAD      Type = "cad"
	Other    Type = "other"
)

// Types lists every type in report order.
var Types = []Type{Code, Text, Document, Table, Image, Audio, Video, CAD, Other}

// Unit is what "10%" is measured in for a file.
type Unit string

const (
	Tokens  Unit = "tokens"
	Rows    Unit = "rows"
	Seconds Unit = "seconds"
	Files   Unit = "files"
)

// DefaultUnit is the unit a type uses when its analyser can measure it.
func DefaultUnit(t Type) Unit {
	switch t {
	case Code, Text, Document:
		return Tokens
	case Table:
		return Rows
	case Audio, Video:
		return Seconds
	}
	return Files
}

// Reasons a file is kept out of the sample. Excluded files still appear in the
// inventory and the metadata totals.
const (
	ExVendored   = "vendored dependency"
	ExBuild      = "build output"
	ExGenerated  = "generated"
	ExMinified   = "minified"
	ExLockfile   = "lockfile"
	ExDuplicate  = "duplicate"
	ExSecret     = "secret"
	ExEmpty      = "empty"
	ExUnreadable = "unreadable"
	ExSymlink    = "symlink"
	ExSystem     = "system file"
)

// SampleRate is fixed: the tool always samples 10%.
const SampleRate = 0.10

// Target is the number of units the sample aims for: 10% of the eligible
// units. Whole-unit amounts (files, rows) are rounded, with at least one
// when any exist.
func Target(u Unit, eligibleUnits float64) float64 {
	t := eligibleUnits * SampleRate
	if u == Files || u == Rows {
		t = float64(int64(t + 0.5))
		if t < 1 && eligibleUnits > 0 {
			t = 1
		}
	}
	return t
}

// File is one file of the complete data.
type File struct {
	Path        string         `json:"path"`
	Abs         string         `json:"-"`
	Size        int64          `json:"size"`
	ModTime     time.Time      `json:"modified"`
	SHA256      string         `json:"sha256,omitempty"`
	Type        Type           `json:"type"`
	Subtype     string         `json:"subtype"`
	Unit        Unit           `json:"unit"`
	Units       float64        `json:"units"`
	Excluded    string         `json:"excluded,omitempty"`
	DuplicateOf string         `json:"duplicate_of,omitempty"`
	SecretRules []string       `json:"secret_rules,omitempty"`
	Details     map[string]any `json:"details,omitempty"`
	Error       string         `json:"error,omitempty"`

	// Cuttable is true when the sampler may take part of the file.
	Cuttable bool `json:"-"`
	// Head holds the first bytes of the file, for classification and checks.
	Head []byte `json:"-"`

	Sampled     bool    `json:"sampled"`
	SampleUnits float64 `json:"sample_units,omitempty"`
	Slice       string  `json:"slice,omitempty"`
	SamplePath  string  `json:"sample_path,omitempty"`
}

// Eligible reports whether the file may enter the sample.
func (f *File) Eligible() bool { return f.Excluded == "" && f.Error == "" }

// SetDetail records a type-specific fact about the file.
func (f *File) SetDetail(k string, v any) {
	if f.Details == nil {
		f.Details = map[string]any{}
	}
	f.Details[k] = v
}

// GitInfo holds counts read from a local git repository. No names, emails,
// branch names or messages unless CommitMessages is filled on request.
type GitInfo struct {
	Commits        int      `json:"commits"`
	CommitsOnHead  int      `json:"commits_on_head"`
	Merges         int      `json:"merges"`
	FirstCommit    string   `json:"first_commit,omitempty"`
	LastCommit     string   `json:"last_commit,omitempty"`
	ActiveMonths   int      `json:"active_months"`
	Contributors   int      `json:"contributors"`
	LocalBranches  int      `json:"local_branches"`
	RemoteBranches int      `json:"remote_branches"`
	Tags           int      `json:"tags"`
	GitDirBytes    int64    `json:"git_dir_bytes"`
	CommitMessages []string `json:"commit_messages,omitempty"`
	Note           string   `json:"note,omitempty"`

	// GitHubRepo is owner/name from the origin remote. Used only for the
	// opt-in GitHub counts and never written out.
	GitHubRepo string `json:"-"`
}

// GitHubInfo holds pull request and issue counts read from GitHub.
type GitHubInfo struct {
	PullRequestsOpen   int    `json:"pull_requests_open"`
	PullRequestsMerged int    `json:"pull_requests_merged"`
	PullRequestsClosed int    `json:"pull_requests_closed"`
	IssuesOpen         int    `json:"issues_open"`
	IssuesClosed       int    `json:"issues_closed"`
	Note               string `json:"note,omitempty"`
}

// Dataset is one folder being reported on.
type Dataset struct {
	Name   string
	Root   string
	Files  []*File
	Errors []string
	Notes  []string
	Git    *GitInfo
	GitHub *GitHubInfo
	AI     string
	AINote string
	Seed   int64
}

// Note records something the owner should know about the run.
func (d *Dataset) Note(s string) { d.Notes = append(d.Notes, s) }

// Options control a scan.
type Options struct {
	Out            string
	Mode           string // auto, single or multi
	MaskNames      bool
	GitHub         bool
	AI             bool
	LLM            string
	Model          string
	CommitMessages bool
	Seed           int64
	NoFFmpeg       bool
	Workers        int
	Progress       func(string)
}

// Say reports progress if a callback is set.
func (o *Options) Say(s string) {
	if o != nil && o.Progress != nil {
		o.Progress(s)
	}
}
