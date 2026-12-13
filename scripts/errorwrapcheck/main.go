package main

import (
	"golang.org/x/tools/go/analysis/singlechecker"

	"github.com/otuschhoff/csspdf/internal/errorwrapcheck"
)

func main() {
	singlechecker.Main(errorwrapcheck.Analyzer)
}
