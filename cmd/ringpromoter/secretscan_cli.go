package main

import (
	"fmt"
	"os"

	"github.com/example/ring-promoter/internal/secretscan"
)

// runSecretScan is `ringpromoter -scan-secrets DIR`: the built-in scanner on
// a local checkout. Exit 0 when clean, 1 on findings, 2 on error.
func runSecretScan(dir string) int {
	salt := []byte(os.Getenv("RP_SECRETSCAN_SALT"))
	found, st, err := secretscan.ScanDir(dir, secretscan.Options{Salt: salt})
	if err != nil {
		fmt.Fprintln(os.Stderr, "secret scan:", err)
		return 2
	}
	for _, f := range found {
		fmt.Printf("%-8s %-20s %s:%d  %s  [%s]\n", f.Severity, f.Rule, f.File, f.Line, f.Masked, f.ID())
	}
	fmt.Fprintf(os.Stderr, "%d file(s) scanned, %d allowlisted, %d finding(s)\n", st.Files, st.Skipped, len(found))
	if len(found) > 0 {
		return 1
	}
	return 0
}
