package main

import (
	"fmt"
	"io"

	"github.com/otuschhoff/csspdf/internal/pdfdump"
)

func runPDFDump(program string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		printPDFDumpUsage(stderr, program)
		return exitUsage
	}
	if isHelpArgument(args[0]) {
		printPDFDumpUsage(stdout, program)
		return exitOK
	}
	if err := pdfdump.DumpPDFTo(args[0], stdout, pdfdump.DefaultLimits()); err != nil {
		fmt.Fprintf(stderr, "Error dumping PDF: %v\n", err)
		return exitError
	}
	return exitOK
}

func printPDFDumpUsage(w io.Writer, program string) {
	fmt.Fprintf(w, "Usage: %s <pdf-file>\n", program)
	fmt.Fprintln(w, "\nDisplays PDF object streams with bounded decompression.")
}
