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

func TestCompiledAssetsConcurrentStressWithSVGCacheLocalesAndCancellation(t *testing.T) {
	t.Parallel()

	cssText := `
@page {
  size: A4;
  margin: 40pt;
  @top-right { content: "Page " counter(page) "/" counter(pages); font-size: 8pt; }
  @bottom-left { content: element(shared-footer); }
}
footer.shared { position: running(shared-footer); width: 240pt; height: 18pt; font-size: 7.5pt; }
.p2 { break-before: page; }
`
	htmlText := `{{define "doc"}}
<footer class="shared"><div>Shared Footer</div></footer>
<h1>Doc {{.Source.ID}}</h1>
<svg width="24pt" height="24pt" viewBox="0 0 24 24"><rect x="2" y="2" width="20" height="20" fill="#0f766e"/></svg>
<div class="p2">Second page for {{.Source.ID}} ({{.locale}})</div>
{{end}}`

	compiled, err := CompileAssets(RenderInput{
		Assets: Assets{
			HTML: htmlText,
			CSS:  cssText,
			Flow: Flow{
				MainFlow: []Section{{
					Template:    "doc",
					Transformer: "generic",
					Payload:     PayloadConfig{IncludeSource: true, LocalePath: "locale"},
				}},
			},
		},
		FuncMapFactoryEx: DefaultTemplateFuncMapWithContext,
	})
	if err != nil {
		t.Fatalf("CompileAssets failed: %v", err)
	}
	if compiled == nil {
		t.Fatal("CompileAssets returned nil without error")
	}

	const workers = 12
	locales := []string{"en", "de"}
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if id%4 == 0 {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				if _, cErr := compiled.RenderToBytesContext(ctx, map[string]any{"ID": id, "locale": locales[id%len(locales)]}); !errors.Is(cErr, context.Canceled) {
					errs <- fmt.Errorf("worker %d expected context.Canceled, got %w", id, cErr)
				}
				return
			}
			out, rErr := compiled.RenderToBytesContext(context.Background(), map[string]any{
				"ID":     id,
				"locale": locales[id%len(locales)],
			})
			if rErr != nil {
				errs <- fmt.Errorf("worker %d render failed: %w", id, rErr)
				return
			}
			if !bytes.HasPrefix(out, []byte("%PDF-")) {
				errs <- fmt.Errorf("worker %d produced invalid PDF output", id)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for workerErr := range errs {
		t.Fatal(workerErr)
	}

	if got := compiled.svgDocCache.Len(); got != 1 {
		t.Fatalf("expected shared SVGDocCache to hold 1 cached SVG AST across %d workers, got %d", workers, got)
	}
}

func TestCompiledAssetsConcurrentSharedWarningWriterIsRaceFree(t *testing.T) {
	t.Parallel()

	var sharedWarnBuf bytes.Buffer
	compiled, err := CompileAssets(RenderInput{
		Assets: Assets{
			HTML: `{{define "doc"}}<div>Hi {{.Source.ID}}</div><svg viewBox="0 0 10 10"><unknown-tag/></svg>{{end}}`,
			CSS:  `@page { size: A4; margin: 20pt; }`,
			Flow: Flow{MainFlow: []Section{{
				Template:    "doc",
				Transformer: "generic",
				Payload:     PayloadConfig{IncludeSource: true},
			}}},
		},
		WarningWriter: &sharedWarnBuf,
	})
	if err != nil {
		t.Fatalf("CompileAssets failed: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if _, rErr := compiled.RenderToBytesContext(context.Background(), map[string]any{"ID": id}); rErr != nil {
				errs <- rErr
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for rErr := range errs {
		t.Fatalf("concurrent render with shared WarningWriter failed: %v", rErr)
	}
	if sharedWarnBuf.Len() == 0 {
		t.Fatal("expected SVG warnings in shared WarningWriter")
	}
}
