package pdfdump

import (
	"fmt"
	"strings"
)

const (
	minReadableTextRatio     = 0.7
	maxBinaryByteRatio       = 0.3
	hexDumpPreviewBytes      = 128
	objStreamIndexMatchCount = 3
)

func formatHintStream(decoded []byte, dictStr string) string {
	dm := dictEntriesMap(strings.TrimSpace(dictStr))
	s, okS := parseIntValue(dm["S"])
	i, okI := parseIntValue(dm["I"])
	if !okS || !okI {
		return formatStreamContent(decoded)
	}
	if s < 0 {
		s = 0
	}
	if i < 0 {
		i = 0
	}
	if s > len(decoded) {
		s = len(decoded)
	}
	if i > len(decoded) {
		i = len(decoded)
	}
	if i < s {
		i = s
	}

	secA := decoded[:s]
	secB := decoded[s:i]
	secC := decoded[i:]

	var b strings.Builder
	b.WriteString("Decoded hint stream (heuristic):\n")
	fmt.Fprintf(&b, "- total bytes: %d\n", len(decoded))
	fmt.Fprintf(&b, "- /S boundary: %d\n", s)
	fmt.Fprintf(&b, "- /I boundary: %d\n", i)
	b.WriteString("- Sections:\n")
	fmt.Fprintf(&b, "  - A [0:%d] (%d bytes)\n", s, len(secA))
	fmt.Fprintf(&b, "  - B [%d:%d] (%d bytes)\n", s, i, len(secB))
	fmt.Fprintf(&b, "  - C [%d:%d] (%d bytes)\n", i, len(decoded), len(secC))

	b.WriteString("- A hex dump:\n")
	b.WriteString(hexDump(secA, 16, hexDumpPreviewBytes))
	if len(secB) > 0 {
		b.WriteString("- B hex dump:\n")
		b.WriteString(hexDump(secB, 16, hexDumpPreviewBytes))
	}
	if len(secC) > 0 {
		b.WriteString("- C hex dump:\n")
		b.WriteString(hexDump(secC, 16, hexDumpPreviewBytes))
	}
	return b.String()
}

func isBinaryContent(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	nonPrintable := 0
	for _, b := range data {
		if (b < 32 && b != 9 && b != 10 && b != 13) || b > 126 {
			nonPrintable++
		}
	}
	return float64(nonPrintable)/float64(len(data)) > maxBinaryByteRatio
}

func formatStreamContent(content []byte) string {
	return formatStreamContentWithColor(content, false)
}

func formatStreamContentWithColor(content []byte, useColor bool) string {
	if isBinaryContent(content) {
		return fmt.Sprintf("[binary data, %d bytes]", len(content))
	}

	text := normalizeStreamLineBreaks(string(content))

	var result strings.Builder
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		writeFormattedStreamLine(&result, trimmed, useColor)
	}
	return result.String()
}

func normalizeStreamLineBreaks(text string) string {
	if strings.Contains(text, ">><") || strings.Contains(text, ">> <") {
		text = strings.ReplaceAll(text, ">><<", ">>\n<<")
		text = strings.ReplaceAll(text, ">><", ">>\n<")
		text = dictBoundaryRe.ReplaceAllString(text, ">>\n<<")
	}
	return objStreamHeaderRe.ReplaceAllString(text, "$1\n$2")
}

func writeFormattedStreamLine(result *strings.Builder, trimmed string, useColor bool) {
	if pdfCommandsLineRe.MatchString(" " + trimmed + " ") {
		for cmdLine := range strings.SplitSeq(formatPdfCommands(trimmed), "\n") {
			clean := strings.TrimSpace(cmdLine)
			if clean == "" {
				continue
			}
			result.WriteString(clean)
			result.WriteString(commandCommentaryWithColor(clean, useColor))
			result.WriteString("\n")
		}
		return
	}
	if strings.HasPrefix(trimmed, "<<") && strings.HasSuffix(trimmed, ">>") {
		for dl := range strings.SplitSeq(formatDictionary(trimmed), "\n") {
			result.WriteString(strings.TrimRight(dl, "\r\n"))
			result.WriteString("\n")
		}
		return
	}
	result.WriteString(trimmed)
	result.WriteString("\n")
}

func indentLines(text, indent string) string {
	if text == "" {
		return ""
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i := range lines {
		if strings.TrimSpace(lines[i]) == "" {
			continue
		}
		lines[i] = indent + lines[i]
	}
	return strings.Join(lines, "\n") + "\n"
}

func formatObjectStreamContent(content []byte) string {
	return formatObjectStreamContentWithColor(content, false)
}

func formatObjectStreamContentWithColor(content []byte, useColor bool) string {
	text := string(content)
	matches := objStreamIndexRe.FindStringSubmatch(text)
	if len(matches) != objStreamIndexMatchCount {
		return formatStreamContentWithColor(content, useColor)
	}

	indexPart := strings.Fields(matches[1])
	contentPart := strings.TrimSpace(matches[2])
	objIDs := objectStreamIDs(indexPart)

	var b strings.Builder
	b.WriteString("Object stream index:\n")
	for i := 0; i+1 < len(indexPart); i += 2 {
		fmt.Fprintf(&b, "- obj %s @ %s\n", indexPart[i], indexPart[i+1])
	}

	b.WriteString("Embedded object payload:\n")
	b.WriteString(formatEmbeddedObjectStream(contentPart, objIDs, useColor))
	return b.String()
}

func objectStreamIDs(index []string) []string {
	ids := make([]string, 0, len(index)/2)
	for position := 0; position+1 < len(index); position += 2 {
		ids = append(ids, index[position])
	}
	return ids
}

func formatEmbeddedObjectStream(content string, objectIDs []string, useColor bool) string {
	var builder strings.Builder
	position := 0
	objectIndex := 0
	for position < len(content) {
		position = skipSpaces(content, position)
		if position >= len(content) {
			break
		}
		token, next := parsePDFObjectToken(content, position)
		trimTok := strings.TrimSpace(token)
		if next <= position || trimTok == "" {
			break
		}
		objectIndex = writeEmbeddedObjectToken(&builder, trimTok, objectIDs, objectIndex, useColor)
		position = next
	}
	return builder.String()
}

func writeEmbeddedObjectToken(builder *strings.Builder, trimTok string, objectIDs []string, objectIndex int, useColor bool) int {
	if !strings.HasPrefix(trimTok, "<<") || !strings.HasSuffix(trimTok, ">>") {
		builder.WriteString(formatStreamContentWithColor([]byte(trimTok), useColor))
		return objectIndex
	}
	pretty := formatDictionary(trimTok)
	if objectIndex < len(objectIDs) {
		pretty = annotateDictStartWithObjectID(pretty, objectIDs[objectIndex], useColor)
	}
	builder.WriteString(pretty)
	builder.WriteString("\n")
	return objectIndex + 1
}

func formatPdfCommands(text string) string {
	result := pdfOperatorSplitRe.ReplaceAllString(text, "$1\n")
	return multiNewlineRe.ReplaceAllString(result, "\n")
}
