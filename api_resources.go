package csspdf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// ResourceResolver controls filesystem access for render resources.
type ResourceResolver interface {
	ReadFile(ctx context.Context, name string, maxBytes int64) ([]byte, error)
	ReadDir(ctx context.Context, name string) ([]fs.DirEntry, error)
}

// ConfinedFileResolver resolves only regular files beneath Root. os.Root keeps
// symlink resolution and filesystem operations inside the configured root.
type ConfinedFileResolver struct {
	Root string
}

// ReadFile reads a confined regular file beneath r.Root up to maxBytes.
func (r ConfinedFileResolver) ReadFile(ctx context.Context, name string, maxBytes int64) ([]byte, error) {
	if err := validateResourceName(name); err != nil {
		return nil, err
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("read confined resource %q: %w", name, err)
		}
	}
	root, err := os.OpenRoot(r.Root)
	if err != nil {
		return nil, fmt.Errorf("open confined resource root %q: %w", r.Root, err)
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open confined resource %q: %w", name, err)
	}
	defer file.Close()
	return readRegularFile(ctx, file, name, maxBytes)
}

// ReadDir lists directory entries beneath r.Root for a confined relative path.
func (r ConfinedFileResolver) ReadDir(ctx context.Context, name string) ([]fs.DirEntry, error) {
	if err := validateResourceName(name); err != nil {
		return nil, err
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("read confined resource directory %q: %w", name, err)
		}
	}
	root, err := os.OpenRoot(r.Root)
	if err != nil {
		return nil, fmt.Errorf("open confined resource root %q: %w", r.Root, err)
	}
	defer root.Close()
	dir, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open confined resource directory %q: %w", name, err)
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return nil, fmt.Errorf("read confined resource directory %q: %w", name, err)
	}
	return entries, nil
}

// TrustedFileResolver preserves unrestricted host-file access for trusted
// local authoring. It must not be used as a sandbox for tenant-controlled paths.
type TrustedFileResolver struct{}

// ReadFile reads a regular host file up to maxBytes.
func (TrustedFileResolver) ReadFile(ctx context.Context, name string, maxBytes int64) ([]byte, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("read resource %q: %w", name, err)
		}
	}
	//nolint:gosec // TrustedFileResolver intentionally opens caller-supplied host paths
	file, err := os.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open resource %q: %w", name, err)
	}
	defer file.Close()
	return readRegularFile(ctx, file, name, maxBytes)
}

// ReadDir lists entries in a host directory.
func (TrustedFileResolver) ReadDir(ctx context.Context, name string) ([]fs.DirEntry, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("read resource directory %q: %w", name, err)
		}
	}
	entries, err := os.ReadDir(name)
	if err != nil {
		return nil, fmt.Errorf("read resource directory %q: %w", name, err)
	}
	return entries, nil
}

func validateResourceName(name string) error {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed != name || strings.ContainsRune(name, '\x00') {
		return fmt.Errorf("resource path %q must be a local path beneath the configured root", name)
	}
	if filepath.IsAbs(trimmed) || strings.HasPrefix(trimmed, "\\") || strings.HasPrefix(trimmed, "/") {
		return fmt.Errorf("resource path %q must be a local path beneath the configured root", name)
	}
	if len(trimmed) >= 2 && trimmed[1] == ':' {
		return fmt.Errorf("resource path %q must be a local path beneath the configured root", name)
	}
	if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "\\\\") {
		return fmt.Errorf("resource path %q must be a local path beneath the configured root", name)
	}
	if !filepath.IsLocal(trimmed) {
		return fmt.Errorf("resource path %q must be a local path beneath the configured root", name)
	}
	return nil
}

func readRegularFile(ctx context.Context, file *os.File, name string, maxBytes int64) ([]byte, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("read resource %q: %w", name, err)
		}
	}
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("inspect resource %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("resource %q is not a regular file", name)
	}
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, &LimitError{Resource: name, Limit: maxBytes, Actual: info.Size()}
	}
	reader := io.Reader(file)
	if maxBytes > 0 && maxBytes < math.MaxInt64 {
		reader = io.LimitReader(file, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read resource %q: %w", name, err)
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("read resource %q: %w", name, err)
		}
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, &LimitError{Resource: name, Limit: maxBytes, Actual: int64(len(data))}
	}
	return data, nil
}

// LimitError reports a configured resource budget violation.
type LimitError struct {
	Resource string
	Limit    int64
	Actual   int64
}

func (e *LimitError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("resource %q exceeds byte limit %d", e.Resource, e.Limit)
}

// Is reports whether target matches ErrLimitExceeded or another LimitError.
func (e *LimitError) Is(target error) bool {
	if e == nil {
		return false
	}
	if target == ErrLimitExceeded {
		return true
	}
	var other *LimitError
	return errors.As(target, &other)
}
