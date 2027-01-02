package csspdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/image/font/gofont/goregular"

	"github.com/otuschhoff/csspdf/internal/pdfrender"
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
			HTML: `{{define "doc"}}<div>Hi {{.Source.ID}} <span border-width="-1">bad</span></div><svg viewBox="0 0 10 10"><unknown-tag/></svg><div style="break-before: page">P2</div>{{end}}{{define "page-number"}}<div><span border-width="-2">{{.page.pageNumber}}</span></div>{{end}}`,
			CSS:  `@page { size: A4; margin: 20pt; }`,
			Flow: Flow{MainFlow: []Section{{
				Template:    "doc",
				Transformer: "generic",
				Payload:     PayloadConfig{IncludeSource: true},
			}}},
		},
		AllowPartialRender: true,
		WarningWriter:      &sharedWarnBuf,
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
	if !strings.Contains(sharedWarnBuf.String(), "border-width") {
		t.Fatalf("expected span border-width warning in shared WarningWriter, got %q", sharedWarnBuf.String())
	}
}

func TestCompileAssetsTemplateValidationAndBudgetActualBytes(t *testing.T) {
	t.Parallel()

	// 1. CompileAssets rejects undefined template functions up-front in strict mode,
	// while AllowPartialRender defers recoverable template issues to render time.
	unknownFuncInput := RenderInput{
		Assets: Assets{
			HTML: `{{define "doc"}}<div>{{nonexistentHelper}}</div>{{end}}`,
			CSS:  `@page { size: A4; margin: 20pt; }`,
			Flow: Flow{MainFlow: []Section{{Template: "doc", Transformer: "generic"}}},
		},
	}
	_, err := CompileAssets(unknownFuncInput)
	var diagErr *DiagnosticError
	if !errors.As(err, &diagErr) || diagErr.Code != DiagnosticTemplate || diagErr.Stage != "flow-preparation" {
		t.Fatalf("expected CompileAssets strict DiagnosticTemplate/flow-preparation error, got %T: %v", err, err)
	}
	unknownFuncInput.AllowPartialRender = true
	if _, pErr := CompileAssets(unknownFuncInput); pErr != nil {
		t.Fatalf("expected AllowPartialRender CompileAssets to tolerate unknown template func, got %v", pErr)
	}

	// 2. BudgetError reports exact Actual bytes for template output and combined HTML/CSS sources.
	htmlDoc := `{{define "doc"}}<div>0123456789ABCDEF</div>{{end}}`
	_, err = RenderToBytes(RenderInput{
		Assets: Assets{
			HTML: htmlDoc,
			CSS:  `@page { size: A4; margin: 20pt; }`,
			Flow: Flow{MainFlow: []Section{{Template: "doc", Transformer: "generic"}}},
		},
		SourceData: map[string]any{},
		Limits:     RenderLimits{TemplateOutputBytes: 8},
	})
	var budgetErr *BudgetError
	if !errors.As(err, &budgetErr) || budgetErr.Stage != "template output bytes" || budgetErr.Limit != 8 || budgetErr.Actual <= 8 {
		t.Fatalf("unexpected template output BudgetError: %+v (err=%v)", budgetErr, err)
	}

	_, err = RenderToBytes(RenderInput{
		Assets: Assets{
			HTMLLayers: []HTMLLayer{{Name: "a", HTML: strings.Repeat(" ", 30)}},
			HTML:       htmlDoc,
			CSS:        `@page { size: A4; }`,
			Flow:       Flow{MainFlow: []Section{{Template: "doc", Transformer: "generic"}}},
		},
		SourceData: map[string]any{},
		Limits:     RenderLimits{SourceBytes: 10},
	})
	if !errors.As(err, &budgetErr) || budgetErr.Stage != "template HTML source bytes" || budgetErr.Actual != int64(30+len(htmlDoc)) {
		t.Fatalf("unexpected HTML source BudgetError: %+v (err=%v)", budgetErr, err)
	}

	// 3. emitArtifactContext nil/canceled/unlimited guards.
	var out bytes.Buffer
	if eErr := emitArtifactContext(context.Background(), nil, &out, 1024); eErr == nil {
		t.Fatal("expected error for nil artifact")
	}
	if eErr := emitArtifactContext(context.Background(), &renderArtifact{}, &out, 1024); eErr == nil {
		t.Fatal("expected error for nil layout")
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if eErr := emitArtifactContext(canceledCtx, &renderArtifact{}, &out, 1024); !errors.Is(eErr, context.Canceled) {
		t.Fatalf("expected context.Canceled from emitArtifactContext, got %v", eErr)
	}
}

func TestCompiledAssetsImageCacheCoalescingEvictionAndFontPreload(t *testing.T) {
	t.Parallel()

	// 1. Unit-verify imageResourceCache concurrent single-flight coalescing,
	// context.WithoutCancel waiter isolation, and FIFO entry/byte eviction.
	cache := newImageResourceCache(2, 100)
	var fetches atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})

	cancelWaiterCtx, cancelWaiter := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	errs := make([]error, 3)

	logoKey := imageCacheKey{name: "logo.png", maxBytes: 1024, maxPixels: 1024}
	// Worker 0 starts slow fetch.
	wg.Go(func() {
		_, errs[0] = cache.loadOrFetch(t.Context(), logoKey, func() (pdfrender.ImageResource, error) {
			fetches.Add(1)
			close(started)
			<-release
			return pdfrender.ImageResource{Name: "confined:logo.png", Type: "PNG", Data: make([]byte, 40)}, nil
		})
	})

	<-started
	// Worker 1 cancels its own context while waiting; Worker 2 stays active.
	w1Done := make(chan struct{})
	wg.Go(func() {
		defer close(w1Done)
		_, errs[1] = cache.loadOrFetch(cancelWaiterCtx, logoKey, func() (pdfrender.ImageResource, error) {
			fetches.Add(1)
			return pdfrender.ImageResource{}, nil
		})
	})
	wg.Go(func() {
		_, errs[2] = cache.loadOrFetch(t.Context(), logoKey, func() (pdfrender.ImageResource, error) {
			fetches.Add(1)
			return pdfrender.ImageResource{}, nil
		})
	})

	cancelWaiter()
	<-w1Done
	close(release)
	wg.Wait()

	if fetches.Load() != 1 {
		t.Fatalf("expected single coalesced fetch, got %d", fetches.Load())
	}
	if errs[0] != nil || errs[2] != nil {
		t.Fatalf("expected uncanceled workers to succeed, got err0=%v err2=%v", errs[0], errs[2])
	}
	if !errors.Is(errs[1], context.Canceled) {
		t.Fatalf("expected canceled waiter to get context.Canceled, got %v", errs[1])
	}

	// Verify circular ring FIFO eviction under byte/entry cap.
	cache.put(imageCacheKey{name: "b.png"}, pdfrender.ImageResource{Name: "b", Type: "PNG", Data: make([]byte, 40)})
	cache.put(imageCacheKey{name: "c.png"}, pdfrender.ImageResource{Name: "c", Type: "PNG", Data: make([]byte, 40)})
	if cache.len() != 2 {
		t.Fatalf("expected cache len 2 after FIFO eviction, got %d", cache.len())
	}
	if _, ok := cache.get(logoKey); ok {
		t.Fatal("expected oldest FIFO entry 'logo.png' to be evicted")
	}

	// 2. Trusted-mode font validation rejects fake/oversized fonts AND CompileAssets
	// preloads valid font bytes into memory so renders succeed even after deleting the file on disk.
	dir := t.TempDir()
	fakeFont := filepath.Join(dir, "Fake.ttf")
	if err := os.WriteFile(fakeFont, []byte("not-a-valid-sfnt"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, fakeErr := CompileAssets(RenderInput{
		Assets:            minimalAssets(),
		FontRegistrations: []FontRegistration{{Family: "Fake", Sources: []string{fakeFont}}},
	})
	if fakeErr == nil || !strings.Contains(fakeErr.Error(), "not a supported TTF, OTF, or TTC") {
		t.Fatalf("expected trusted-mode fake font rejection, got %v", fakeErr)
	}

	realFont := filepath.Join(dir, "GoSans.ttf")
	if err := os.WriteFile(realFont, goregular.TTF, 0o600); err != nil {
		t.Fatal(err)
	}
	_, limitFontErr := CompileAssets(RenderInput{
		Assets:            minimalAssets(),
		FontRegistrations: []FontRegistration{{Family: "GoSans", Sources: []string{realFont}}},
		Limits:            RenderLimits{SourceBytes: 128},
	})
	if !errors.Is(limitFontErr, ErrLimitExceeded) {
		t.Fatalf("expected ErrLimitExceeded for oversized trusted-mode font, got %v", limitFontErr)
	}

	imgDir := filepath.Join(dir, "images")
	if err := os.MkdirAll(imgDir, 0o750); err != nil {
		t.Fatal(err)
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	logoPath := filepath.Join(imgDir, "logo.png")
	if err := os.WriteFile(logoPath, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	compiled, err := CompileAssets(RenderInput{
		Assets: Assets{
			HTML: fmt.Sprintf(`{{define "doc"}}<div style="font-family: GoSans">ÄÖÜ {{.Source.N}}</div><img src=%q width="12" height="12">{{end}}`, logoPath),
			CSS:  `@page { size: 200pt; margin: 20pt; }`,
			Flow: Flow{MainFlow: []Section{{Template: "doc", Transformer: "generic", Payload: PayloadConfig{IncludeSource: true}}}},
		},
		FontRegistrations: []FontRegistration{{Family: "GoSans", Sources: []string{realFont}}},
	})
	if err != nil {
		t.Fatalf("CompileAssets(GoSans + logo) failed: %v", err)
	}
	if compiled == nil {
		t.Fatal("CompileAssets returned nil without error")
	}
	// Remove font from disk: CompiledAssets must render from preloaded FontRegistration.Data.
	if rmErr := os.Remove(realFont); rmErr != nil {
		t.Fatal(rmErr)
	}
	pdfBytes, err := compiled.RenderToBytesContext(t.Context(), map[string]any{"N": 1})
	if err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("RenderToBytesContext after font removal failed: err=%v len=%d", err, len(pdfBytes))
	}
	if compiled.imageCache.len() != 1 {
		t.Fatalf("expected CompiledAssets shared imageCache to hold 1 entry, got %d", compiled.imageCache.len())
	}
}

func TestImageResourceCachePanicSafetyCircularRingAndTrimmedConfinedPath(t *testing.T) {
	t.Parallel()

	// 1. Panic inside fetchFn must wake concurrent waiters without deadlocking
	// and clear the inflight map so a subsequent retry succeeds.
	cache := newImageResourceCache(3, 100)
	key := imageCacheKey{name: "panic.png", maxBytes: 512, maxPixels: 512}
	panicStarted := make(chan struct{})
	triggerPanic := make(chan struct{})
	var wg sync.WaitGroup
	var errLeader, errWaiter error

	wg.Go(func() {
		_, errLeader = cache.loadOrFetch(t.Context(), key, func() (pdfrender.ImageResource, error) {
			close(panicStarted)
			<-triggerPanic
			panic("simulated decoder crash")
		})
	})
	<-panicStarted
	wg.Go(func() {
		_, errWaiter = cache.loadOrFetch(t.Context(), key, func() (pdfrender.ImageResource, error) {
			return pdfrender.ImageResource{}, nil
		})
	})
	time.Sleep(10 * time.Millisecond)
	close(triggerPanic)
	wg.Wait()

	if errLeader == nil || !strings.Contains(errLeader.Error(), "panic loading image resource") {
		t.Fatalf("expected recovered panic error on leader, got %v", errLeader)
	}
	if errWaiter == nil || !strings.Contains(errWaiter.Error(), "panic loading image resource") {
		t.Fatalf("expected recovered panic error on waiter, got %v", errWaiter)
	}
	// Verify error-typed panic also wraps via %w and inflight entry is cleared for retries.
	sentinel := errors.New("boom-err")
	if _, err := cache.loadOrFetch(t.Context(), key, func() (pdfrender.ImageResource, error) {
		panic(sentinel)
	}); !errors.Is(err, sentinel) {
		t.Fatalf("expected wrapped panic error %v, got %v", sentinel, err)
	}
	goodRes, retryErr := cache.loadOrFetch(t.Context(), key, func() (pdfrender.ImageResource, error) {
		return pdfrender.ImageResource{Name: "confined:panic.png", Type: "PNG", Data: make([]byte, 20)}, nil
	})
	if retryErr != nil || goodRes.Name != "confined:panic.png" {
		t.Fatalf("retry after panic failed: res=%+v err=%v", goodRes, retryErr)
	}

	// 2. Circular ring wraparound zeroes evicted slots and enforces maxBytes on key updates.
	for i := range 6 {
		k := imageCacheKey{name: fmt.Sprintf("img-%d.png", i)}
		cache.put(k, pdfrender.ImageResource{Name: k.name, Type: "PNG", Data: make([]byte, 30)})
	}
	if cache.len() != 3 || cache.usedBytes != 90 {
		t.Fatalf("unexpected ring state after wraparound: len=%d usedBytes=%d", cache.len(), cache.usedBytes)
	}
	// Update img-5.png from 30 -> 60 bytes (total would be 120 > maxBytes=100, must evict oldest).
	cache.put(imageCacheKey{name: "img-5.png"}, pdfrender.ImageResource{Name: "img-5.png", Type: "PNG", Data: make([]byte, 60)})
	if cache.usedBytes > cache.maxBytes {
		t.Fatalf("update exceeded maxBytes: used=%d max=%d", cache.usedBytes, cache.maxBytes)
	}
	for idx, slot := range cache.ring {
		inRange := false
		for step := range cache.count {
			if idx == (cache.head+step)%cache.maxEntries {
				inRange = true
				break
			}
		}
		if !inRange && slot != (imageCacheKey{}) {
			t.Fatalf("evicted ring slot %d retained key %+v", idx, slot)
		}
	}

	// 3. Whitespace-padded <img src=" logo.png "> resolves cleanly under ConfinedFileResolver.
	root := t.TempDir()
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "logo.png"), pngBytes.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	loader := boundedImageLoaderWithCache(t.Context(), &RenderInput{
		ResourceResolver: ConfinedFileResolver{Root: root},
	}, DefaultRenderLimits(), newImageResourceCache(4, 1<<20))
	if _, err := loader("  logo.png  "); err != nil {
		t.Fatalf("expected trimmed confined image lookup to succeed, got %v", err)
	}
}
