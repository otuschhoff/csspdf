package templating

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"math"
	"strings"
	"sync"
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

func TestPreparedTemplatesConcurrentDirectAndDynamicExecution(t *testing.T) {
	t.Parallel()

	staticFuncs := template.FuncMap{
		"upper": strings.ToUpper,
	}
	prepared, err := PrepareTemplates([]string{`{{define "doc"}}<span>{{upper .Name}}</span>{{end}}`}, staticFuncs)
	if err != nil {
		t.Fatalf("PrepareTemplates failed: %v", err)
	}

	// Concurrent direct execution (StaticFuncs: true) and dynamic closure override
	// (StaticFuncs: false) on the same PreparedTemplates must be race-free and isolated.
	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if id%2 == 0 {
				got, execErr := prepared.Execute(
					context.Background(),
					"doc",
					map[string]any{"Name": fmt.Sprintf("item-%d", id)},
					staticFuncs,
					ExecuteOptions{StaticFuncs: true},
				)
				if execErr != nil {
					errs <- execErr
					return
				}
				want := fmt.Sprintf("<span>ITEM-%d</span>", id)
				if got != want {
					errs <- fmt.Errorf("direct static exec got %q, want %q", got, want)
				}
				return
			}
			override := template.FuncMap{
				"upper": func(s string) string { return "dyn-" + s },
			}
			got, execErr := prepared.Execute(
				context.Background(),
				"doc",
				map[string]any{"Name": fmt.Sprintf("item-%d", id)},
				override,
				ExecuteOptions{StaticFuncs: false},
			)
			if execErr != nil {
				errs <- execErr
				return
			}
			want := fmt.Sprintf("<span>dyn-item-%d</span>", id)
			if got != want {
				errs <- fmt.Errorf("dynamic closure exec got %q, want %q", got, want)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for wErr := range errs {
		t.Fatal(wErr)
	}
}

func TestOutputLimitErrorReportsActualBytesWithoutOverflow(t *testing.T) {
	t.Parallel()

	prepared, err := PrepareTemplates([]string{`{{define "doc"}}0123456789ABCDEF{{end}}`}, nil)
	if err != nil {
		t.Fatalf("PrepareTemplates failed: %v", err)
	}
	_, err = prepared.Execute(context.Background(), "doc", nil, nil, ExecuteOptions{MaxOutputBytes: 5, StaticFuncs: true})
	var limitErr *OutputLimitError
	if !errors.As(err, &limitErr) || limitErr.Limit != 5 || limitErr.Actual != 16 {
		t.Fatalf("OutputLimitError = %+v (err=%v), want Limit=5 Actual=16", limitErr, err)
	}

	// Overflow guard when writtenSoFar + chunk > math.MaxInt64.
	w := &executionWriter{limit: math.MaxInt64, remaining: 2}
	_, wErr := w.Write([]byte("12345"))
	if !errors.As(wErr, &limitErr) || limitErr.Actual != math.MaxInt64 {
		t.Fatalf("overflow OutputLimitError = %+v (err=%v), want Actual=MaxInt64", limitErr, wErr)
	}
}
