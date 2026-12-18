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
		"background-color",
		"border",
		"border-bottom",
		"border-color",
		"border-left",
		"border-radius",
		"border-right",
		"border-style",
		"border-top",
		"border-width",
		"bottom",
		"break-after",
		"break-before",
		"break-inside",
		"color",
		"fill",
		"font-family",
		"font-size",
		"font-style",
		"font-weight",
		"height",
		"left",
		"margin-bottom",
		"margin-top",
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
		"top",
		"vertical-align",
		"white-space",
		"width",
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
