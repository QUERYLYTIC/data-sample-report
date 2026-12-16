// Command data-sample-report describes a dataset completely and picks a 10%
// sample of it, then puts both in one zip the data owner can review and send.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/QUERYLYTIC/data-sample-report/internal/ai"
	"github.com/QUERYLYTIC/data-sample-report/internal/model"
	"github.com/QUERYLYTIC/data-sample-report/internal/report"
	"github.com/QUERYLYTIC/data-sample-report/internal/scan"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `data-sample-report %s

Describes all the data in a folder and picks a 10%% sample of it, then writes
both into one zip you can review before sending.

Usage:
  data-sample-report                 open the page in your browser
  data-sample-report ui [--out DIR] [--no-browser]
                                     same as above
  data-sample-report scan FOLDER     make the report from the command line
  data-sample-report version

Options for scan:
`

func main() {
	report.ToolVersion = version
	// AI and GitHub keys may sit in a .env file next to the program. A .env
	// inside the folder being scanned is never read.
	if exe, err := os.Executable(); err == nil {
		ai.LoadDotEnv(filepath.Join(filepath.Dir(exe), ".env"))
	}
	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "", "ui":
		os.Exit(runUI(args))
	case "scan":
		os.Exit(runScan(args, os.Stdout, os.Stderr))
	case "version", "--version", "-v":
		fmt.Println(version)
	case "help", "-h", "--help":
		printUsage(os.Stdout)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		printUsage(os.Stderr)
		os.Exit(2)
	}
}

type scanFlags struct {
	fs             *flag.FlagSet
	out            *string
	single, multi  *bool
	mask           *bool
	github         *bool
	ai             *bool
	llm, model     *string
	commitMessages *bool
	seed           *int64
	noFFmpeg       *bool
	quiet          *bool
}

func newScanFlags(w io.Writer) *scanFlags {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(w)
	return &scanFlags{
		fs:             fs,
		out:            fs.String("out", "data-sample-reports", "folder to write the report and zip into"),
		single:         fs.Bool("single", false, "treat the folder as one dataset"),
		multi:          fs.Bool("multi", false, "make one report per subfolder"),
		mask:           fs.Bool("mask-names", false, "replace folder and file names with short hashes"),
		github:         fs.Bool("github", false, "add pull request and issue counts from GitHub (uses your gh login or GITHUB_TOKEN)"),
		ai:             fs.Bool("ai", false, "add a short AI-written description (names and counts only are sent)"),
		llm:            fs.String("llm", "anthropic", "AI provider for --ai: anthropic, openai or gemini"),
		model:          fs.String("model", "", "AI model for --ai (default depends on --llm)"),
		commitMessages: fs.Bool("commit-messages", false, "add commit subjects, with emails and links removed"),
		seed:           fs.Int64("seed", 0, "random seed for the sample (default: derived from the data, so reruns match)"),
		noFFmpeg:       fs.Bool("no-ffmpeg", false, "never use ffmpeg, even if it is installed"),
		quiet:          fs.Bool("quiet", false, "print only the result"),
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, usage, version)
	f := newScanFlags(w)
	f.fs.PrintDefaults()
}

// parseInterleaved lets flags come before or after the folder.
func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func runScan(args []string, stdout, stderr io.Writer) int {
	f := newScanFlags(stderr)
	pos, err := parseInterleaved(f.fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 {
		fmt.Fprintln(stderr, "scan needs exactly one folder")
		return 2
	}
	if *f.single && *f.multi {
		fmt.Fprintln(stderr, "use --single or --multi, not both")
		return 2
	}
	mode := "auto"
	if *f.single {
		mode = "single"
	} else if *f.multi {
		mode = "multi"
	}
	opt := &model.Options{
		Out: *f.out, Mode: mode, MaskNames: *f.mask, GitHub: *f.github, AI: *f.ai,
		LLM: strings.ToLower(*f.llm), Model: *f.model, CommitMessages: *f.commitMessages,
		Seed: *f.seed, NoFFmpeg: *f.noFFmpeg,
	}
	if !*f.quiet {
		opt.Progress = func(s string) { fmt.Fprintln(stderr, s) }
	}
	res, err := scan.Run(pos[0], opt)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	printResult(stdout, res)
	return 0
}

func printResult(w io.Writer, res *scan.Result) {
	for _, d := range res.Datasets {
		m := d.Meta
		fmt.Fprintf(w, "\n%s: %d files, %s\n", d.Name, m.Totals.Files, report.Bytes(m.Totals.Bytes))
		for _, g := range m.Groups {
			if g.EligibleUnits == 0 {
				continue
			}
			fmt.Fprintf(w, "  %-9s %14s %-8s eligible, %14s sampled (%.2f%%)\n", g.Type,
				report.Units(g.EligibleUnits, g.Unit), g.Unit, report.Units(g.SampledUnits, g.Unit), g.Percent)
		}
	}
	fmt.Fprintln(w)
	if res.Zip != "" {
		fmt.Fprintln(w, "Zip:    ", res.Zip)
	}
	if len(res.Parts) > 0 {
		fmt.Fprintf(w, "The zip was too big for one upload, so it is in %d parts. Upload all of them:\n", len(res.Parts))
		for _, p := range res.Parts {
			fmt.Fprintln(w, "  ", p)
		}
		fmt.Fprintln(w, report.JoinHelp(filepath.Base(strings.TrimSuffix(res.Parts[0], ".001"))))
	}
	fmt.Fprintln(w, "Folder: ", res.RunDir)
	fmt.Fprintln(w, "Review the zip before you send it.")
}
