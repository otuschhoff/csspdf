package templating

import (
	"fmt"
	"strings"

	css "github.com/aymerick/douceur/css"
)

const UnsupportedCSSPropertyCode = "CSS001"

type CSSSupportDiagnostic struct {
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
		"display",
		"fill",
		"font-family",
		"font-size",
		"font-style",
		"font-weight",
		"gap",
		"height",
		"justify-content",
		"left",
		"letter-spacing",
		"line-height",
		"margin",
		"margin-bottom",
		"margin-left",
		"margin-right",
		"margin-top",
		"max-height",
		"max-width",
		"padding",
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
	strippedCSS := stripPageMarginBoxes(cssText)
	sheet, err := parseCSSStylesheet(strippedCSS)
	if err != nil {
		return nil, fmt.Errorf("css parse: %w", err)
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
		selector := strings.Join(rule.Selectors, ", ")
		for _, declaration := range rule.Declarations {
			property := strings.ToLower(strings.TrimSpace(declaration.Property))
			if property == "display" {
				if !isSupportedDisplayValue(declaration.Value) {
					diagnostics = append(diagnostics, CSSSupportDiagnostic{Code: UnsupportedCSSPropertyCode, Property: property, Selector: selector})
				}
				continue
			}
			_, mapped := lookupCSSAttributeMapping(property)
			if !mapped && property != "font-weight" {
				diagnostics = append(diagnostics, CSSSupportDiagnostic{Code: UnsupportedCSSPropertyCode, Property: property, Selector: selector})
			}
		}
	}
	return diagnostics, nil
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
	case "size", "margin", "margin-top", "margin-right", "margin-bottom", "margin-left":
		return true
	default:
		return false
	}
}
