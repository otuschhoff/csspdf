package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestRunPrintsRenderedDOM(t *testing.T) {
	input := filepath.Join(t.TempDir(), "document.html")
	if err := os.WriteFile(input, []byte(`<!doctype html><p class="message">Hello</p>`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if exitCode := runDOMParse("csspdf dom-parse", []string{input}, &stdout, &stderr); exitCode != 0 {
		t.Fatalf("exit code = %d, stderr = %q", exitCode, stderr.String())
	}
	for _, expected := range []string{"DocumentNode", "ElementNode", "message", "Hello"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Fatalf("output does not contain %q: %q", expected, stdout.String())
		}
	}
}

func TestRunRejectsInvalidArguments(t *testing.T) {
	var stderr bytes.Buffer
	if exitCode := runDOMParse("csspdf dom-parse", nil, &bytes.Buffer{}, &stderr); exitCode != 2 {
		t.Fatalf("exit code = %d, want 2", exitCode)
	}
	if !strings.Contains(stderr.String(), "Usage: csspdf dom-parse") {
		t.Fatalf("missing usage message: %q", stderr.String())
	}
}

func TestRunReportsTemplateReadFailure(t *testing.T) {
	var stderr bytes.Buffer
	if exitCode := runDOMParse("csspdf dom-parse", []string{filepath.Join(t.TempDir(), "missing.html")}, &bytes.Buffer{}, &stderr); exitCode != 1 {
		t.Fatalf("exit code = %d, want 1", exitCode)
	}
	if !strings.Contains(stderr.String(), "Error parsing template") {
		t.Fatalf("missing parse error: %q", stderr.String())
	}
}

func TestPrintNodeHandlesAllNodeKinds(t *testing.T) {
	var out bytes.Buffer
	for _, nodeType := range []html.NodeType{html.ErrorNode, html.RawNode, html.CommentNode, html.NodeType(99)} {
		printNode(&out, &html.Node{Type: nodeType, Data: "sample"}, 0)
	}
	got := out.String()
	for _, expected := range []string{"ErrorNode", "RawNode", "CommentNode", "UnknownNode"} {
		if !strings.Contains(got, expected) {
			t.Fatalf("expected %q in output, got %q", expected, got)
		}
	}
}

func TestLoadOfficeSuiteCatalogReportsMissingFile(t *testing.T) {
	if _, err := loadOfficeSuiteCatalog(t.TempDir()); err == nil || !strings.Contains(err.Error(), "read office-suite catalog") {
		t.Fatalf("expected wrapped catalog read error, got %v", err)
	}
}

func TestDOMParseBoundsNoANSIPollutionDirectoriesAndExpansionLimit(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	// 1. Directory input must be rejected cleanly.
	var stderr bytes.Buffer
	if code := runDOMParse("csspdf dom-parse", []string{tmpDir}, &bytes.Buffer{}, &stderr); code != exitError || !strings.Contains(stderr.String(), "directory") {
		t.Fatalf("directory input code=%d stderr=%q, want exitError with directory message", code, stderr.String())
	}

	// 2. Non-TTY buffers must receive clean text with zero ANSI escape sequences.
	validFile := filepath.Join(tmpDir, "clean.html")
	if err := os.WriteFile(validFile, []byte(`<div data-k="v"><!-- note -->Plain</div>`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	stderr.Reset()
	if code := runDOMParse("csspdf dom-parse", []string{validFile}, &stdout, &stderr); code != exitOK {
		t.Fatalf("runDOMParse(clean.html) code=%d stderr=%q", code, stderr.String())
	}
	if strings.Contains(stdout.String(), "\033[") {
		t.Fatalf("expected zero ANSI escape codes on non-TTY writer, got %q", stdout.String())
	}

	// 3. Nested template amplification ("billion laughs") exceeding maxDOMParseRenderedBytes must fail without OOM.
	bombTemplate := `{{define "t0"}}0123456789ABCDEF{{end}}` +
		`{{define "t1"}}{{template "t0"}}{{template "t0"}}{{template "t0"}}{{template "t0"}}{{template "t0"}}{{template "t0"}}{{template "t0"}}{{template "t0"}}{{end}}` +
		`{{define "t2"}}{{template "t1"}}{{template "t1"}}{{template "t1"}}{{template "t1"}}{{template "t1"}}{{template "t1"}}{{template "t1"}}{{template "t1"}}{{end}}` +
		`{{define "t3"}}{{template "t2"}}{{template "t2"}}{{template "t2"}}{{template "t2"}}{{template "t2"}}{{template "t2"}}{{template "t2"}}{{template "t2"}}{{end}}` +
		`{{define "t4"}}{{template "t3"}}{{template "t3"}}{{template "t3"}}{{template "t3"}}{{template "t3"}}{{template "t3"}}{{template "t3"}}{{template "t3"}}{{end}}` +
		`{{define "t5"}}{{template "t4"}}{{template "t4"}}{{template "t4"}}{{template "t4"}}{{template "t4"}}{{template "t4"}}{{template "t4"}}{{template "t4"}}{{end}}` +
		`{{define "t6"}}{{template "t5"}}{{template "t5"}}{{template "t5"}}{{template "t5"}}{{template "t5"}}{{template "t5"}}{{template "t5"}}{{template "t5"}}{{end}}` +
		`{{define "t7"}}{{template "t6"}}{{template "t6"}}{{template "t6"}}{{template "t6"}}{{template "t6"}}{{template "t6"}}{{template "t6"}}{{template "t6"}}{{end}}` +
		`{{template "t7"}}`
	bombFile := filepath.Join(tmpDir, "bomb.html")
	if err := os.WriteFile(bombFile, []byte(bombTemplate), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := runDOMParse("csspdf dom-parse", []string{bombFile}, &bytes.Buffer{}, &stderr); code != exitError || !strings.Contains(stderr.String(), "exceeds") {
		t.Fatalf("bomb template code=%d stderr=%q, want bounded byte-limit failure", code, stderr.String())
	}

	// 4. Deep DOM trees stop at maxDOMPrintDepth without stack overflow.
	root := &html.Node{Type: html.ElementNode, Data: "div"}
	cur := root
	for range maxDOMPrintDepth + 20 {
		child := &html.Node{Type: html.ElementNode, Data: "span"}
		cur.AppendChild(child)
		cur = child
	}
	var deepOut bytes.Buffer
	printNode(&deepOut, root, 0)
	if lines := strings.Count(deepOut.String(), "\n"); lines != maxDOMPrintDepth+1 {
		t.Fatalf("deep printNode emitted %d lines, want %d", lines, maxDOMPrintDepth+1)
	}
}
