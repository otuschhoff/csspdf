package templating

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxRomanCounterValue  = 3999
	alphaAlphabetLen      = 26
	maxCSSHexEscapeDigits = 6
	minSurrogateCodePoint = 0xD800
	maxSurrogateCodePoint = 0xDFFF
)

func formatCounterValue(n int, style string) string {
	switch strings.ToLower(strings.TrimSpace(style)) {
	case "lower-roman":
		if s, ok := formatRomanCounter(n); ok {
			return strings.ToLower(s)
		}
	case "upper-roman":
		if s, ok := formatRomanCounter(n); ok {
			return s
		}
	case "lower-alpha", "lower-latin":
		if s, ok := formatAlphaCounter(n, 'a'); ok {
			return s
		}
	case "upper-alpha", "upper-latin":
		if s, ok := formatAlphaCounter(n, 'A'); ok {
			return s
		}
	}
	return strconv.Itoa(n)
}

type romanNumeral struct {
	value  int
	symbol string
}

//nolint:gochecknoglobals // read-only Roman numeral conversion table per CSS Counter Styles Level 3
var romanNumerals = [...]romanNumeral{
	{1000, "M"},
	{900, "CM"},
	{500, "D"},
	{400, "CD"},
	{100, "C"},
	{90, "XC"},
	{50, "L"},
	{40, "XL"},
	{10, "X"},
	{9, "IX"},
	{5, "V"},
	{4, "IV"},
	{1, "I"},
}

func formatRomanCounter(n int) (string, bool) {
	if n < 1 || n > maxRomanCounterValue {
		return "", false
	}
	var b strings.Builder
	rem := n
	for _, rn := range romanNumerals {
		for rem >= rn.value {
			b.WriteString(rn.symbol)
			rem -= rn.value
		}
	}
	return b.String(), true
}

func formatAlphaCounter(n int, base byte) (string, bool) {
	if n < 1 {
		return "", false
	}
	var buf [16]byte
	pos := len(buf)
	for rem := n; rem > 0; {
		rem--
		pos--
		buf[pos] = base + byte(rem%alphaAlphabetLen)
		rem /= alphaAlphabetLen
	}
	return string(buf[pos:]), true
}

// unescapeCSSString decodes CSS backslash escapes per W3C CSS Syntax Module
// Level 3 §4.3.7 (1-6 hexadecimal digits plus optional single trailing
// whitespace, as well as \n, \t, and escaped punctuation) in a single pass.
func unescapeCSSString(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			r, nextIdx, isHex := consumeCSSHexEscape(s, i+1)
			if isHex {
				b.WriteRune(r)
				i = nextIdx
				continue
			}
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(s[i])
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func consumeCSSHexEscape(s string, start int) (rune, int, bool) {
	if start >= len(s) || !isCSSHexDigit(s[start]) {
		return 0, start, false
	}
	end := start
	for end < len(s) && end-start < maxCSSHexEscapeDigits && isCSSHexDigit(s[end]) {
		end++
	}
	codePoint, err := strconv.ParseUint(s[start:end], 16, 32)
	nextIdx := end - 1
	if end < len(s) {
		switch s[end] {
		case '\r':
			if end+1 < len(s) && s[end+1] == '\n' {
				nextIdx = end + 1
			} else {
				nextIdx = end
			}
		case ' ', '\t', '\n', '\f':
			nextIdx = end
		}
	}
	if err != nil || codePoint == 0 || codePoint > uint64(utf8.MaxRune) ||
		(codePoint >= minSurrogateCodePoint && codePoint <= maxSurrogateCodePoint) {
		return utf8.RuneError, nextIdx, true
	}
	return rune(codePoint), nextIdx, true
}

func isCSSHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}
