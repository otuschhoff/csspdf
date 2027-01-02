package templating

import (
	"fmt"
	"strings"

	css "github.com/aymerick/douceur/css"
)

const UnsupportedCSSPropertyCode = "CSS001"

const (
	cssPropDisplay      = "display"
	cssPropFontWeight   = "font-weight"
	cssPropPadding      = "padding"
	cssPropMargin       = "margin"
	cssPropMarginTop    = "margin-top"
	cssPropMarginRight  = "margin-right"
	cssPropMarginBottom = "margin-bottom"
	cssPropMarginLeft   = "margin-left"
)

// CSSSupportDiagnostic reports an unsupported CSS property encountered during
// static stylesheet analysis. It implements error for diagnostic formatting.
type CSSSupportDiagnostic struct { //nolint:errname // exported public API diagnostic value type; renaming would break compatibility
	Code     string
	Property string
	Selector string
}

func (d CSSSupportDiagnostic) Error() string {
	return fmt.Sprintf("%s unsupported CSS property %q is ignored for selector %q", d.Code, d.Property, d.Selector)
}

func SupportedCSSProperties() []string {
	return []string{
		"align-items",
		"background-color",
		"border",
		"border-bottom",
		"border-collapse",
		"border-color",
		"border-left",
		"border-radius",
		"border-right",
		"border-spacing",
		"border-style",
		"border-top",
		"border-width",
		"bottom",
		"break-after",
		"break-before",
		"break-inside",
		"color",
		cssPropDisplay,
		"fill",
		"font-family",
		"font-size",
		"font-style",
		cssPropFontWeight,
		"gap",
		"height",
		"justify-content",
		"left",
		"letter-spacing",
		"line-height",
		cssPropMargin,
		cssPropMarginBottom,
		cssPropMarginLeft,
		cssPropMarginRight,
		cssPropMarginTop,
		"max-height",
		"max-width",
		cssPropPadding,
		"padding-bottom",
		"padding-left",
		"padding-right",
		"padding-top",
		"position",
		"right",
		"row-height-min",
		"table-layout",
		"text-align",
		"text-decoration",
		"text-transform",
		"top",
		"vertical-align",
		"white-space",
		"width",
	}
}

func isSupportedDisplayValue(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "block", "inline", "inline-block", "flex", "none":
		return true
	default:
		return false
	}
}

func AnalyzeCSSSupport(cssText string) ([]CSSSupportDiagnostic, error) {
	if strings.TrimSpace(cssText) == "" {
		return nil, nil
	}
	sheet, err := parseCSSStylesheet(cssText)
	if err != nil {
		return nil, fmt.Errorf("css parse: %w", err)
	}
	return analyzeSheetSupport(sheet), nil
}

func analyzeSheetSupport(sheet *css.Stylesheet) []CSSSupportDiagnostic {
	if sheet == nil {
		return nil
	}
	var diagnostics []CSSSupportDiagnostic
	for _, rule := range sheet.Rules {
		if rule == nil {
			continue
		}
		if rule.Kind == css.AtRule && strings.EqualFold(strings.TrimSpace(rule.Name), "@page") {
			diagnostics = append(diagnostics, analyzePageRuleDeclarations(rule)...)
			continue
		}
		diagnostics = append(diagnostics, analyzeQualifiedRuleDeclarations(rule)...)
	}
	return diagnostics
}

func analyzeQualifiedRuleDeclarations(rule *css.Rule) []CSSSupportDiagnostic {
	selector := strings.Join(rule.Selectors, ", ")
	var diagnostics []CSSSupportDiagnostic
	for _, declaration := range rule.Declarations {
		if declaration == nil {
			continue
		}
		property := strings.ToLower(strings.TrimSpace(declaration.Property))
		if property == cssPropDisplay {
			if !isSupportedDisplayValue(declaration.Value) {
				diagnostics = append(diagnostics, CSSSupportDiagnostic{Code: UnsupportedCSSPropertyCode, Property: property, Selector: selector})
			}
			continue
		}
		if _, mapped := lookupCSSAttributeMapping(property); !mapped && property != cssPropFontWeight {
			diagnostics = append(diagnostics, CSSSupportDiagnostic{Code: UnsupportedCSSPropertyCode, Property: property, Selector: selector})
		}
	}
	return diagnostics
}

func analyzePageRuleDeclarations(rule *css.Rule) []CSSSupportDiagnostic {
	selector := "@page"
	if prelude := strings.TrimSpace(rule.Prelude); prelude != "" {
		selector += " " + prelude
	}
	var diagnostics []CSSSupportDiagnostic
	for _, declaration := range rule.Declarations {
		if declaration == nil {
			continue
		}
		property := strings.ToLower(strings.TrimSpace(declaration.Property))
		if !isSupportedPageCSSProperty(property) {
			diagnostics = append(diagnostics, CSSSupportDiagnostic{
				Code:     UnsupportedCSSPropertyCode,
				Property: property,
				Selector: selector,
			})
		}
	}
	return diagnostics
}

func isSupportedPageCSSProperty(property string) bool {
	switch property {
	case "size", cssPropMargin, cssPropMarginTop, cssPropMarginRight, cssPropMarginBottom, cssPropMarginLeft:
		return true
	default:
		return false
	}
}
