package main

import (
	"fmt"
	"os"
)

func runUI(args []string) int {
	fmt.Fprintln(os.Stderr, "The browser page is not built yet. Use: data-sample-report scan FOLDER")
	printUsage(os.Stderr)
	return 2
}
