package csspdf

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestJSONSourceDecodeInto_PreservesLargeIntegerAcrossInputModes(t *testing.T) {
	const largeInteger = "9007199254740993"
	dir := t.TempDir()
	filePath := filepath.Join(dir, "data.json")
	writeFile(t, filePath, `{"id":`+largeInteger+`}`)
	fsys := fstest.MapFS{
		"data.json": &fstest.MapFile{Data: []byte(`{"id":` + largeInteger + `}`)},
	}

	testCases := []struct {
		name   string
		source JSONSource
	}{
		{name: "object", source: JSONSource{Object: map[string]any{"id": int64(9007199254740993)}}},
		{name: "raw", source: JSONSource{Raw: []byte(`{"id":` + largeInteger + `}`)}},
		{name: "text", source: JSONSource{Text: `{"id":` + largeInteger + `}`}},
		{name: "file", source: JSONSource{FilePath: filePath}},
		{name: "fs", source: JSONSource{FS: fsys, FSPath: "data.json"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var decoded map[string]any
			if err := testCase.source.DecodeInto(&decoded, "source data"); err != nil {
				t.Fatalf("DecodeInto returned error: %v", err)
			}
			number, ok := decoded["id"].(json.Number)
			if !ok {
				t.Fatalf("decoded id type = %T, want json.Number", decoded["id"])
			}
			if number.String() != largeInteger {
				t.Fatalf("decoded id = %q, want %q", number, largeInteger)
			}
		})
	}
}

func TestSourcesPreCheckBudgetRejectFSDirectoryAndParseTemplateDates(t *testing.T) {
	t.Parallel()

	// 1. Pre-copy byte budget checks on TextSource.Raw and JSONSource.Text.
	_, err := (TextSource{Raw: []byte("0123456789")}).resolve(context.Background(), TrustedFileResolver{}, 4, "template HTML")
	var budgetErr *BudgetError
	if !errors.As(err, &budgetErr) || budgetErr.Stage != "template HTML source bytes" || budgetErr.Actual != 10 {
		t.Fatalf("unexpected TextSource.Raw BudgetError: %+v (err=%v)", budgetErr, err)
	}

	var target map[string]any
	err = (JSONSource{Text: `{"a":123456789}`}).decodeIntoContext(context.Background(), TrustedFileResolver{}, 4, &target, "source data", false)
	if !errors.As(err, &budgetErr) || budgetErr.Stage != "source data source bytes" || budgetErr.Actual != 15 {
		t.Fatalf("unexpected JSONSource.Text BudgetError: %+v (err=%v)", budgetErr, err)
	}

	// 2. readFSFile rejects directory entries cleanly.
	mapFS := fstest.MapFS{
		"dir":          &fstest.MapFile{Mode: fs.ModeDir},
		"dir/doc.html": &fstest.MapFile{Data: []byte("<div>ok</div>")},
	}
	if _, dirErr := readFSFile(context.Background(), mapFS, "dir", 1024); dirErr == nil || !strings.Contains(dirErr.Error(), "directory") {
		t.Fatalf("expected directory error from readFSFile, got %v", dirErr)
	}

	// 3. parseTemplateTime fast-paths YYYY-MM-DD, YYYY-MM, RFC3339Nano, and space-separated timestamps.
	for _, valid := range []string{"2026-09-08", "2026-09", "2026-09-08T12:30:45.123456789Z", "2026-09-08 12:30:45", "2026-09-08 12:30"} {
		if parsed, ok := parseTemplateTime(valid); !ok || parsed.Year() != 2026 {
			t.Fatalf("parseTemplateTime(%q) = (%v, %v), want year 2026", valid, parsed, ok)
		}
	}
	if _, ok := parseTemplateTime("not-a-date"); ok {
		t.Fatal("expected parseTemplateTime('not-a-date') to fail")
	}
}
