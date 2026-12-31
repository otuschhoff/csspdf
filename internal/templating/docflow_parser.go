package templating

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/andybalholm/cascadia"
	css "github.com/aymerick/douceur/css"
	"golang.org/x/net/html"
)

func ParseStyledFragment(htmlStr, cssText string) (*html.Node, error) {
	stylesheet, err := PrepareStylesheet(cssText)
	if err != nil {
		return nil, err
	}
	return ParsePreparedStyledFragment(htmlStr, stylesheet)
}

type PreparedStylesheet struct {
	rules []preparedCSSRule
}

type preparedCSSRule struct {
	selector     cascadia.SelectorGroup
	declarations []*css.Declaration
}

func PrepareStylesheet(cssText string) (*PreparedStylesheet, error) {
	prepared := &PreparedStylesheet{}
	if strings.TrimSpace(cssText) == "" {
		return prepared, nil
	}
	sheet, err := parseCSSStylesheet(cssText)
	if err != nil {
		return nil, fmt.Errorf("css parse: %w", err)
	}
	for _, rule := range sheet.Rules {
		if len(rule.Selectors) == 0 || len(rule.Declarations) == 0 {
			continue
		}
		for _, selectorText := range rule.Selectors {
			selector, err := cascadia.ParseGroup(selectorText)
			if err != nil {
				return nil, fmt.Errorf("css selector parse %q: %w", selectorText, err)
			}
			prepared.rules = append(prepared.rules, preparedCSSRule{selector: selector, declarations: rule.Declarations})
		}
	}
	return prepared, nil
}

func ParsePreparedStyledFragment(htmlStr string, stylesheet *PreparedStylesheet) (*html.Node, error) {
	doc, err := html.Parse(strings.NewReader("<html><body>" + htmlStr + "</body></html>"))
	if err != nil {
		return nil, fmt.Errorf("html parse: %w", err)
	}
	if err := ApplyPreparedStylesheet(doc, stylesheet); err != nil {
		return nil, err
	}
	return doc, nil
}

func ApplyPreparedStylesheet(root *html.Node, stylesheet *PreparedStylesheet) error {
	if stylesheet == nil || len(stylesheet.rules) == 0 {
		return nil
	}
	inlineAttrs := CaptureAttrNames(root)
	for _, rule := range stylesheet.rules {
		for _, node := range cascadia.QueryAll(root, rule.selector) {
			if node.Type != html.ElementNode {
				continue
			}
			for _, declaration := range rule.declarations {
				ApplyCSSDeclaration(node, declaration, inlineAttrs[node])
			}
		}
	}

	return nil
}

func CaptureAttrNames(root *html.Node) map[*html.Node]map[string]struct{} {
	attrs := make(map[*html.Node]map[string]struct{})
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n == nil {
			return
		}
		if n.Type == html.ElementNode {
			names := make(map[string]struct{}, len(n.Attr))
			for _, attr := range n.Attr {
				names[attr.Key] = struct{}{}
			}
			attrs[n] = names
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return attrs
}

func ApplyCSSDeclaration(node *html.Node, decl *css.Declaration, inlineAttrs map[string]struct{}) {
	if node == nil || decl == nil {
		return
	}

	attrName, attrValue, ok := CSSDeclarationToAttr(decl)
	if !ok {
		return
	}
	if _, exists := inlineAttrs[attrName]; exists {
		return
	}
	SetOrReplaceAttr(node, attrName, attrValue)
}

func CSSDeclarationToAttr(decl *css.Declaration) (string, string, bool) {
	property := strings.ToLower(strings.TrimSpace(decl.Property))
	value := strings.TrimSpace(decl.Value)
	if property == cssPropDisplay {
		if isSupportedDisplayValue(value) {
			return cssPropDisplay, strings.ToLower(value), true
		}
		return "", "", false
	}
	if mapping, ok := lookupCSSAttributeMapping(property); ok {
		if mapping.lowercase {
			value = strings.ToLower(value)
		}
		return mapping.attribute, value, true
	}
	if property == cssPropFontWeight {
		switch strings.ToLower(value) {
		case "bold", "700":
			return cssPropFontWeight, "bold", true
		case "normal", "400":
			return cssPropFontWeight, "normal", true
		}
	}
	return "", "", false
}

type cssAttributeMapping struct {
	attribute string
	lowercase bool
}

func lookupCSSAttributeMapping(property string) (cssAttributeMapping, bool) {
	switch property {
	case "text-align":
		return cssAttributeMapping{attribute: "align", lowercase: true}, true
	case "position", "break-before", "break-after", "break-inside", "white-space",
		"table-layout", "vertical-align", "border-collapse", "text-decoration",
		"text-transform", "justify-content", "align-items":
		return cssAttributeMapping{attribute: property, lowercase: true}, true
	case "top", "right", "bottom", "left", "width", "height", "max-width", "max-height", "fill",
		"border", "border-width", "border-style", "border-color", "border-spacing",
		"border-top", "border-right", "border-bottom", "border-left", "border-radius",
		"padding", "padding-top", "padding-right", "padding-bottom", "padding-left",
		"font-size", "font-style", "line-height", "letter-spacing", "background-color",
		cssPropMargin, cssPropMarginTop, cssPropMarginRight, cssPropMarginBottom, cssPropMarginLeft,
		"gap", "row-height-min":
		return cssAttributeMapping{attribute: property}, true
	case "font-family":
		return cssAttributeMapping{attribute: "font-face"}, true
	case "color":
		return cssAttributeMapping{attribute: "font-color"}, true
	default:
		return cssAttributeMapping{}, false
	}
}

func SetOrReplaceAttr(node *html.Node, key, value string) {
	if node == nil {
		return
	}
	for idx := range node.Attr {
		if node.Attr[idx].Key == key {
			node.Attr[idx].Val = value
			return
		}
	}
	node.Attr = append(node.Attr, html.Attribute{Key: key, Val: value})
}

func FindFirst(n *html.Node, tag string) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := FindFirst(c, tag); found != nil {
			return found
		}
	}
	return nil
}

func FindFirstByID(n *html.Node, tag, id string) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && n.Data == tag && AttrVal(n, "id") == id {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := FindFirstByID(c, tag, id); found != nil {
			return found
		}
	}
	return nil
}

func AttrVal(n *html.Node, key string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func ElemChildren(n *html.Node) []*html.Node {
	if n == nil {
		return nil
	}
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			out = append(out, c)
		}
	}
	return out
}

func CollectText(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return strings.TrimSpace(b.String())
}

func NormaliseInlineTextNode(raw string) string {
	replaced := strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(raw)
	hasLeading := strings.HasPrefix(replaced, " ")
	hasTrailing := strings.HasSuffix(replaced, " ")
	parts := strings.Fields(replaced)
	if len(parts) == 0 {
		return ""
	}
	text := strings.Join(parts, " ")
	if hasLeading {
		text = " " + text
	}
	if hasTrailing {
		text += " "
	}
	return text
}

const (
	pointsPerInch = 72.0
	cmPerInch     = 2.54
	mmPerInch     = 25.4
)

// ParseLengthValue parses a CSS length into PDF points. Unitless numbers and
// px map 1:1 to points for historical compatibility; pt, in, cm, and mm are
// converted using CSS Values & Units Level 3 physical ratios (1in = 72pt).
// Non-finite values (NaN, ±Inf) are rejected.
func ParseLengthValue(raw string) (float64, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	scale := 1.0
	switch {
	case strings.HasSuffix(v, "pt"):
		v = strings.TrimSuffix(v, "pt")
	case strings.HasSuffix(v, "px"):
		v = strings.TrimSuffix(v, "px")
	case strings.HasSuffix(v, "in"):
		v = strings.TrimSuffix(v, "in")
		scale = pointsPerInch
	case strings.HasSuffix(v, "cm"):
		v = strings.TrimSuffix(v, "cm")
		scale = pointsPerInch / cmPerInch
	case strings.HasSuffix(v, "mm"):
		v = strings.TrimSuffix(v, "mm")
		scale = pointsPerInch / mmPerInch
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f * scale, true
}

func ParseBorderShorthand(value string) (float64, string, string) {
	var width float64
	var style, color string
	for part := range strings.FieldsSeq(strings.ToLower(strings.TrimSpace(value))) {
		switch part {
		case "none", "solid", "dashed", "dotted", "double":
			style = part
		default:
			if f, ok := ParseLengthValue(part); ok {
				width = f
				continue
			}
			color = part
		}
	}
	return width, style, color
}
