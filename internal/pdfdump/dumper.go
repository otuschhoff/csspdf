package pdfdump

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
)

//nolint:gochecknoglobals // read-only PDF operator description table on hot stream formatting path
var pdfCommandComments = map[string]string{
	"q": "save graphics state", "Q": "restore graphics state",
	"cm": "concatenate transformation matrix", "CS": "set stroking color space",
	"SCN": "set stroking color/pattern", "w": "set line width",
	"m": "move to start point", "l": "line segment", "c": "cubic Bezier curve segment",
	"h": "close current path", "S": "stroke path", "s": "close and stroke path",
	"J": "set line cap style", "j": "set line join style", "d": "set line dash pattern",
	"G": "set stroking gray color", "g": "set non-stroking gray color",
	"RG": "set stroking RGB color", "rg": "set non-stroking RGB color",
	"W": "clip using non-zero winding rule", "W*": "clip using even-odd rule",
	"n":  "end path without filling or stroking",
	"re": "rectangle", "sh": "paint shading pattern", "Do": "invoke named XObject",
	"f":  "fill path using non-zero winding rule",
	"f*": "fill path using even-odd rule",
	"BT": "begin text object", "ET": "end text object",
	"Td": "move text position", "TD": "move text position and set leading",
	"Tm": "set text matrix", "T*": "move to start of next line",
	"Tf": "set text font and size", "Tj": "show text",
	"TJ": "show text with individual glyph positioning",
	"cs": "set non-stroking color space", "scn": "set non-stroking color/pattern",
	"B": "fill and stroke path", "B*": "fill and stroke path using even-odd rule",
}

var (
	objRe              = regexp.MustCompile(`(?s)(\d+)\s+\d+\s+obj\s*(.*?)\s*endobj`)
	dictBoundaryRe     = regexp.MustCompile(`>>\s*<<`)
	objStreamHeaderRe  = regexp.MustCompile(`(\d+\s+\d+)\s*(<<)`)
	objStreamIndexRe   = regexp.MustCompile(`^\s*((?:\d+\s+\d+\s+)+)(.*)$`)
	pdfCommandsLineRe  = regexp.MustCompile(`\s+(m|l|c|v|y|re|S|s|f|F|f\*|B|B\*|b|b\*|n|W|W\*|q|Q|cm|sh|SCN|scn|rg|RG|g|G|Do|Tf|Td|TD|Tm|T\*|Tj|TJ|'|"|d0|d1|ri|i|gs|CS|cs|SC|sc|BT|ET|BDC|BMC|EMC|DP|MP|h|w|J|j|M|d|k|K)\s*$`)
	pdfOperatorSplitRe = regexp.MustCompile(`\b(m|l|c|v|y|re|S|s|f\*|f|F|B\*|B|b\*|b|n|W\*|W|q|Q|cm|sh|SCN|scn|rg|RG|g|G|Do|Tf|Td|TD|Tm|T\*|Tj|TJ|d0|d1|ri|i|gs|CS|cs|SC|sc|BT|ET|BDC|BMC|EMC|DP|MP|h|w|J|j|M|d|k|K)\b(\s+)`)
	multiNewlineRe     = regexp.MustCompile(`\n\n+`)
)

func stdoutSupportsColor() bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	term := strings.ToLower(os.Getenv("TERM"))
	if term == "" || term == "dumb" {
		return false
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func styleANSI(s, code string, useColor bool) string {
	if !useColor {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func objectHeaderWithColor(objNum string, optional, useColor bool) string {
	banner := "OBJECT: " + objNum
	if optional {
		banner += " (optional)"
	}
	if useColor {
		if optional {
			return styleANSI("=== "+banner+" ===", "4;36", true)
		}
		return styleANSI("=== "+banner+" ===", "1;4;31", true)
	}
	return "==================== " + banner + " ===================="
}

func commandCommentary(cmdLine string) string {
	return commandCommentaryWithColor(cmdLine, stdoutSupportsColor())
}

func commandCommentaryWithColor(cmdLine string, useColor bool) string {
	line := strings.TrimSpace(cmdLine)
	if line == "" {
		return ""
	}
	op := line
	if lastSep := strings.LastIndexAny(line, " \t\r\n"); lastSep >= 0 {
		op = line[lastSep+1:]
	}

	msg, ok := pdfCommandComments[op]
	if !ok {
		return ""
	}

	if op == "TJ" {
		textContent := extractTJText(line)
		if textContent != "" && isReadable(textContent) {
			return "\n  " + styleANSI("# "+textContent, "90", useColor)
		}
		return ""
	}

	return "  " + styleANSI("# "+msg, "90", useColor)
}

func extractTJText(cmdLine string) string {
	start := strings.Index(cmdLine, "[")
	end := strings.LastIndex(cmdLine, "]")
	if start == -1 || end == -1 || start >= end {
		return ""
	}

	arrayContent := cmdLine[start+1 : end]
	state := textArrayState{}
	for index := range len(arrayContent) {
		state.consume(arrayContent[index])
	}
	return strings.Join(state.parts, "")
}

type textArrayState struct {
	parts                     []string
	current                   strings.Builder
	parenDepth                int
	inLiteral, inHex, escaped bool
}

func (state *textArrayState) consume(character byte) {
	if state.escaped {
		state.current.WriteByte(character)
		state.escaped = false
		return
	}
	if state.inLiteral {
		state.consumeLiteral(character)
		return
	}
	if state.inHex {
		state.consumeHex(character)
		return
	}
	switch character {
	case '(':
		state.inLiteral = true
		state.current.Reset()
	case '<':
		state.inHex = true
		state.current.Reset()
	}
}

func (state *textArrayState) consumeLiteral(character byte) {
	switch character {
	case '\\':
		state.current.WriteByte(character)
		state.escaped = true
	case '(':
		state.parenDepth++
		state.current.WriteByte(character)
	case ')':
		if state.parenDepth > 0 {
			state.parenDepth--
			state.current.WriteByte(character)
			return
		}
		state.parts = append(state.parts, state.current.String())
		state.inLiteral = false
	default:
		state.current.WriteByte(character)
	}
}

func (state *textArrayState) consumeHex(character byte) {
	switch character {
	case '<':
		state.current.Reset()
	case '>':
		if decoded := decodeHexString(state.current.String()); decoded != "" {
			state.parts = append(state.parts, decoded)
		}
		state.inHex = false
	default:
		state.current.WriteByte(character)
	}
}

func decodeHexString(hexStr string) string {
	var clean strings.Builder
	clean.Grow(len(hexStr) + 1)
	for i := range len(hexStr) {
		ch := hexStr[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' || ch == '\f' || ch == 0 {
			continue
		}
		clean.WriteByte(ch)
	}
	if clean.Len() == 0 {
		return ""
	}
	if clean.Len()%2 != 0 {
		clean.WriteByte('0')
	}
	normalized := clean.String()
	var result strings.Builder
	result.Grow(len(normalized) / 2)
	for i := 0; i < len(normalized); i += 2 {
		val, err := strconv.ParseUint(normalized[i:i+2], 16, 8)
		if err != nil {
			continue
		}
		result.WriteByte(byte(val))
	}
	return result.String()
}

func isReadable(s string) bool {
	if len(s) == 0 {
		return false
	}
	readableCount := 0
	for _, r := range s {
		if (r >= 32 && r <= 126) || r == '\t' || r == '\n' || r == '\r' {
			readableCount++
		}
	}
	return float64(readableCount)/float64(len(s)) >= minReadableTextRatio
}

func objectLabelText(objID string, useColor bool) string {
	return styleANSI("Object: "+objID, "90", useColor)
}

func annotateDictStartWithObjectID(prettyDict, objID string, useColor bool) string {
	firstLine, rest, hasNL := strings.Cut(prettyDict, "\n")
	if strings.TrimSpace(firstLine) != "<<" {
		return prettyDict
	}
	annotated := "<<  " + objectLabelText(objID, useColor)
	if !hasNL {
		return annotated
	}
	return annotated + "\n" + rest
}

func decompressFlate(data []byte, maxBytes int64) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("open zlib stream: %w", err)
	}
	defer r.Close()
	reader := io.Reader(r)
	if maxBytes > 0 && maxBytes < math.MaxInt64 {
		reader = io.LimitReader(r, maxBytes+1)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("decompress zlib stream: %w", err)
	}
	if maxBytes > 0 && int64(len(decoded)) > maxBytes {
		return nil, &InspectionLimitError{Stage: "decompressed stream", Limit: maxBytes, Actual: int64(len(decoded))}
	}
	return decoded, nil
}

func parseIntValue(raw string) (int, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false
	}
	return n, true
}

func isHintBinaryStream(dictStr string) bool {
	dm := dictEntriesMap(strings.TrimSpace(dictStr))
	_, hasS := parseIntValue(dm["S"])
	_, hasI := parseIntValue(dm["I"])
	_, hasFilter := dm["Filter"]
	_, hasType := dm["Type"]
	return hasS && hasI && hasFilter && !hasType
}

func hexDump(data []byte, bytesPerLine, maxBytes int) string {
	if len(data) == 0 {
		return "(empty)"
	}
	if bytesPerLine <= 0 {
		bytesPerLine = 16
	}
	limit := len(data)
	truncated := false
	if maxBytes > 0 && limit > maxBytes {
		limit = maxBytes
		truncated = true
	}

	var b strings.Builder
	for off := 0; off < limit; off += bytesPerLine {
		end := min(off+bytesPerLine, limit)
		writeHexDumpLine(&b, data[off:end], off, bytesPerLine)
	}
	if truncated {
		fmt.Fprintf(&b, "... (%d bytes omitted)\n", len(data)-limit)
	}
	return b.String()
}

func writeHexDumpLine(builder *strings.Builder, line []byte, offset, width int) {
	fmt.Fprintf(builder, "%04x: ", offset)
	for index := range width {
		if index < len(line) {
			fmt.Fprintf(builder, "%02x ", line[index])
		} else {
			builder.WriteString("   ")
		}
	}
	builder.WriteString(" |")
	for _, character := range line {
		if character >= 32 && character <= 126 {
			builder.WriteByte(character)
		} else {
			builder.WriteByte('.')
		}
	}
	builder.WriteString("|\n")
}
