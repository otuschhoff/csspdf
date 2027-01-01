// Package pdfdump inspects and formats PDF objects and streams with bounded
// input and decompression limits.
package pdfdump

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	limitmarker "github.com/otuschhoff/csspdf/internal/limit"
)

type Limits struct {
	InputBytes        int64
	DecompressedBytes int64
}

// InspectionLimitError reports a PDF inspection byte ceiling violation.
type InspectionLimitError struct {
	Stage  string
	Limit  int64
	Actual int64
}

func (e *InspectionLimitError) Error() string {
	return fmt.Sprintf("%s exceeds byte limit %d (actual=%d)", e.Stage, e.Limit, e.Actual)
}

func (e *InspectionLimitError) Is(target error) bool {
	return target == limitmarker.ErrExceeded
}

const (
	defaultInputLimitBytes        = 128 << 20
	defaultDecompressedLimitBytes = 64 << 20
	dumpRuleWidth                 = 80
	maxInlineDictPreviewBytes     = 500
	maxPrintedDictBytes           = 2000
)

// DefaultLimits returns conservative input and decompression byte ceilings.
func DefaultLimits() Limits {
	return Limits{InputBytes: defaultInputLimitBytes, DecompressedBytes: defaultDecompressedLimitBytes}
}

func defaultLimits() Limits {
	return DefaultLimits()
}

// DumpPDF reads a PDF file and prints its structure with bounded parsing.
func DumpPDF(pdfPath string) error {
	return DumpPDFTo(pdfPath, os.Stdout, DefaultLimits())
}

type errorWriter struct {
	w   io.Writer
	err error
}

func (w *errorWriter) Write(data []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	n, err := w.w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

type boundedDumper struct {
	out      io.Writer
	limits   Limits
	useColor bool
}

// DumpPDFTo writes a bounded PDF inspection to out.
func DumpPDFTo(pdfPath string, out io.Writer, limits Limits) (returnErr error) {
	if out == nil {
		return errors.New("PDF dump output writer is required")
	}
	if limits.InputBytes <= 0 || limits.DecompressedBytes <= 0 {
		return errors.New("PDF dump limits must be positive")
	}
	checkedOut := &errorWriter{w: out}
	defer func() {
		if checkedOut.err != nil {
			returnErr = fmt.Errorf("write PDF dump: %w", checkedOut.err)
		}
	}()
	useColor := out == os.Stdout && stdoutSupportsColor()
	return (&boundedDumper{out: checkedOut, limits: limits, useColor: useColor}).dump(pdfPath)
}

func (d *boundedDumper) dump(pdfPath string) error {
	data, err := readBoundedPDF(pdfPath, d.limits.InputBytes)
	if err != nil {
		return err
	}
	fmt.Fprintf(d.out, "PDF Stream Dump: %s\n", pdfPath)
	fmt.Fprintln(d.out, strings.Repeat("=", dumpRuleWidth))
	matches := objRe.FindAllSubmatch(data, -1)
	for _, match := range matches {
		if err := d.dumpObject(match); err != nil {
			return err
		}
	}
	fmt.Fprintln(d.out, "\n"+strings.Repeat("=", dumpRuleWidth))
	fmt.Fprintf(d.out, "Total objects processed: %d\n", len(matches))
	return nil
}

func readBoundedPDF(pdfPath string, limit int64) ([]byte, error) {
	//nolint:gosec // caller-supplied PDF path is the intended inspection target
	file, err := os.Open(pdfPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read PDF: %w", err)
	}
	defer file.Close()
	reader := io.Reader(file)
	if limit > 0 && limit < math.MaxInt64 {
		reader = io.LimitReader(file, limit+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("failed to read PDF: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, &InspectionLimitError{Stage: "PDF input", Limit: limit, Actual: int64(len(data))}
	}
	return data, nil
}

func (d *boundedDumper) dumpObject(match [][]byte) error {
	objNum, objBody := string(match[1]), match[2]
	dictPart, streamData, hasStream := extractPDFStream(objBody)
	if !hasStream {
		d.dumpObjectWithoutStream(objNum, objBody)
		return nil
	}
	return d.dumpStreamObject(objNum, dictPart, streamData)
}

func (d *boundedDumper) dumpObjectWithoutStream(objNum string, objBody []byte) {
	dictBody := strings.TrimSpace(string(objBody))
	optional := isOptionalObject(dictBody)
	if len(dictBody) > maxInlineDictPreviewBytes {
		dictBody = dictBody[:maxInlineDictPreviewBytes] + "..."
	}
	if !isBinaryContent([]byte(dictBody)) && len(dictBody) < maxPrintedDictBytes {
		fmt.Fprintf(d.out, "\n%s\n", objectHeaderWithColor(objNum, optional, d.useColor))
		fmt.Fprintln(d.out, "  Kind: no stream")
		fmt.Fprintln(d.out, indentLines(formatDictionary(dictBody), "  "))
	}
}

func (d *boundedDumper) dumpStreamObject(objNum string, dictPart, streamData []byte) error {
	dictStr := strings.TrimSpace(string(dictPart))
	isHint := isHintBinaryStream(dictStr)
	d.dumpStreamHeader(objNum, dictStr, isHint)
	decodedData, err := d.decodeStream(objNum, dictPart, streamData)
	if err != nil {
		return err
	}
	formatted := formatDecodedStream(decodedData, dictPart, dictStr, isHint, d.useColor)
	if formatted != "" {
		fmt.Fprint(d.out, indentLines(formatted, "    "))
	}
	return nil
}

// extractPDFStream locates a stream inside an object body per ISO 32000-1
// §7.3.8.1: the "stream" keyword must appear at a token boundary followed by an
// EOL, direct integer /Length slices exact binary bytes when "endstream"
// immediately follows (preserving trailing whitespace bytes in Flate/Adler-32
// data), and fallback endstream scanning strips at most one framing EOL.
func extractPDFStream(objBody []byte) ([]byte, []byte, bool) {
	streamIdx := findStreamKeyword(objBody)
	if streamIdx < 0 {
		return nil, nil, false
	}
	dictPart := objBody[:streamIdx]
	afterKeyword := trimLeadingSingleEOL(objBody[streamIdx+len("stream"):])

	dm := dictEntriesMap(strings.TrimSpace(string(dictPart)))
	if declaredLen, ok := parseIntValue(dm["Length"]); ok && declaredLen >= 0 && declaredLen <= len(afterKeyword) {
		after := trimLeadingSingleEOL(afterKeyword[declaredLen:])
		if bytes.HasPrefix(after, []byte("endstream")) {
			return dictPart, afterKeyword[:declaredLen], true
		}
	}

	beforeEnd, _, found := bytes.Cut(afterKeyword, []byte("endstream"))
	if !found {
		return nil, nil, false
	}
	return dictPart, trimSingleTrailingEOL(beforeEnd), true
}

func findStreamKeyword(objBody []byte) int {
	const kw = "stream"
	for offset := 0; offset < len(objBody); {
		rel := bytes.Index(objBody[offset:], []byte(kw))
		if rel < 0 {
			return -1
		}
		idx := offset + rel
		afterIdx := idx + len(kw)
		prevOK := idx == 0 || isStreamKeywordBoundary(objBody[idx-1])
		nextOK := afterIdx < len(objBody) && (objBody[afterIdx] == '\r' || objBody[afterIdx] == '\n')
		if prevOK && nextOK {
			return idx
		}
		offset = idx + len(kw)
	}
	return -1
}

func isStreamKeywordBoundary(b byte) bool {
	return b == '>' || b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func trimLeadingSingleEOL(data []byte) []byte {
	if bytes.HasPrefix(data, []byte("\r\n")) {
		return data[2:]
	}
	if bytes.HasPrefix(data, []byte("\n")) || bytes.HasPrefix(data, []byte("\r")) {
		return data[1:]
	}
	return data
}

func trimSingleTrailingEOL(data []byte) []byte {
	if bytes.HasSuffix(data, []byte("\r\n")) {
		return data[:len(data)-2]
	}
	if bytes.HasSuffix(data, []byte("\n")) || bytes.HasSuffix(data, []byte("\r")) {
		return data[:len(data)-1]
	}
	return data
}

func (d *boundedDumper) dumpStreamHeader(objNum, dictStr string, isHint bool) {
	fmt.Fprintf(d.out, "\n%s\n", objectHeaderWithColor(objNum, isOptionalObject(dictStr), d.useColor))
	if isHint {
		fmt.Fprintln(d.out, "  Kind: Hint stream")
	}
	fmt.Fprintln(d.out, "  Dictionary:")
	fmt.Fprint(d.out, indentLines(annotateDictStartWithObjectID(formatDictionary(dictStr), objNum, d.useColor), "    "))
}

func (d *boundedDumper) decodeStream(objNum string, dictPart, streamData []byte) ([]byte, error) {
	if !bytes.Contains(dictPart, []byte("FlateDecode")) {
		fmt.Fprintf(d.out, "  Stream (%d bytes, uncompressed):\n", len(streamData))
		return streamData, nil
	}
	decodedData, err := decompressFlate(streamData, d.limits.DecompressedBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to decompress object %s stream: %w", objNum, err)
	}
	fmt.Fprintf(d.out, "  Stream (decompressed %d -> %d bytes):\n", len(streamData), len(decodedData))
	return decodedData, nil
}

func formatDecodedStream(data, dictPart []byte, dictStr string, isHint, useColor bool) string {
	switch {
	case bytes.Contains(dictPart, []byte("/ObjStm")), bytes.Contains(dictPart, []byte("/Type/ObjStm")):
		return formatObjectStreamContentWithColor(data, useColor)
	case bytes.Contains(dictPart, []byte("/Type /XRef")), bytes.Contains(dictPart, []byte("/Type/XRef")):
		return formatXRefStream(data, dictStr)
	case isHint:
		return formatHintStream(data, dictStr)
	default:
		return formatStreamContentWithColor(data, useColor)
	}
}
