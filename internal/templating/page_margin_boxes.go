package templating

import (
	"regexp"
	"strconv"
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
	Kind MarginContentKind
	Text string
}

// PageMarginBoxRule holds a parsed @top-* or @bottom-* margin-box rule from @page.
type PageMarginBoxRule struct {
	Slot          PageMarginBox
	FirstPageOnly bool
	ElementName   string
	ContentTokens []MarginContentToken
	FontFace      string
	FontSize      float64
	FontStyle     string
	FontWeight    string
	Color         string
	TextAlign     string
	BorderTop     string
	BorderBottom  string
	PaddingTop    float64
	PaddingBottom float64
}

// EvaluateContent renders the margin-box text content for a given page and total pages.
func (r PageMarginBoxRule) EvaluateContent(page, total int) string {
	if len(r.ContentTokens) == 0 {
		return ""
	}
	var b strings.Builder
	for _, tok := range r.ContentTokens {
		switch tok.Kind {
		case MarginContentText:
			b.WriteString(tok.Text)
		case MarginContentPageCounter:
			b.WriteString(strconv.Itoa(page))
		case MarginContentPagesCounter:
			b.WriteString(strconv.Itoa(total))
		}
	}
	return b.String()
}

var (
	marginBoxAtRe      = regexp.MustCompile(`(?i)@(top-left|top-center|top-right|bottom-left|bottom-center|bottom-right)\s*\{`)
	pageRuleStartRe    = regexp.MustCompile(`(?i)@page\b([^{]*)\{`)
	contentElementRe   = regexp.MustCompile(`(?i)^element\(\s*([a-z0-9_-]+)\s*\)$`)
	contentTokenScanRe = regexp.MustCompile(`(?i)"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'|counter\(\s*(page|pages)\s*\)`)
)

// stripPageMarginBoxes removes nested @top-* / @bottom-* blocks from @page rules
// so Douceur can parse the remaining standard @page declarations cleanly.
func stripPageMarginBoxes(cssText string) string {
	if !strings.Contains(strings.ToLower(cssText), "@top-") && !strings.Contains(strings.ToLower(cssText), "@bottom-") {
		return cssText
	}
	var out strings.Builder
	out.Grow(len(cssText))
	pos := 0
	for pos < len(cssText) {
		loc := marginBoxAtRe.FindStringIndex(cssText[pos:])
		if loc == nil {
			out.WriteString(cssText[pos:])
			break
		}
		start := pos + loc[0]
		openBrace := pos + loc[1] - 1
		end := findMatchingBrace(cssText, openBrace)
		if end < 0 {
			out.WriteString(cssText[pos:])
			break
		}
		out.WriteString(cssText[pos:start])
		pos = end + 1
	}
	return out.String()
}

// ParsePageMarginBoxes extracts all @top-* and @bottom-* margin-box rules
// declared inside @page and @page :first blocks.
func ParsePageMarginBoxes(cssText string) []PageMarginBoxRule {
	if strings.TrimSpace(cssText) == "" {
		return nil
	}
	var rules []PageMarginBoxRule
	pos := 0
	for pos < len(cssText) {
		m := pageRuleStartRe.FindStringSubmatchIndex(cssText[pos:])
		if m == nil {
			break
		}
		prelude := strings.ToLower(strings.TrimSpace(cssText[pos+m[2] : pos+m[3]]))
		openBrace := pos + m[1] - 1
		closeBrace := findMatchingBrace(cssText, openBrace)
		if closeBrace < 0 {
			break
		}
		body := cssText[openBrace+1 : closeBrace]
		firstOnly := prelude == ":first"
		rules = append(rules, parseMarginBoxesInPageBody(body, firstOnly)...)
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
		slot := PageMarginBox(strings.ToLower(body[pos+m[2] : pos+m[3]]))
		openBrace := pos + m[1] - 1
		closeBrace := findMatchingBrace(body, openBrace)
		if closeBrace < 0 {
			break
		}
		decls := body[openBrace+1 : closeBrace]
		rule := parseMarginBoxDeclarations(slot, firstOnly, decls)
		if rule.ElementName != "" || len(rule.ContentTokens) > 0 {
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
	for _, rawDecl := range splitDeclarations(decls) {
		prop, val, ok := strings.Cut(rawDecl, ":")
		if !ok {
			continue
		}
		prop = strings.ToLower(strings.TrimSpace(prop))
		val = strings.TrimSpace(val)
		switch prop {
		case "content":
			if em := contentElementRe.FindStringSubmatch(val); len(em) == 2 {
				rule.ElementName = strings.ToLower(strings.TrimSpace(em[1]))
			} else {
				rule.ContentTokens = parseMarginContentTokens(val)
			}
		case "font-family":
			rule.FontFace = val
		case "font-size":
			if v, ok := ParseLengthValue(val); ok && v > 0 {
				rule.FontSize = v
			}
		case "font-weight":
			rule.FontWeight = strings.ToLower(val)
		case "font-style":
			rule.FontStyle = strings.ToLower(val)
		case "color":
			rule.Color = val
		case "text-align":
			rule.TextAlign = strings.ToLower(val)
		case "border-top":
			rule.BorderTop = val
		case "border-bottom":
			rule.BorderBottom = val
		case "padding-top":
			if v, ok := ParseLengthValue(val); ok && v >= 0 {
				rule.PaddingTop = v
			}
		case "padding-bottom":
			if v, ok := ParseLengthValue(val); ok && v >= 0 {
				rule.PaddingBottom = v
			}
		}
	}
	return rule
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
			if strings.EqualFold(m[3], "pages") {
				tokens = append(tokens, MarginContentToken{Kind: MarginContentPagesCounter})
			} else {
				tokens = append(tokens, MarginContentToken{Kind: MarginContentPageCounter})
			}
		case m[1] != "" || strings.HasPrefix(m[0], `"`):
			tokens = append(tokens, MarginContentToken{Kind: MarginContentText, Text: unescapeCSSString(m[1])})
		case m[2] != "" || strings.HasPrefix(m[0], `'`):
			tokens = append(tokens, MarginContentToken{Kind: MarginContentText, Text: unescapeCSSString(m[2])})
		}
	}
	return tokens
}

func unescapeCSSString(s string) string {
	s = strings.ReplaceAll(s, `\"`, `"`)
	s = strings.ReplaceAll(s, `\'`, `'`)
	s = strings.ReplaceAll(s, `\\`, `\`)
	return s
}

func splitDeclarations(decls string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	for i := 0; i < len(decls); i++ {
		ch := decls[i]
		if quote != 0 {
			cur.WriteByte(ch)
			if ch == '\\' && i+1 < len(decls) {
				i++
				cur.WriteByte(decls[i])
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			cur.WriteByte(ch)
			continue
		}
		if ch == ';' {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func findMatchingBrace(s string, openIdx int) int {
	if openIdx < 0 || openIdx >= len(s) || s[openIdx] != '{' {
		return -1
	}
	depth := 0
	var quote byte
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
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
