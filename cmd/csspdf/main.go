// Command csspdf provides CLI utilities for DOM inspection, example
// generation, and bounded PDF stream dumping.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/otuschhoff/csspdf"
)

const (
	exitOK        = 0
	exitError     = 1
	exitUsage     = 2
	outputDirPerm = 0o750
)

func main() {
	os.Exit(runCLI(os.Args[0], os.Args[1:], os.Stdout, os.Stderr))
}

func runCLI(program string, args []string, stdout, stderr io.Writer) int {
	program = filepath.Base(program)
	if len(args) == 0 {
		printCLIUsage(stderr, program)
		return exitUsage
	}

	switch args[0] {
	case "dom-parse":
		return runDOMParse(program+" dom-parse", args[1:], stdout, stderr)
	case "gen-example":
		return runGenExample(program+" gen-example", args[1:], stdout, stderr)
	case "pdfdump":
		return runPDFDump(program+" pdfdump", args[1:], stdout, stderr)
	case "version", "-version", "--version":
		fmt.Fprintf(stdout, "%s version %s\n", program, version)
		return exitOK
	case "help", "-h", "--help":
		printCLIUsage(stdout, program)
		return exitOK
	default:
		fmt.Fprintf(stderr, "Error: unknown command %q\n\n", args[0])
		printCLIUsage(stderr, program)
		return exitUsage
	}
}

func printCLIUsage(w io.Writer, program string) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintf(w, "  %s <command> [options]\n", program)
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  dom-parse    Render an HTML template and print its DOM")
	fmt.Fprintln(w, "  gen-example  Generate or verify example documents")
	fmt.Fprintln(w, "  pdfdump      Display PDF object streams")
	fmt.Fprintln(w, "  version      Print version and exit")
	fmt.Fprintln(w)
	fmt.Fprintf(w, "Use '%s <command> -h' for command-specific options.\n", program)
}

func isHelpArgument(arg string) bool {
	return arg == "help" || arg == "-h" || arg == "--help"
}

func formatCommandError(err error) string {
	var diagnosticErr *csspdf.DiagnosticError
	if !errors.As(err, &diagnosticErr) {
		return err.Error()
	}
	return fmt.Sprintf("%s (%s): %v", diagnosticErr.Code, diagnosticErr.Stage, diagnosticErr.Err)
}
