// Command macroopt is the in-repo dev tool for discovering a compact SQL
// macro vocabulary over the builtin metric catalog (READ-ONLY — see
// macroopt's package doc). It is deliberately a five-line wrapper: the
// engine lives in internal/macroopt beside the expansion pipeline it
// validates against, so there is exactly one implementation.
package main

import (
	"os"

	"github.com/ChristianWSmith/spectra/internal/macroopt"
)

func main() {
	os.Exit(macroopt.Run(os.Args[1:], os.Stdout, os.Stderr))
}
