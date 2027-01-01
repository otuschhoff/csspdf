package csspdf

import (
	"context"
	"fmt"
	"io"
	"math"
)

type budgetWriter struct {
	writer    io.Writer
	remaining int64
	limit     int64
	stage     string
	ctx       context.Context //nolint:containedctx // io.Writer interface cannot accept context.Context per Write call
}

func (w *budgetWriter) Write(data []byte) (int, error) {
	if w.ctx != nil {
		if err := w.ctx.Err(); err != nil {
			return 0, fmt.Errorf("write %s: %w", w.stage, err)
		}
	}
	if int64(len(data)) > w.remaining {
		writtenSoFar := w.limit - w.remaining
		actual := int64(math.MaxInt64)
		if int64(len(data)) <= math.MaxInt64-writtenSoFar {
			actual = writtenSoFar + int64(len(data))
		}
		return 0, &BudgetError{Stage: w.stage, Limit: w.limit, Actual: actual}
	}
	written, err := w.writer.Write(data)
	w.remaining -= int64(written)
	if err != nil {
		return written, fmt.Errorf("write %s: %w", w.stage, err)
	}
	if w.ctx != nil {
		if ctxErr := w.ctx.Err(); ctxErr != nil {
			return written, fmt.Errorf("write %s: %w", w.stage, ctxErr)
		}
	}
	return written, nil
}
