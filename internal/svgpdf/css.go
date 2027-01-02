package svgpdf

import (
	"fmt"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/aymerick/douceur/css"
	"github.com/aymerick/douceur/parser"
	"github.com/gorilla/css/scanner"
	"golang.org/x/net/html"
)

// applyEmbeddedStylesheets extracts all <style> elements inside svgRoot,
// parses their CSS rules, and applies matching declarations to the converted
// svgpdf.Node map. Declarations are stored in Node.CSSMap so precedence is:
// inline style="..." > <style> CSS rules > presentation attributes.
func applyEmbeddedStylesheets(svgRoot *html.Node, nodeMap map[*html.Node]*Node, maxBytes int64) error {
	var cssBuf strings.Builder
	if err := collectSVGStyleText(svgRoot, &cssBuf, maxBytes); err != nil {
		return err
	}
	cssText := strings.TrimSpace(cssBuf.String())
	if cssText == "" {
		return nil
	}
	// Douceur can loop indefinitely on a stray semicolon in a qualified-rule
	// prelude; reject malformed preludes before invoking parser.Parse.
	if !hasValidSVGStylePreludes(cssText) {
		return nil
	}
	sheet, err := parser.Parse(cssText)
	if err != nil || sheet == nil {
		return nil //nolint:nilerr // malformed embedded SVG <style> CSS is ignored without aborting rendering
	}
	for _, rule := range sheet.Rules {
		if len(rule.Selectors) == 0 || len(rule.Declarations) == 0 {
			continue
		}
		applyRuleToSVG(svgRoot, nodeMap, rule.Selectors, rule.Declarations)
	}
	return nil
}

func hasValidSVGStylePreludes(text string) bool {
	scan := scanner.New(text)
	var rule *css.Rule
	inDecls := false
	for {
		tok := scan.Next()
		if tok.Type == scanner.TokenEOF {
			return true
		}
		if tok.Type == scanner.TokenError {
			return false
		}
		if isIgnoredCSSToken(tok) {
			continue
		}
		var ok bool
		rule, inDecls, ok = stepSVGStylePrelude(rule, inDecls, tok)
		if !ok {
			return false
		}
	}
}

func isIgnoredCSSToken(tok *scanner.Token) bool {
	t := tok.Type
	return t == scanner.TokenBOM || t == scanner.TokenS || t == scanner.TokenComment || t == scanner.TokenCDO || t == scanner.TokenCDC
}

func stepSVGStylePrelude(rule *css.Rule, inDecls bool, tok *scanner.Token) (*css.Rule, bool, bool) {
	if inDecls {
		return rule, tok.Type != scanner.TokenChar || tok.Value != "}", true
	}
	if tok.Type == scanner.TokenChar {
		if nextRule, nextInDecls, handled, ok := stepSVGStyleDelimiter(rule, tok.Value); handled {
			return nextRule, nextInDecls, ok
		}
	}
	if rule == nil {
		rule = css.NewRule(css.QualifiedRule)
		if tok.Type == scanner.TokenAtKeyword {
			rule.Kind = css.AtRule
			rule.Name = tok.Value
		}
	}
	return rule, false, true
}

func stepSVGStyleDelimiter(rule *css.Rule, ch string) (*css.Rule, bool, bool, bool) {
	switch ch {
	case ";":
		if rule == nil || rule.Kind != css.AtRule {
			return nil, false, true, false
		}
		return nil, false, true, true
	case "{":
		return nil, rule != nil && !rule.EmbedsRules(), true, true
	case "}":
		return rule, false, true, true
	default:
		return rule, false, false, true
	}
}

func collectSVGStyleText(n *html.Node, buf *strings.Builder, maxBytes int64) error {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && strings.EqualFold(n.Data, "style") {
		return appendStyleNodeText(n, buf, maxBytes)
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if err := collectSVGStyleText(c, buf, maxBytes); err != nil {
			return err
		}
	}
	return nil
}

func appendStyleNodeText(n *html.Node, buf *strings.Builder, maxBytes int64) error {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.TextNode {
			continue
		}
		data := unwrapSVGStyleCDATA(c.Data)
		if maxBytes > 0 && int64(buf.Len()+len(data)+1) > maxBytes {
			return fmt.Errorf("svg <style> bytes limit exceeded: limit=%d", maxBytes)
		}
		buf.WriteString(data)
		buf.WriteByte('\n')
	}
	return nil
}

func unwrapSVGStyleCDATA(raw string) string {
	const cdataPrefix = "<![CDATA["
	const cdataSuffix = "]]>"
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, cdataPrefix) && strings.HasSuffix(trimmed, cdataSuffix) {
		return trimmed[len(cdataPrefix) : len(trimmed)-len(cdataSuffix)]
	}
	return raw
}

type normalizedSVGDecl struct {
	prop      string
	val       string
	important bool
}

func compileSVGDeclarations(decls []*css.Declaration) []normalizedSVGDecl {
	out := make([]normalizedSVGDecl, 0, len(decls))
	for _, d := range decls {
		if d == nil {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(d.Property))
		val, inlineImp := stripImportantCSSValue(d.Value)
		if prop != "" && val != "" {
			out = append(out, normalizedSVGDecl{prop: prop, val: val, important: d.Important || inlineImp})
		}
	}
	return out
}

func applyRuleToSVG(svgRoot *html.Node, nodeMap map[*html.Node]*Node, selectors []string, decls []*css.Declaration) {
	compiled := compileSVGDeclarations(decls)
	if len(compiled) == 0 {
		return
	}
	for _, selectorText := range selectors {
		sel, err := cascadia.ParseGroup(selectorText)
		if err != nil {
			continue
		}
		for _, matched := range cascadia.QueryAll(svgRoot, sel) {
			target, ok := nodeMap[matched]
			if !ok {
				continue
			}
			applyCompiledSVGDecls(target, compiled)
		}
	}
}

func applyCompiledSVGDecls(target *Node, compiled []normalizedSVGDecl) {
	for _, d := range compiled {
		if !d.important {
			if target.CSSMap == nil {
				target.CSSMap = make(map[string]string, len(compiled))
			}
			target.CSSMap[d.prop] = d.val
			continue
		}
		// Inline style="... !important" was parsed into ImportantMap before <style> rules;
		// only write stylesheet !important when inline style did not already mark it !important.
		if _, inlineHasImp := target.ImportantMap[d.prop]; inlineHasImp && hasInlineDeclKey(target.Attrs["style"], d.prop) {
			continue
		}
		if target.ImportantMap == nil {
			target.ImportantMap = make(map[string]string, 2)
		}
		target.ImportantMap[d.prop] = d.val
	}
}

func hasInlineDeclKey(rawStyle, wantProp string) bool {
	for decl := range strings.SplitSeq(rawStyle, ";") {
		k, rawVal, ok := strings.Cut(decl, ":")
		if !ok {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(k), wantProp) {
			_, isImp := stripImportantCSSValue(rawVal)
			if isImp {
				return true
			}
		}
	}
	return false
}
