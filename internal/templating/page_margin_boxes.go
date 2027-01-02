package templating

import (
	"regexp"
	"strings"
)

// PageMarginBox identifies one of the 6 standard CSS Paged Media margin boxes.
type PageMarginBox string

const (
	MarginBoxTopLeft      PageMarginBox = "top-left"
	MarginBoxTopCenter    PageMarginBox = "top-center"
	MarginBoxTopRight     PageMarginBox = "top-right"
	MarginBoxBottomLeft   PageMarginBox = "bottom-left"
	MarginBoxBottomCenter PageMarginBox = "bottom-center"
	MarginBoxBottomRight  PageMarginBox = "bottom-right"
)

// MarginContentKind identifies a token inside a CSS margin-box content declaration.
type MarginContentKind int

const (
	MarginContentText MarginContentKind = iota
	MarginContentPageCounter
	MarginContentPagesCounter
)

// MarginContentToken is one segment of a parsed CSS `content:` value.
type MarginContentToken struct {
	Kind  MarginContentKind
	Text  string
	Style string // optional CSS counter style: decimal, lower-roman, upper-roman, lower-alpha, upper-alpha
}

// PageMarginBoxRule holds a parsed @top-* or @bottom-* margin-box rule from @page.
type PageMarginBoxRule struct {
	Slot            PageMarginBox
	FirstPageOnly   bool
	ContentNone     bool
	ElementName     string
	ContentTokens   []MarginContentToken
	FontFace        string
	FontSize        float64
	FontStyle       string
	FontWeight      string
	Color           string
	BackgroundColor string
	TextAlign       string
	BorderTop       string
	BorderBottom    string
	PaddingTop      float64
	PaddingRight    float64
	PaddingBottom   float64
	PaddingLeft     float64
}

// EvaluateContent renders the margin-box text content for a given page and total pages.
func (r PageMarginBoxRule) EvaluateContent(page, total int) string {
	if r.ContentNone || len(r.ContentTokens) == 0 {
		return ""
	}
	var b strings.Builder
	for _, tok := range r.ContentTokens {
		switch tok.Kind {
		case MarginContentText:
			b.WriteString(tok.Text)
		case MarginContentPageCounter:
			b.WriteString(formatCounterValue(page, tok.Style))
		case MarginContentPagesCounter:
			b.WriteString(formatCounterValue(total, tok.Style))
		}
	}
	return b.String()
}

var (
	marginBoxAtRe      = regexp.MustCompile(`(?i)@(top-left|top-center|top-right|bottom-left|bottom-center|bottom-right)\s*\{`)
	pageRuleStartRe    = regexp.MustCompile(`(?i)@page\b([^{]*)\{`)
	contentElementRe   = regexp.MustCompile(`(?i)^element\(\s*([a-z0-9_-]+)\s*\)$`)
	contentTokenScanRe = regexp.MustCompile(`(?i)"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'|counter\(\s*(page|pages)(?:\s*,\s*([a-z0-9_-]+))?\s*\)`)
)

// skipCSSQuotedString returns the index of the closing quote for the CSS string
// starting at openIdx, honoring backslash escapes. If the string is
// unterminated, it returns len(s)-1.
func skipCSSQuotedString(s string, openIdx int) int {
	quote := s[openIdx]
	for i := openIdx + 1; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == quote {
			return i
		}
	}
	return len(s) - 1
}

// stripCSSComments removes CSS block comments (/* ... */) while preserving
// quoted string literals so comment text cannot spoof at-rules or braces.
func stripCSSComments(cssText string) string {
	if !strings.Contains(cssText, "/*") {
		return cssText
	}
	var out strings.Builder
	out.Grow(len(cssText))
	for i := 0; i < len(cssText); i++ {
		ch := cssText[i]
		if ch == '"' || ch == '\'' {
			end := skipCSSQuotedString(cssText, i)
			out.WriteString(cssText[i : end+1])
			i = end
			continue
		}
		if ch == '/' && i+1 < len(cssText) && cssText[i+1] == '*' {
			end := strings.Index(cssText[i+2:], "*/")
			if end < 0 {
				break
			}
			i += end + 3 //nolint:mnd // advance past opening "/*" and closing "*/" (loop increments +1)
			continue
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func containsMarginBoxKeyword(s string) bool {
	for i := range len(s) {
		if s[i] != '@' {
			continue
		}
		rem := s[i:]
		if (len(rem) >= 5 && strings.EqualFold(rem[:5], "@top-")) || (len(rem) >= 8 && strings.EqualFold(rem[:8], "@bottom-")) {
			return true
		}
	}
	return false
}

// stripPageMarginBoxes removes nested @top-* / @bottom-* blocks from @page rules
// so Douceur can parse the remaining standard @page declarations cleanly.
func stripPageMarginBoxes(cssText string) string {
	if !containsMarginBoxKeyword(cssText) {
		return cssText
	}
	cleaned := stripCSSComments(cssText)
	var out strings.Builder
	out.Grow(len(cleaned))
	pos := 0
	for pos < len(cleaned) {
		loc := marginBoxAtRe.FindStringIndex(cleaned[pos:])
		if loc == nil {
			out.WriteString(cleaned[pos:])
			break
		}
		start := pos + loc[0]
		openBrace := pos + loc[1] - 1
		if isInsideCSSString(cleaned, start) {
			out.WriteString(cleaned[pos : openBrace+1])
			pos = openBrace + 1
			continue
		}
		end := findMatchingBrace(cleaned, openBrace)
		if end < 0 {
			out.WriteString(cleaned[pos:])
			break
		}
		out.WriteString(cleaned[pos:start])
		pos = end + 1
	}
	return out.String()
}

func isInsideCSSString(s string, target int) bool {
	for i := 0; i < target && i < len(s); i++ {
		if s[i] == '"' || s[i] == '\'' {
			end := skipCSSQuotedString(s, i)
			if end >= target {
				return true
			}
			i = end
		}
	}
	return false
}

// ParsePageMarginBoxes extracts all @top-* and @bottom-* margin-box rules
// declared inside @page and @page :first blocks. Named page rules (e.g.
// @page landscape) and commented-out blocks are ignored.
func ParsePageMarginBoxes(cssText string) []PageMarginBoxRule {
	if !containsMarginBoxKeyword(cssText) {
		return nil
	}
	cleaned := stripCSSComments(cssText)
	var rules []PageMarginBoxRule
	pos := 0
	for pos < len(cleaned) {
		m := pageRuleStartRe.FindStringSubmatchIndex(cleaned[pos:])
		if m == nil {
			break
		}
		matchStart := pos + m[0]
		openBrace := pos + m[1] - 1
		if isInsideCSSString(cleaned, matchStart) {
			pos = openBrace + 1
			continue
		}
		prelude := strings.ToLower(strings.TrimSpace(cleaned[pos+m[2] : pos+m[3]]))
		closeBrace := findMatchingBrace(cleaned, openBrace)
		if closeBrace < 0 {
			break
		}
		if prelude == "" || prelude == "all" || prelude == ":first" {
			body := cleaned[openBrace+1 : closeBrace]
			rules = append(rules, parseMarginBoxesInPageBody(body, prelude == ":first")...)
		}
		pos = closeBrace + 1
	}
	return rules
}

func parseMarginBoxesInPageBody(body string, firstOnly bool) []PageMarginBoxRule {
	var out []PageMarginBoxRule
	pos := 0
	for pos < len(body) {
		m := marginBoxAtRe.FindStringSubmatchIndex(body[pos:])
		if m == nil {
			break
		}
		matchStart := pos + m[0]
		openBrace := pos + m[1] - 1
		if isInsideCSSString(body, matchStart) {
			pos = openBrace + 1
			continue
		}
		slot := PageMarginBox(strings.ToLower(body[pos+m[2] : pos+m[3]]))
		closeBrace := findMatchingBrace(body, openBrace)
		if closeBrace < 0 {
			break
		}
		decls := body[openBrace+1 : closeBrace]
		rule := parseMarginBoxDeclarations(slot, firstOnly, decls)
		if rule.ElementName != "" || len(rule.ContentTokens) > 0 || rule.ContentNone {
			out = append(out, rule)
		}
		pos = closeBrace + 1
	}
	return out
}

func parseMarginBoxDeclarations(slot PageMarginBox, firstOnly bool, decls string) PageMarginBoxRule {
	rule := PageMarginBoxRule{
		Slot:          slot,
		FirstPageOnly: firstOnly,
	}
	parts := splitDeclarations(decls)
	for _, wantImportant := range [...]bool{false, true} {
		for _, rawDecl := range parts {
			prop, rawVal, ok := strings.Cut(rawDecl, ":")
			if !ok {
				continue
			}
			val, isImportant := stripCSSImportantFlag(rawVal)
			if isImportant != wantImportant {
				continue
			}
			applyMarginBoxDeclaration(&rule, strings.ToLower(strings.TrimSpace(prop)), val)
		}
	}
	return rule
}

func stripCSSImportantFlag(raw string) (string, bool) {
	const importantSuffix = "!important"
	val := strings.TrimSpace(raw)
	if len(val) >= len(importantSuffix) && strings.EqualFold(val[len(val)-len(importantSuffix):], importantSuffix) {
		return strings.TrimSpace(val[:len(val)-len(importantSuffix)]), true
	}
	return val, false
}

func applyMarginBoxDeclaration(rule *PageMarginBoxRule, prop, val string) {
	if applyMarginBoxContentAndText(rule, prop, val) {
		return
	}
	applyMarginBoxSpacingAndBorder(rule, prop, val)
}

func applyMarginBoxContentAndText(rule *PageMarginBoxRule, prop, val string) bool {
	switch prop {
	case "content":
		applyMarginBoxContent(rule, val)
	case "font-family":
		rule.FontFace = val
	case "font-size":
		if v, ok := ParseLengthValue(val); ok && v > 0 {
			rule.FontSize = v
		}
	case cssPropFontWeight:
		rule.FontWeight = strings.ToLower(val)
	case "font-style":
		rule.FontStyle = strings.ToLower(val)
	case "color":
		rule.Color = val
	case "text-align":
		rule.TextAlign = strings.ToLower(val)
	default:
		return false
	}
	return true
}

func applyMarginBoxContent(rule *PageMarginBoxRule, val string) {
	if strings.EqualFold(val, "none") || strings.EqualFold(val, "normal") {
		rule.ContentNone = true
		rule.ElementName = ""
		rule.ContentTokens = nil
		return
	}
	rule.ContentNone = false
	if em := contentElementRe.FindStringSubmatch(val); len(em) == 2 {
		rule.ElementName = strings.ToLower(strings.TrimSpace(em[1]))
		rule.ContentTokens = nil
		return
	}
	rule.ElementName = ""
	rule.ContentTokens = parseMarginContentTokens(val)
}

func applyMarginBoxSpacingAndBorder(rule *PageMarginBoxRule, prop, val string) {
	switch prop {
	case "background-color":
		rule.BackgroundColor = val
	case "border-top":
		rule.BorderTop = val
	case "border-bottom":
		rule.BorderBottom = val
	case cssPropPadding:
		applyMarginBoxPaddingShorthand(rule, val)
	case "padding-top":
		assignMarginBoxPadding(val, &rule.PaddingTop)
	case "padding-right":
		assignMarginBoxPadding(val, &rule.PaddingRight)
	case "padding-bottom":
		assignMarginBoxPadding(val, &rule.PaddingBottom)
	case "padding-left":
		assignMarginBoxPadding(val, &rule.PaddingLeft)
	}
}

func assignMarginBoxPadding(raw string, dst *float64) {
	if v, ok := ParseLengthValue(raw); ok && v >= 0 {
		*dst = v
	}
}

func applyMarginBoxPaddingShorthand(rule *PageMarginBoxRule, raw string) {
	if top, right, bottom, left, ok := ParseBoxShorthand(raw); ok {
		rule.PaddingTop = top
		rule.PaddingRight = right
		rule.PaddingBottom = bottom
		rule.PaddingLeft = left
	}
}

func parseMarginContentTokens(raw string) []MarginContentToken {
	matches := contentTokenScanRe.FindAllStringSubmatch(raw, -1)
	if len(matches) == 0 {
		return nil
	}
	tokens := make([]MarginContentToken, 0, len(matches))
	for _, m := range matches {
		switch {
		case m[3] != "":
			style := strings.ToLower(strings.TrimSpace(m[4]))
			if strings.EqualFold(m[3], "pages") {
				tokens = append(tokens, MarginContentToken{Kind: MarginContentPagesCounter, Style: style})
			} else {
				tokens = append(tokens, MarginContentToken{Kind: MarginContentPageCounter, Style: style})
			}
		case m[1] != "" || strings.HasPrefix(m[0], `"`):
			tokens = append(tokens, MarginContentToken{Kind: MarginContentText, Text: unescapeCSSString(m[1])})
		case m[2] != "" || strings.HasPrefix(m[0], `'`):
			tokens = append(tokens, MarginContentToken{Kind: MarginContentText, Text: unescapeCSSString(m[2])})
		}
	}
	return tokens
}

func splitDeclarations(decls string) []string {
	var out []string
	start := 0
	for i := 0; i < len(decls); i++ {
		switch decls[i] {
		case '"', '\'':
			i = skipCSSQuotedString(decls, i)
		case ';':
			if s := strings.TrimSpace(decls[start:i]); s != "" {
				out = append(out, s)
			}
			start = i + 1
		}
	}
	if s := strings.TrimSpace(decls[start:]); s != "" {
		out = append(out, s)
	}
	return out
}

func findMatchingBrace(s string, openIdx int) int {
	if openIdx < 0 || openIdx >= len(s) || s[openIdx] != '{' {
		return -1
	}
	depth := 0
	for i := openIdx; i < len(s); i++ {
		switch s[i] {
		case '"', '\'':
			i = skipCSSQuotedString(s, i)
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
