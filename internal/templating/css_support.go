package templating

import (
	"fmt"
	"strings"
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
		"border-color",
		"border-style",
		"border-width",
		"bottom",
		"break-after",
		"break-before",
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
