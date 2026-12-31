package templating

import (
	"context"
	"errors"
	"html/template"
	"strings"
	"testing"

	limitmarker "github.com/otuschhoff/csspdf/internal/limit"
)

func TestExecuteNamedWithFuncs_ParseErrorReturnsError(t *testing.T) {
	_, err := ExecuteNamedWithFuncs("{{define \"doc\"}}", "doc", nil, nil)
	if err == nil {
		t.Fatalf("expected parse error")
	}
	if !strings.Contains(err.Error(), "failed to parse template source") {
		t.Fatalf("expected parse error wrapper, got %v", err)
	}
}

func TestPreparedTemplatesBindCurrentFunctions(t *testing.T) {
	prepared, err := PrepareTemplates([]string{`{{define "doc"}}{{value}}{{end}}`}, template.FuncMap{"value": func() string { return "initial" }})
	if err != nil {
		t.Fatal(err)
	}
	if !prepared.HasTemplate("doc") || prepared.HasTemplate("missing") {
		t.Fatalf("unexpected HasTemplate results")
	}
	var nilPrepared *PreparedTemplates
	if nilPrepared.HasTemplate("doc") {
		t.Fatalf("nil PreparedTemplates should report false for HasTemplate")
	}
	result, err := prepared.Execute(context.Background(), "doc", nil, template.FuncMap{"value": func() string { return "current" }}, ExecuteOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if result != "current" {
		t.Fatalf("expected current function implementation, got %q", result)
	}
}

func TestPreparedTemplatesContextAndOutputLimit(t *testing.T) {
	prepared, err := PrepareTemplates([]string{`{{define "doc"}}hello world{{end}}`}, nil)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, cancelErr := prepared.Execute(ctx, "doc", nil, nil, ExecuteOptions{}); !errors.Is(cancelErr, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", cancelErr)
	}

	_, err = prepared.Execute(context.Background(), "doc", nil, nil, ExecuteOptions{MaxOutputBytes: 4})
	if !errors.Is(err, limitmarker.ErrExceeded) {
		t.Fatalf("expected limit exceeded error, got %v", err)
	}
}
