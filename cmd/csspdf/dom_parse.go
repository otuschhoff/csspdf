package main

import (
	"bytes"
	"errors"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/net/html"
)

const (
	maxDOMParseInputBytes    = 16 * 1024 * 1024
	maxDOMParseRenderedBytes = 16 * 1024 * 1024
	maxDOMPrintDepth         = 512
)

type domPalette struct {
	reset, dim, nodeType, tag, attr, attrVal, text, comment string
}

func domPaletteForWriter(w io.Writer) domPalette {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return domPalette{}
	}
	file, ok := w.(*os.File)
	if !ok || file != os.Stdout {
		return domPalette{}
	}
	info, err := file.Stat()
	if err != nil || (info.Mode()&os.ModeCharDevice) == 0 {
		return domPalette{}
	}
	return domPalette{
		reset:    "\033[0m",
		dim:      "\033[2m",
		nodeType: "\033[36m",
		tag:      "\033[32m",
		attr:     "\033[35m",
		attrVal:  "\033[33m",
		text:     "\033[37m",
		comment:  "\033[90m",
	}
}

type boundedBuffer struct {
	buf bytes.Buffer
	max int64
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if int64(b.buf.Len())+int64(len(p)) > b.max {
		return 0, fmt.Errorf("rendered template exceeds %d-byte limit", b.max)
	}
	return b.buf.Write(p) //nolint:wrapcheck // bytes.Buffer.Write never fails except OOM panic
}

func readBoundedDOMTemplate(path string) (string, error) {
	file, err := os.Open(path) //nolint:gosec // CLI tool intentionally opens user-specified file argument
	if err != nil {
		return "", fmt.Errorf("open template: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("stat template: %w", err)
	}
	if info.IsDir() {
		return "", errors.New("path is a directory")
	}
	if info.Size() > maxDOMParseInputBytes {
		return "", fmt.Errorf("file size %d exceeds %d-byte limit", info.Size(), maxDOMParseInputBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxDOMParseInputBytes+1))
	if err != nil {
		return "", fmt.Errorf("read template: %w", err)
	}
	if int64(len(raw)) > maxDOMParseInputBytes {
		return "", fmt.Errorf("file exceeds %d-byte limit", maxDOMParseInputBytes)
	}
	return string(raw), nil
}

func runDOMParse(program string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		printDOMParseUsage(stderr, program)
		return exitUsage
	}
	if isHelpArgument(args[0]) {
		printDOMParseUsage(stdout, program)
		return exitOK
	}

	input := args[0]
	source, err := readBoundedDOMTemplate(input)
	if err != nil {
		fmt.Fprintf(stderr, "Error parsing template %q: %v\n", input, err)
		return exitError
	}
	tmpl, err := template.New(filepath.Base(input)).Parse(source)
	if err != nil {
		fmt.Fprintf(stderr, "Error parsing template %q: %v\n", input, err)
		return exitError
	}

	rendered := boundedBuffer{max: maxDOMParseRenderedBytes}
	if err = tmpl.Execute(&rendered, nil); err != nil {
		fmt.Fprintf(stderr, "Error executing template %q: %v\n", input, err)
		return exitError
	}

	doc, err := html.Parse(&rendered.buf)
	if err != nil {
		fmt.Fprintf(stderr, "Error parsing rendered DOM %q: %v\n", input, err)
		return exitError
	}

	palette := domPaletteForWriter(stdout)
	fmt.Fprintf(stdout, "%sDOM%s %s(%s)%s\n", palette.nodeType, palette.reset, palette.dim, input, palette.reset)
	printNodeWithPalette(stdout, doc, 0, palette)
	return exitOK
}

func printDOMParseUsage(w io.Writer, program string) {
	fmt.Fprintf(w, "Usage: %s <input-html-file>\n", program)
}

func printNode(writer io.Writer, n *html.Node, depth int) {
	printNodeWithPalette(writer, n, depth, domPaletteForWriter(writer))
}

func printNodeWithPalette(writer io.Writer, n *html.Node, depth int, p domPalette) {
	if n == nil || depth > maxDOMPrintDepth {
		return
	}

	indent := strings.Repeat("  ", depth)
	kind := nodeKind(n)

	switch n.Type {
	case html.DocumentNode:
		fmt.Fprintf(writer, "%s%s%s%s\n", indent, p.nodeType, kind, p.reset)
	case html.DoctypeNode:
		fmt.Fprintf(writer, "%s%s%s%s %s%s%s\n", indent, p.nodeType, kind, p.reset, p.tag, n.Data, p.reset)
	case html.ElementNode:
		fmt.Fprintf(writer, "%s%s%s%s %s<%s%s%s%s", indent, p.nodeType, kind, p.reset, p.dim, p.tag, n.Data, p.reset, p.dim)
		for _, attr := range n.Attr {
			fmt.Fprintf(writer, " %s%s%s=%s\"%s\"%s", p.attr, attr.Key, p.dim, p.attrVal, attr.Val, p.dim)
		}
		fmt.Fprintf(writer, ">%s\n", p.reset)
	case html.TextNode:
		text := strings.TrimSpace(n.Data)
		if text == "" {
			break
		}
		fmt.Fprintf(writer, "%s%s%s%s \"%s%s%s\"\n", indent, p.nodeType, kind, p.reset, p.text, text, p.reset)
	case html.CommentNode:
		fmt.Fprintf(writer, "%s%s%s%s %s<!-- %s -->%s\n", indent, p.nodeType, kind, p.reset, p.comment, n.Data, p.reset)
	case html.ErrorNode, html.RawNode:
		fmt.Fprintf(writer, "%s%s%s%s\n", indent, p.nodeType, kind, p.reset)
	default:
		fmt.Fprintf(writer, "%s%s%s%s\n", indent, p.nodeType, kind, p.reset)
	}

	for child := n.FirstChild; child != nil; child = child.NextSibling {
		printNodeWithPalette(writer, child, depth+1, p)
	}
}

func nodeKind(n *html.Node) string {
	switch n.Type {
	case html.ErrorNode:
		return "ErrorNode"
	case html.TextNode:
		return "TextNode"
	case html.DocumentNode:
		return "DocumentNode"
	case html.ElementNode:
		return "ElementNode"
	case html.CommentNode:
		return "CommentNode"
	case html.DoctypeNode:
		return "DoctypeNode"
	case html.RawNode:
		return "RawNode"
	default:
		return "UnknownNode"
	}
}
