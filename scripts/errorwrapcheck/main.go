// Command errorwrapcheck runs the internal/errorwrapcheck analyzer as a
// standalone singlechecker tool.
package main

import (
	"golang.org/x/tools/go/analysis/singlechecker"

	"github.com/otuschhoff/csspdf/internal/errorwrapcheck"
)

func main() {
	singlechecker.Main(errorwrapcheck.Analyzer)
}
