package csspdf

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfinedFileResolverEnforcesRootAndRegularFiles(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(filepath.Join(root, "inside.txt"), []byte("inside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	resolver := ConfinedFileResolver{Root: root}
	data, err := resolver.ReadFile(context.Background(), "inside.txt", 16)
	if err != nil || string(data) != "inside" {
		t.Fatalf("read in-root file = %q, %v", data, err)
	}

	for _, name := range []string{outside, "../outside.txt", "escape.txt", "."} {
		if _, err := resolver.ReadFile(context.Background(), name, 16); err == nil {
			t.Fatalf("ReadFile(%q) unexpectedly succeeded", name)
		}
	}
}

func TestConfinedFileResolverEnforcesByteLimitAndCancellation(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "large.txt"), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	resolver := ConfinedFileResolver{Root: root}
	_, err := resolver.ReadFile(context.Background(), "large.txt", 4)
	var limitErr *LimitError
	if !errors.As(err, &limitErr) || limitErr.Limit != 4 {
		t.Fatalf("expected limit error, got %v", err)
	}
	if !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("expected ErrLimitExceeded, got %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = resolver.ReadFile(ctx, "large.txt", 16)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if strings.Contains(err.Error(), root) {
		t.Fatalf("cancellation error leaked root: %v", err)
	}
}

func TestValidateResourceNameRejectsAbsoluteAndWindowsPaths(t *testing.T) {
	for _, name := range []string{
		"/tmp/escape.txt",
		"../outside.txt",
		"\\\\server\\share\\escape.txt",
		"C:/tmp/escape.txt",
		"C:\\tmp\\escape.txt",
		"C:relative/path.txt",
		"//server/share/escape.txt",
		" inside.txt",
		"inside.txt ",
		"inside\x00.txt",
	} {
		if err := validateResourceName(name); err == nil {
			t.Fatalf("validateResourceName(%q) unexpectedly accepted invalid path", name)
		}
	}

	for _, name := range []string{"inside.txt", "nested/inside.txt", "./inside.txt", "a/../nested/inside.txt"} {
		if err := validateResourceName(name); err != nil {
			t.Fatalf("validateResourceName(%q) rejected a relative local path: %v", name, err)
		}
	}
}

func TestFileResolversHandleNilContextAndMaxInt64Limit(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	confined := ConfinedFileResolver{Root: root}
	// Passing nil context and math.MaxInt64 limit must not panic or overflow.
	var nilCtx context.Context
	data, err := confined.ReadFile(nilCtx, "ok.txt", math.MaxInt64)
	if err != nil || string(data) != "hello" {
		t.Fatalf("ConfinedFileResolver.ReadFile(nil, MaxInt64) = %q, %v", data, err)
	}
	entries, err := confined.ReadDir(nilCtx, ".")
	if err != nil || len(entries) != 1 {
		t.Fatalf("ConfinedFileResolver.ReadDir(nil) = %v, %v", entries, err)
	}
	trusted := TrustedFileResolver{}
	if _, err := trusted.ReadDir(nilCtx, root); err != nil {
		t.Fatalf("TrustedFileResolver.ReadDir(nil) failed: %v", err)
	}

	// Oversized regular files fail fast via Stat() with exact Actual size and nil LimitError is safe.
	if _, err := confined.ReadFile(context.Background(), "ok.txt", 3); err == nil || !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("expected LimitError for 5-byte file with limit=3, got %v", err)
	} else if limitErr, ok := errors.AsType[*LimitError](err); !ok || limitErr.Actual != 5 {
		t.Fatalf("expected LimitError.Actual=5 from Stat fast-fail, got %#v", err)
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := confined.ReadFile(canceledCtx, "ok.txt", 100); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from ConfinedFileResolver.ReadFile, got %v", err)
	}
	if _, err := trusted.ReadFile(canceledCtx, filepath.Join(root, "missing.txt"), 100); !errors.Is(err, context.Canceled) || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected TrustedFileResolver.ReadFile to honor canceled ctx before os.Open, got %v", err)
	}
	var nilLimit *LimitError
	if nilLimit.Error() != "" || nilLimit.Is(ErrLimitExceeded) {
		t.Fatal("nil *LimitError returned non-empty error or matched ErrLimitExceeded")
	}
}
