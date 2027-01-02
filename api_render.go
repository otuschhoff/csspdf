package csspdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/otuschhoff/csspdf/internal/fileout"
)

const (
	defaultPDFOutputBufferCap   = 8192
	maxPooledPDFOutputBufferCap = 4 * 1024 * 1024
)

//nolint:gochecknoglobals // concurrency-safe sync.Pool for transient file-output PDF byte buffers
var pdfOutputBufferPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, defaultPDFOutputBufferCap))
	},
}

func borrowPDFOutputBuffer() *bytes.Buffer {
	if buf, ok := pdfOutputBufferPool.Get().(*bytes.Buffer); ok && buf != nil {
		buf.Reset()
		return buf
	}
	return bytes.NewBuffer(make([]byte, 0, defaultPDFOutputBufferCap))
}

func releasePDFOutputBuffer(buf *bytes.Buffer) {
	if buf == nil || buf.Cap() > maxPooledPDFOutputBufferCap {
		return
	}
	buf.Reset()
	pdfOutputBufferPool.Put(buf)
}

// Default render locale, currency, page format, and orientation values.
const (
	DefaultLocale       = "en"
	DefaultCurrencyCode = "EUR"
	DefaultPageFormat   = "A4"

	PageOrientationPortrait  = "portrait"
	PageOrientationLandscape = "landscape"
)

// RenderWithInput renders using a fully specified RenderInput.
func RenderWithInput(input RenderInput) error { //nolint:gocritic // public API value parameter preserved for compatibility
	return RenderWithInputContext(context.Background(), input)
}

// RenderWithInputContext renders using a fully specified input and context.
func RenderWithInputContext(ctx context.Context, input RenderInput) error { //nolint:gocritic // public API value parameter preserved for compatibility
	if strings.TrimSpace(input.OutputPath) == "" {
		return errors.New("output path is required")
	}
	return RenderToFileContext(ctx, input, input.OutputPath)
}

// RenderToWriter renders and writes a PDF to an io.Writer.
func RenderToWriter(input RenderInput, out io.Writer) error { //nolint:gocritic // public API value parameter preserved for compatibility
	return RenderToWriterContext(context.Background(), input, out)
}

// RenderToWriterContext renders a PDF to out with cancellation and budgets.
func RenderToWriterContext(ctx context.Context, input RenderInput, out io.Writer) error { //nolint:gocritic // public API value parameter preserved for compatibility
	if out == nil {
		return errors.New("output writer is required")
	}
	if ctx == nil {
		return errors.New("render context is required")
	}
	limits, err := normalizeRenderLimits(input.Limits)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return fmt.Errorf("render canceled before preparation: %w", err)
	}
	return runWithPanicRecovery(func() error {
		artifact, buildErr := buildArtifactContext(ctx, &input, limits)
		if buildErr != nil {
			return diagnostic(diagnosticCode(buildErr, DiagnosticInvalidInput), "preparation", buildErr)
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("render canceled before emission: %w", ctxErr)
		}
		if emitErr := emitArtifactContext(ctx, artifact, out, limits.OutputBytes); emitErr != nil {
			return diagnostic(diagnosticCode(emitErr, DiagnosticOutput), "emission", emitErr)
		}
		return nil
	})
}

func runWithPanicRecovery(fn func() error) error {
	var panicVal any
	var fnErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicVal = r
			}
		}()
		fnErr = fn()
	}()
	if panicVal != nil {
		cause := fmt.Errorf("unexpected panic during render: %v", panicVal)
		if panicErr, ok := panicVal.(error); ok {
			cause = fmt.Errorf("unexpected panic during render: %w", panicErr)
		}
		return &DiagnosticError{
			Code:  DiagnosticLayout,
			Stage: "panic",
			Err:   cause,
		}
	}
	return fnErr
}

// RenderToBytes renders and returns a complete PDF byte slice.
func RenderToBytes(input RenderInput) ([]byte, error) { //nolint:gocritic // public API value parameter preserved for compatibility
	return RenderToBytesContext(context.Background(), input)
}

// RenderToBytesContext renders and returns a complete bounded PDF byte slice.
func RenderToBytesContext(ctx context.Context, input RenderInput) ([]byte, error) { //nolint:gocritic // public API value parameter preserved for compatibility
	var buf bytes.Buffer
	if err := RenderToWriterContext(ctx, input, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderToFile renders and atomically writes a PDF to the given file path.
func RenderToFile(input RenderInput, outputPath string) error { //nolint:gocritic // public API value parameter preserved for compatibility
	return RenderToFileContext(context.Background(), input, outputPath)
}

// RenderToFileContext renders and atomically writes a PDF with cancellation.
func RenderToFileContext(ctx context.Context, input RenderInput, outputPath string) error { //nolint:gocritic // public API value parameter preserved for compatibility
	if strings.TrimSpace(outputPath) == "" {
		return errors.New("output path is required")
	}
	buf := borrowPDFOutputBuffer()
	defer releasePDFOutputBuffer(buf)
	if err := RenderToWriterContext(ctx, input, buf); err != nil {
		return fmt.Errorf("failed to render PDF for %s: %w", outputPath, err)
	}
	if err := fileout.WriteAtomically(outputPath, buf.Bytes()); err != nil {
		return fmt.Errorf("write PDF %q atomically: %w", outputPath, err)
	}
	return nil
}
