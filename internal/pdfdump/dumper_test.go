package pdfdump

import (
	"bytes"
	"compress/zlib"
	"errors"
	"math"
	"os"
	"strings"
	"testing"
)

func TestDecompressFlateRejectsExpandedStreamOverLimit(t *testing.T) {
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	if _, err := writer.Write(bytes.Repeat([]byte("A"), 4096)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := decompressFlate(compressed.Bytes(), 128)
	if err == nil || !strings.Contains(err.Error(), "exceeds byte limit 128") {
		t.Fatalf("expected decompression limit error, got %v", err)
	}
	var limitErr *InspectionLimitError
	if !errors.As(err, &limitErr) || limitErr.Stage != "decompressed stream" {
		t.Fatalf("expected typed decompression limit error, got %T: %v", err, err)
	}
}

func TestDecompressFlateWrapsInvalidStreamError(t *testing.T) {
	if _, err := decompressFlate([]byte("not-zlib"), 128); err == nil || !strings.Contains(err.Error(), "open zlib stream") {
		t.Fatalf("expected wrapped zlib error, got %v", err)
	}
}

func TestDumpStreamObjectHandlesMissingStreamKeyword(t *testing.T) {
	var out bytes.Buffer
	dumper := boundedDumper{out: &out, limits: defaultLimits()}
	if err := dumper.dumpStreamObject("1", []byte("<< /Length 4 >>"), []byte("test")); err != nil {
		t.Fatalf("dumpStreamObject returned unexpected error: %v", err)
	}
	if !strings.Contains(out.String(), "test") {
		t.Fatalf("expected stream payload in output, got %q", out.String())
	}
}

func TestDumpPDFToRejectsCompressedExpansionOverLimit(t *testing.T) {
	var compressed bytes.Buffer
	writer := zlib.NewWriter(&compressed)
	if _, err := writer.Write(bytes.Repeat([]byte("A"), 4096)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	pdf := append([]byte("%PDF-1.4\n1 0 obj\n<</Filter /FlateDecode>>\nstream\n"), compressed.Bytes()...)
	pdf = append(pdf, []byte("\nendstream\nendobj\n%%EOF")...)
	path := t.TempDir() + "/compressed.pdf"
	if err := os.WriteFile(path, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	err := DumpPDFTo(path, &bytes.Buffer{}, Limits{InputBytes: 1 << 20, DecompressedBytes: 128})
	var limitErr *InspectionLimitError
	if !errors.As(err, &limitErr) || limitErr.Stage != "decompressed stream" {
		t.Fatalf("expected typed decompression limit error, got %T: %v", err, err)
	}
}

func TestDumpPDFToPropagatesWriterError(t *testing.T) {
	path := t.TempDir() + "/minimal.pdf"
	if err := os.WriteFile(path, []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := errors.New("writer failed")
	err := DumpPDFTo(path, failingWriter{err: want}, Limits{InputBytes: 1024, DecompressedBytes: 1024})
	if !errors.Is(err, want) {
		t.Fatalf("expected writer error, got %v", err)
	}
}

func TestDumpPDFToRejectsOversizedInputWithTypedError(t *testing.T) {
	path := t.TempDir() + "/large.pdf"
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), 129), 0o600); err != nil {
		t.Fatal(err)
	}
	err := DumpPDFTo(path, &bytes.Buffer{}, Limits{InputBytes: 128, DecompressedBytes: 128})
	var limitErr *InspectionLimitError
	if !errors.As(err, &limitErr) || limitErr.Stage != "PDF input" {
		t.Fatalf("expected typed input limit error, got %T: %v", err, err)
	}
}

func TestDumpPDFToHandlesMaxInt64LimitsAndOmitsANSIForBuffers(t *testing.T) {
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write([]byte("q\n0 0 10 10 re\nf\nQ\n")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	// Passing math.MaxInt64 must not overflow limit+1 into math.MinInt64.
	decoded, err := decompressFlate(compressed.Bytes(), math.MaxInt64)
	if err != nil || !bytes.Contains(decoded, []byte("re")) {
		t.Fatalf("decompressFlate(MaxInt64) = %q, %v", decoded, err)
	}

	pdf := append([]byte("%PDF-1.4\n1 0 obj\n<</Filter /FlateDecode>>\nstream\n"), compressed.Bytes()...)
	pdf = append(pdf, []byte("\nendstream\nendobj\n%%EOF")...)
	path := t.TempDir() + "/maxlimit.pdf"
	if err := os.WriteFile(path, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := DumpPDFTo(path, &buf, Limits{InputBytes: math.MaxInt64, DecompressedBytes: math.MaxInt64}); err != nil {
		t.Fatalf("DumpPDFTo(MaxInt64) failed: %v", err)
	}
	if strings.Contains(buf.String(), "\x1b[") {
		t.Fatalf("DumpPDFTo emitted ANSI escape codes into non-stdout buffer")
	}
}

func TestFormatXRefStreamRejectsNegativeWidthsAndOverflowingIndex(t *testing.T) {
	cases := []struct {
		name string
		dict string
		want string
	}{
		{name: "negative width", dict: `<< /Type /XRef /W [-1 5 -2] /Size 1 >>`, want: "invalid /W"},
		{name: "negative size", dict: `<< /Type /XRef /W [1 2 1] /Size -5 >>`, want: "invalid /Size"},
		{name: "negative index count", dict: `<< /Type /XRef /W [1 2 1] /Index [0 -3] >>`, want: "negative count"},
		{name: "overflowing index count", dict: `<< /Type /XRef /W [1 2 1] /Index [0 9223372036854775807] >>`, want: "overflows bounds"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := formatXRefStream([]byte{1, 0, 1, 0}, tc.dict)
			if !strings.Contains(got, tc.want) {
				t.Fatalf("formatXRefStream(%s) = %q, want containing %q", tc.dict, got, tc.want)
			}
		})
	}
	pos := 0
	if _, ok := readBigEndianField([]byte{1, 2}, &pos, -1); ok || pos != 0 {
		t.Fatalf("readBigEndianField with negative width succeeded or mutated pos=%d", pos)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func FuzzDecompressFlateBounded(f *testing.F) {
	f.Add([]byte{0x78, 0x9c, 0x03, 0x00, 0x00, 0x00, 0x00, 0x01})
	f.Add([]byte("not-zlib"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			t.Skip()
		}
		decoded, _ := decompressFlate(data, 64<<10)
		if len(decoded) > 64<<10 {
			t.Fatalf("decoded %d bytes beyond limit", len(decoded))
		}
	})
}
