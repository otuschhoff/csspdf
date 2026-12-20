package csspdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestCompiledAssetsConcurrentRender(t *testing.T) {
	t.Parallel()

	compiled, err := CompileAssets(RenderInput{
		Assets: Assets{
			HTML: `{{define "doc"}}<h1>Report {{.Source.ID}}</h1><svg width="24pt" height="24pt" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="#2563eb"/></svg>{{end}}`,
			CSS:  `@page { size: A4; margin: 36pt; }`,
			Flow: Flow{
				MainFlow: []Section{{
					Template:    "doc",
					Transformer: "generic",
					Payload:     PayloadConfig{IncludeSource: true},
				}},
			},
		},
	})
	if err != nil {
		t.Fatalf("CompileAssets failed: %v", err)
	}

	const workers = 8
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			pdfBytes, renderErr := compiled.RenderToBytesContext(context.Background(), map[string]any{"ID": id})
			if renderErr != nil {
				errs <- fmt.Errorf("worker %d render failed: %w", id, renderErr)
				return
			}
			if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
				errs <- fmt.Errorf("worker %d produced non-PDF output", id)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for workerErr := range errs {
		t.Fatal(workerErr)
	}
}

func TestRunWithPanicRecovery(t *testing.T) {
	t.Parallel()

	err := runWithPanicRecovery(func() error {
		panic("boom")
	})
	if err == nil {
		t.Fatal("expected error from recovered panic")
	}
	diag, ok := errors.AsType[*DiagnosticError](err)
	if !ok {
		t.Fatalf("expected *DiagnosticError, got %T: %v", err, err)
	}
	if diag.Stage != "panic" || !strings.Contains(diag.Error(), "boom") {
		t.Fatalf("unexpected panic DiagnosticError: %+v", diag)
	}
}
