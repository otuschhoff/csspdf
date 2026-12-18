package svgpdf

import (
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/aymerick/douceur/css"
	"github.com/aymerick/douceur/parser"
	"golang.org/x/net/html"
)

// applyEmbeddedStylesheets extracts all <style> elements inside svgRoot,
// parses their CSS rules, and applies matching declarations to the converted
// svgpdf.Node map. Declarations are stored in Node.CSSMap so precedence is:
// inline style="..." > <style> CSS rules > presentation attributes.
func applyEmbeddedStylesheets(svgRoot *html.Node, nodeMap map[*html.Node]*Node) {
	var cssBuf strings.Builder
	collectSVGStyleText(svgRoot, &cssBuf)
	cssText := strings.TrimSpace(cssBuf.String())
	if cssText == "" {
		return
	}
	sheet, err := parser.Parse(cssText)
	if err != nil || sheet == nil {
		return
	}
	for _, rule := range sheet.Rules {
		if len(rule.Selectors) == 0 || len(rule.Declarations) == 0 {
			continue
		}
		applyRuleToSVG(svgRoot, nodeMap, rule.Selectors, rule.Declarations)
	}
}

func collectSVGStyleText(n *html.Node, buf *strings.Builder) {
	if n == nil {
		return
	}
	if n.Type == html.ElementNode && strings.EqualFold(n.Data, "style") {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.TextNode {
				buf.WriteString(c.Data)
				buf.WriteByte('\n')
			}
		}
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		collectSVGStyleText(c, buf)
	}
}

func applyRuleToSVG(svgRoot *html.Node, nodeMap map[*html.Node]*Node, selectors []string, decls []*css.Declaration) {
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
			applyDeclsToNode(target, decls)
		}
	}
}

func applyDeclsToNode(target *Node, decls []*css.Declaration) {
	if target.CSSMap == nil {
		target.CSSMap = make(map[string]string, len(decls))
	}
	for _, d := range decls {
		if d == nil {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(d.Property))
		val := strings.TrimSpace(d.Value)
		if prop != "" && val != "" {
			target.CSSMap[prop] = val
		}
	}
}
