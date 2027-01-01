package templating

import (
	"fmt"
	"strings"

	"github.com/andybalholm/cascadia"
	css "github.com/aymerick/douceur/css"
	"golang.org/x/net/html"
)

// PreparedStylesheet holds pre-compiled CSS selectors and declarations for
// repeated application across HTML fragments.
type PreparedStylesheet struct {
	rules []preparedCSSRule
}

type preparedCSSRule struct {
	selector     cascadia.SelectorGroup
	declarations []*css.Declaration
}

// ParseStyledFragment parses cssText and applies matching rules to htmlStr.
func ParseStyledFragment(htmlStr, cssText string) (*html.Node, error) {
	stylesheet, err := PrepareStylesheet(cssText)
	if err != nil {
		return nil, err
	}
	return ParsePreparedStyledFragment(htmlStr, stylesheet)
}

// PrepareStylesheet compiles CSS selectors once for repeated fragment styling.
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

// ParsePreparedStyledFragment parses an HTML fragment and applies stylesheet.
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

// ApplyPreparedStylesheet applies pre-compiled CSS rules onto root without
// overwriting attributes explicitly declared inline in HTML.
func ApplyPreparedStylesheet(root *html.Node, stylesheet *PreparedStylesheet) error {
	if root == nil || stylesheet == nil || len(stylesheet.rules) == 0 {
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

// ApplyCSSDeclaration maps a single CSS declaration to an HTML attribute on
// node unless inlineAttrs already declares that attribute.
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

// CSSDeclarationToAttr translates a supported CSS declaration into its
// normalized internal DOM attribute key and value.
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
