package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/QUERYLYTIC/data-sample-report/internal/ui"
)

func runUI(args []string) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	home, _ := os.UserHomeDir()
	out := fs.String("out", filepath.Join(home, "data-sample-reports"), "folder to save reports in")
	noBrowser := fs.Bool("no-browser", false, "print the link instead of opening the browser")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	abs, err := filepath.Abs(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	if err := ui.Run(abs, !*noBrowser); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		return 1
	}
	return 0
}
