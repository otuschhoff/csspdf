package csspdf

import (
	"fmt"

	templateload "github.com/otuschhoff/csspdf/internal/templating"
)

// UnsupportedCSSPropertyCode is the diagnostic code for ignored CSS properties.
const UnsupportedCSSPropertyCode = templateload.UnsupportedCSSPropertyCode

// CSSSupportDiagnostic describes a syntactically valid CSS declaration that
// the renderer intentionally ignores.
// CSSSupportDiagnostic reports an unsupported CSS property encountered during
// static stylesheet analysis.
type CSSSupportDiagnostic = templateload.CSSSupportDiagnostic //nolint:errname // exported public API alias; renaming would break compatibility

// SupportedCSSProperties returns the stable mapped CSS property set.
func SupportedCSSProperties() []string {
	return templateload.SupportedCSSProperties()
}

// AnalyzeCSSSupport reports syntactically valid declarations outside the
// renderer's supported CSS subset.
func AnalyzeCSSSupport(cssText string) ([]CSSSupportDiagnostic, error) {
	diagnostics, err := templateload.AnalyzeCSSSupport(cssText)
	if err != nil {
		return nil, fmt.Errorf("analyze CSS support: %w", err)
	}
	return diagnostics, nil
}
