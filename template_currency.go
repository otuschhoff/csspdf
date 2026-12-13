package csspdf

import (
	htmltmpl "html/template"
	"strings"

	"github.com/otuschhoff/csspdf/internal/format"
)

func currencyTemplateFuncs(currency format.CurrencyMeta) htmltmpl.FuncMap {
	return htmltmpl.FuncMap{
		"currency": func(attribute ...string) string {
			if len(attribute) == 0 {
				return currency.Code
			}
			switch strings.ToLower(strings.TrimSpace(attribute[0])) {
			case "", "code", "iso", "iso4217", "currency", "id":
				return currency.Code
			case "symbol", "sign", "glyph":
				return currency.Symbol
			case "name", "label", "display", "pretty":
				return currency.Name
			default:
				return currency.Code
			}
		},
		"currencyCode":   func() string { return currency.Code },
		"currencySymbol": func() string { return currency.Symbol },
		"currencyName":   func() string { return currency.Name },
	}
}

func resolveCurrencyMeta(code string) format.CurrencyMeta {
	resolvedCode := strings.ToUpper(strings.TrimSpace(code))
	if resolvedCode == "" {
		resolvedCode = DefaultCurrencyCode
	}
	if meta, ok := format.LookupCurrencyMeta(resolvedCode); ok {
		return meta
	}
	return format.CurrencyMeta{Code: resolvedCode, Symbol: resolvedCode, Name: resolvedCode}
}
