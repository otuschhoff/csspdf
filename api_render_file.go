package csspdf

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/otuschhoff/csspdf/internal/fileout"
)

// RenderToFile renders and atomically writes a PDF to the given file path.
func RenderToFile(input RenderInput, outputPath string) error { //nolint:gocritic // public API value parameter preserved for compatibility
	return RenderToFileContext(context.Background(), input, outputPath)
}

// RenderToFileContext renders and atomically writes a PDF with cancellation.
func RenderToFileContext(ctx context.Context, input RenderInput, outputPath string) error { //nolint:gocritic // public API value parameter preserved for compatibility
	if strings.TrimSpace(outputPath) == "" {
		return errors.New("output path is required")
	}
	pdf, err := RenderToBytesContext(ctx, input)
	if err != nil {
		return fmt.Errorf("failed to render PDF for %s: %w", outputPath, err)
	}
	if err := fileout.WriteAtomically(outputPath, pdf); err != nil {
		return fmt.Errorf("write PDF %q atomically: %w", outputPath, err)
	}
	return nil
}
