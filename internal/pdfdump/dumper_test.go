package pdfdump

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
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
	dumper := boundedDumper{out: &out, limits: DefaultLimits()}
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

func TestExtractPDFStreamPreservesTrailingWhitespaceInBinaryStreams(t *testing.T) {
	// Verify FlateDecode streams whose compressed bytes (e.g. Adler-32 trailer)
	// end in ASCII whitespace bytes (0x20, 0x09, 0x0a, 0x0d) are preserved intact
	// both when /Length is declared and when falling back to endstream framing.
	var payloadEndingWithSpace []byte
	for i := range 2000 {
		var compressed bytes.Buffer
		w := zlib.NewWriter(&compressed)
		_, _ = fmt.Fprintf(w, "BT /F1 10 Tf (item-%d) Tj ET", i)
		_ = w.Close()
		b := compressed.Bytes()
		if last := b[len(b)-1]; last == ' ' || last == '\t' || last == '\n' || last == '\r' {
			payloadEndingWithSpace = b
			break
		}
	}
	if len(payloadEndingWithSpace) == 0 {
		t.Fatal("failed to construct zlib payload ending in ASCII whitespace byte")
	}

	pdfWithLength := append(
		fmt.Appendf(nil, "%%PDF-1.4\n1 0 obj\n<</Filter /FlateDecode /Length %d>>\nstream\n", len(payloadEndingWithSpace)),
		payloadEndingWithSpace...,
	)
	pdfWithLength = append(pdfWithLength, []byte("\nendstream\nendobj\n%%EOF")...)
	p1 := t.TempDir() + "/with_length.pdf"
	if err := os.WriteFile(p1, pdfWithLength, 0o600); err != nil {
		t.Fatal(err)
	}
	var out1 bytes.Buffer
	if err := DumpPDFTo(p1, &out1, DefaultLimits()); err != nil {
		t.Fatalf("DumpPDFTo with /Length failed on whitespace-terminated zlib stream: %v", err)
	}
	if !strings.Contains(out1.String(), "item-") {
		t.Fatalf("expected decompressed text in dump output, got:\n%s", out1.String())
	}

	// Also verify fallback framing when /Length is absent and stream ends with space/tab/newline.
	pdfNoLength := append([]byte("%PDF-1.4\n1 0 obj\n<</Filter /FlateDecode>>\nstream\n"), payloadEndingWithSpace...)
	pdfNoLength = append(pdfNoLength, []byte("\nendstream\nendobj\n%%EOF")...)
	p2 := t.TempDir() + "/no_length.pdf"
	if err := os.WriteFile(p2, pdfNoLength, 0o600); err != nil {
		t.Fatal(err)
	}
	var out2 bytes.Buffer
	if err := DumpPDFTo(p2, &out2, DefaultLimits()); err != nil {
		t.Fatalf("DumpPDFTo without /Length failed on whitespace-terminated zlib stream: %v", err)
	}
	if !strings.Contains(out2.String(), "item-") {
		t.Fatalf("expected decompressed text without /Length, got:\n%s", out2.String())
	}

	// Verify keyword boundary ignores "stream" inside dictionary string/name and
	// handles CRLF, CR, missing endstream, and unframed endings.
	bodyWithString := []byte("<< /Title (my stream) /Upstream 1 /Length 3 >>\r\nstream\r\nABC\r\nendstream")
	dict, data, ok := extractPDFStream(bodyWithString)
	if !ok || !bytes.Contains(dict, []byte("/Upstream")) || string(data) != "ABC" {
		t.Fatalf("extractPDFStream with dictionary string = (%q, %q, %v), want data=ABC", dict, data, ok)
	}
	if _, crData, crOK := extractPDFStream([]byte("<<>>\rstream\rXYZ\rendstream")); !crOK || string(crData) != "XYZ" {
		t.Fatalf("extractPDFStream with CR = (%q, %v), want XYZ", crData, crOK)
	}
	if _, _, missingEndOK := extractPDFStream([]byte("<<>>\nstream\nXYZ")); missingEndOK {
		t.Fatal("extractPDFStream accepted stream missing endstream")
	}
	if got := string(trimSingleTrailingEOL([]byte("ABC\r\n"))); got != "ABC" {
		t.Fatalf("trimSingleTrailingEOL(CRLF) = %q, want ABC", got)
	}
	if got := string(trimSingleTrailingEOL([]byte("ABC"))); got != "ABC" {
		t.Fatalf("trimSingleTrailingEOL(no EOL) = %q, want ABC", got)
	}
	if got := string(trimLeadingSingleEOL([]byte("ABC"))); got != "ABC" {
		t.Fatalf("trimLeadingSingleEOL(no EOL) = %q, want ABC", got)
	}
}

func TestNestedDictionaryLiteralStringsAndColorAndStreamDispatch(t *testing.T) {
	// Nested dictionary/array tokens must not terminate on ">>" or "]" inside PDF literal strings.
	entries := dictEntriesMap(`<< /Info << /Title (a >> b \(c\)) >> /Arr [(x ] y) 1] /Length 5 >>`)
	if entries["Info"] != `<< /Title (a >> b \(c\)) >>` {
		t.Fatalf("nested dict with literal >> = %q", entries["Info"])
	}
	if entries["Arr"] != `[(x ] y) 1]` {
		t.Fatalf("nested array with literal ] = %q", entries["Arr"])
	}

	// Cover formatDecodedStream dispatch for /ObjStm, /Type /XRef, hint, and content streams.
	if got := formatDecodedStream([]byte("1 0 << /Type /Font >>"), []byte("<< /Type /ObjStm >>"), "<< /Type /ObjStm >>", false, false); !strings.Contains(got, "Object stream index") {
		t.Fatalf("ObjStm dispatch = %q", got)
	}
	if got := formatDecodedStream([]byte{1, 0, 1, 0}, []byte("<< /Type /XRef /W [1 2 1] /Size 1 >>"), "<< /Type /XRef /W [1 2 1] /Size 1 >>", false, false); !strings.Contains(got, "XRef") {
		t.Fatalf("XRef dispatch = %q", got)
	}
	if got := formatDecodedStream([]byte{1, 2, 3}, []byte("<< /S 1 /I 2 /Filter /FlateDecode >>"), "<< /S 1 /I 2 /Filter /FlateDecode >>", true, false); !strings.Contains(got, "hint stream") {
		t.Fatalf("hint dispatch = %q", got)
	}

	// Cover ANSI styling helpers and stdoutSupportsColor environment branches deterministically.
	if got := styleANSI("hi", "31", true); got != "\x1b[31mhi\x1b[0m" {
		t.Fatalf("styleANSI(true) = %q", got)
	}
	if got := objectHeaderWithColor("1", true, true); !strings.Contains(got, "(optional)") || !strings.Contains(got, "\x1b[") {
		t.Fatalf("objectHeaderWithColor(optional, color) = %q", got)
	}
	if got := objectHeaderWithColor("2", false, true); !strings.Contains(got, "OBJECT: 2") || !strings.Contains(got, "\x1b[") {
		t.Fatalf("objectHeaderWithColor(required, color) = %q", got)
	}
	t.Setenv("NO_COLOR", "1")
	if stdoutSupportsColor() {
		t.Fatal("stdoutSupportsColor returned true with NO_COLOR=1")
	}
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if stdoutSupportsColor() {
		t.Fatal("stdoutSupportsColor returned true with TERM=dumb")
	}
	t.Setenv("TERM", "xterm-256color")
	_ = stdoutSupportsColor()

	// Verify XRef /W field-width cap (>8), /Columns MaxInt overflow guard, negative
	// /Index start object ID, /Index start+count overflow, and empty /Index [0 0] range.
	if got := formatXRefStream([]byte{1, 2, 3}, `<< /Type /XRef /W [9 1 1] /Size 1 >>`); !strings.Contains(got, "invalid /W") {
		t.Fatalf("expected invalid /W for width > 8, got %q", got)
	}
	if got := formatXRefStream([]byte{1, 2, 3}, `<< /Type /XRef /W [9223372036854775807 1 1] /Size 1 >>`); !strings.Contains(got, "invalid /W") {
		t.Fatalf("expected invalid /W for overflowing width, got %q", got)
	}
	if _, predErr := decodePNGPredictor([]byte{0, 1}, math.MaxInt); predErr == nil {
		t.Fatal("decodePNGPredictor accepted columns == math.MaxInt")
	}
	if got := formatXRefStream([]byte{1, 0, 1, 0}, `<< /Type /XRef /W [1 2 1] /Index [-1 1] >>`); !strings.Contains(got, "negative") {
		t.Fatalf("expected negative /Index start rejection, got %q", got)
	}
	if got := formatXRefStream([]byte{1, 0, 1, 0}, `<< /Type /XRef /W [1 2 1] /Index [9223372036854775807 2] >>`); !strings.Contains(got, "overflows") {
		t.Fatalf("expected /Index start+count overflow rejection, got %q", got)
	}
	if got := formatXRefStream(nil, `<< /Type /XRef /W [1 2 1] /Index [5 0] >>`); !strings.Contains(got, "[empty @ 5] (0 entries)") {
		t.Fatalf("expected clean empty /Index range formatting, got %q", got)
	}
	pos := 0
	if _, ok := readBigEndianField(make([]byte, 16), &pos, 9); ok || pos != 0 {
		t.Fatalf("readBigEndianField accepted width=9 > 8 or mutated pos=%d", pos)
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
