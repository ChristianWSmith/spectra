// Command applycheck runs the write-back payload analyzer over a package
// pattern. It is wired into `make lint` beside golangci-lint: a custom
// analyzer cannot load into golangci-lint's fixed govet set, so the repo
// runs the same go/analysis driver the vet toolchain would
// (go vet -vettool) with singlechecker instead.
package main

import (
	"github.com/ChristianWSmith/spectra/internal/writeback/applycheck"
	"golang.org/x/tools/go/analysis/singlechecker"
)

func main() { singlechecker.Main(applycheck.Analyzer) }
