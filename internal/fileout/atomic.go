// Package fileout writes output files atomically while preserving existing
// destination permissions.
package fileout

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

type outputFile interface {
	io.Writer
	Chmod(os.FileMode) error
	Close() error
	Name() string
}

type operations struct {
	createTemp func(string, string) (outputFile, error)
	stat       func(string) (os.FileInfo, error)
	rename     func(string, string) error
	remove     func(string) error
}

// WriteAtomically writes data to a temporary file and replaces outputPath only
// after the write and close operations succeed.
func WriteAtomically(outputPath string, data []byte) error {
	return writeAtomically(outputPath, data, operations{
		createTemp: func(dir, pattern string) (outputFile, error) {
			return os.CreateTemp(dir, pattern)
		},
		stat:   os.Stat,
		rename: os.Rename,
		remove: os.Remove,
	})
}

func writeAtomically(outputPath string, data []byte, ops operations) error {
	dir := filepath.Dir(outputPath)
	temp, err := ops.createTemp(dir, "."+filepath.Base(outputPath)+".tmp-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary output for %q: %w", outputPath, err)
	}
	tempPath := temp.Name()
	closed := false
	renamed := false
	defer func() {
		if !closed {
			_ = temp.Close()
		}
		if !renamed {
			_ = ops.remove(tempPath)
		}
	}()

	if info, statErr := ops.stat(outputPath); statErr == nil {
		if err := temp.Chmod(info.Mode().Perm()); err != nil {
			return fmt.Errorf("failed to preserve output permissions for %q: %w", outputPath, err)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("failed to inspect output file %q: %w", outputPath, statErr)
	}

	if written, err := temp.Write(data); err != nil {
		return fmt.Errorf("failed to write temporary PDF for %q: %w", outputPath, err)
	} else if written != len(data) {
		return fmt.Errorf("failed to write temporary PDF for %q: %w", outputPath, io.ErrShortWrite)
	}
	if err := temp.Close(); err != nil {
		closed = true
		return fmt.Errorf("failed to close temporary PDF for %q: %w", outputPath, err)
	}
	closed = true
	if err := ops.rename(tempPath, outputPath); err != nil {
		return fmt.Errorf("failed to replace output file %q: %w", outputPath, err)
	}
	renamed = true
	return nil
}
