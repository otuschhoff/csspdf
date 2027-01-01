package templating

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"math"
	"sync"

	limitmarker "github.com/otuschhoff/csspdf/internal/limit"
)

const (
	defaultExecBufferCap = 4096
	maxPooledBufferCap   = 2 * 1024 * 1024
)

//nolint:gochecknoglobals // concurrency-safe sync.Pool for template execution buffers
var execBufferPool = sync.Pool{
	New: func() any {
		return bytes.NewBuffer(make([]byte, 0, defaultExecBufferCap))
	},
}

func borrowExecBuffer() *bytes.Buffer {
	if buf, ok := execBufferPool.Get().(*bytes.Buffer); ok && buf != nil {
		buf.Reset()
		return buf
	}
	return bytes.NewBuffer(make([]byte, 0, defaultExecBufferCap))
}

func releaseExecBuffer(buf *bytes.Buffer) {
	if buf == nil || buf.Cap() > maxPooledBufferCap {
		return
	}
	buf.Reset()
	execBufferPool.Put(buf)
}

type PreparedTemplates struct {
	template   *template.Template
	directOnce func() (*template.Template, error)
}

// HasTemplate reports whether a named template is defined in the prepared set.
func (prepared *PreparedTemplates) HasTemplate(name string) bool {
	if prepared == nil || prepared.template == nil {
		return false
	}
	return prepared.template.Lookup(name) != nil
}

type ExecuteOptions struct {
	MaxOutputBytes int64
	StaticFuncs    bool
}

type OutputLimitError struct {
	Limit  int64
	Actual int64
}

func (e *OutputLimitError) Error() string {
	return fmt.Sprintf("template output exceeds byte limit %d", e.Limit)
}

func (e *OutputLimitError) Is(target error) bool {
	return target == limitmarker.ErrExceeded
}

func ExecuteNamedWithFuncs(templateSource, templateName string, data any, funcs template.FuncMap) (string, error) {
	return ExecuteNamedFromSourcesWithFuncs([]string{templateSource}, templateName, data, funcs)
}

func ExecuteNamedFromSourcesWithFuncs(templateSources []string, templateName string, data any, funcs template.FuncMap) (string, error) {
	return ExecuteNamedFromSourcesWithOptions(context.Background(), templateSources, templateName, data, funcs, ExecuteOptions{})
}

func ExecuteNamedFromSourcesWithOptions(ctx context.Context, templateSources []string, templateName string, data any, funcs template.FuncMap, options ExecuteOptions) (string, error) {
	prepared, err := PrepareTemplates(templateSources, funcs)
	if err != nil {
		return "", err
	}
	return prepared.Execute(ctx, templateName, data, funcs, options)
}

func PrepareTemplates(templateSources []string, funcs template.FuncMap) (*PreparedTemplates, error) {
	if len(templateSources) == 0 {
		return nil, errors.New("failed to parse template source: no template sources provided")
	}

	tmpl := template.New("doc").Option("missingkey=error")
	if len(funcs) > 0 {
		tmpl = tmpl.Funcs(funcs)
	}

	parsed := tmpl
	for idx, source := range templateSources {
		var err error
		parsed, err = parsed.Parse(source)
		if err != nil {
			if len(templateSources) == 1 {
				return nil, fmt.Errorf("failed to parse template source: %w", err)
			}
			return nil, fmt.Errorf("failed to parse template source[%d]: %w", idx, err)
		}
	}
	return &PreparedTemplates{
		template: parsed,
		directOnce: sync.OnceValues(func() (*template.Template, error) {
			return parsed.Clone()
		}),
	}, nil
}

func (prepared *PreparedTemplates) Execute(ctx context.Context, templateName string, data any, funcs template.FuncMap, options ExecuteOptions) (string, error) {
	if prepared == nil || prepared.template == nil {
		return "", errors.New("prepared template is nil")
	}
	target, err := prepared.executableTemplate(funcs, options.StaticFuncs)
	if err != nil {
		return "", err
	}

	buf := borrowExecBuffer()
	defer releaseExecBuffer(buf)
	writer := &executionWriter{ctx: ctx, buffer: buf, remaining: options.MaxOutputBytes, limit: options.MaxOutputBytes}
	if err := target.ExecuteTemplate(writer, templateName, data); err != nil {
		return "", fmt.Errorf("failed to execute %s template flow: %w", templateName, err)
	}

	return buf.String(), nil
}

func (prepared *PreparedTemplates) executableTemplate(funcs template.FuncMap, staticFuncs bool) (*template.Template, error) {
	if prepared.directOnce != nil && (len(funcs) == 0 || staticFuncs) {
		target, err := prepared.directOnce()
		if err != nil {
			return nil, fmt.Errorf("failed to clone direct template set: %w", err)
		}
		return target, nil
	}
	target, err := prepared.template.Clone()
	if err != nil {
		return nil, fmt.Errorf("failed to clone prepared template: %w", err)
	}
	if len(funcs) > 0 {
		target = target.Funcs(funcs)
	}
	return target, nil
}

type executionWriter struct {
	ctx       context.Context //nolint:containedctx // io.Writer interface cannot accept context.Context per Write call
	buffer    *bytes.Buffer
	remaining int64
	limit     int64
}

func (w *executionWriter) Write(data []byte) (int, error) {
	if w.ctx != nil {
		if err := w.ctx.Err(); err != nil {
			return 0, fmt.Errorf("write template output: %w", err)
		}
	}
	if w.limit > 0 && int64(len(data)) > w.remaining {
		writtenSoFar := w.limit - w.remaining
		chunk := int64(len(data))
		actual := int64(math.MaxInt64)
		if chunk <= math.MaxInt64-writtenSoFar {
			actual = writtenSoFar + chunk
		}
		return 0, &OutputLimitError{Limit: w.limit, Actual: actual}
	}
	written, err := w.buffer.Write(data)
	if w.limit > 0 {
		w.remaining -= int64(written)
	}
	if err != nil {
		return written, fmt.Errorf("buffer template output: %w", err)
	}
	return written, nil
}
