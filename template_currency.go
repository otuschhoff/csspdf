package csspdf

import (
	htmltmpl "html/template"
	"strings"
)

type currencyMeta struct {
	Code   string
	Symbol string
	Name   string
}

func lookupCurrencyMeta(code string) (currencyMeta, bool) {
	switch code {
	case "AUD":
		return currencyMeta{Code: "AUD", Symbol: "$", Name: "Australian Dollar"}, true
	case "CAD":
		return currencyMeta{Code: "CAD", Symbol: "$", Name: "Canadian Dollar"}, true
	case "CHF":
		return currencyMeta{Code: "CHF", Symbol: "CHF", Name: "Swiss Franc"}, true
	case "CNY":
		return currencyMeta{Code: "CNY", Symbol: "\u00a5", Name: "Chinese Yuan"}, true
	case "EUR":
		return currencyMeta{Code: "EUR", Symbol: "\u20ac", Name: "Euro"}, true
	case "GBP":
		return currencyMeta{Code: "GBP", Symbol: "\u00a3", Name: "British Pound"}, true
	case "JPY":
		return currencyMeta{Code: "JPY", Symbol: "\u00a5", Name: "Japanese Yen"}, true
	case "NOK":
		return currencyMeta{Code: "NOK", Symbol: "kr", Name: "Norwegian Krone"}, true
	case "SEK":
		return currencyMeta{Code: "SEK", Symbol: "kr", Name: "Swedish Krona"}, true
	case "USD":
		return currencyMeta{Code: "USD", Symbol: "$", Name: "US Dollar"}, true
	default:
		return currencyMeta{}, false
	}
}

func currencyTemplateFuncs(currency currencyMeta) htmltmpl.FuncMap {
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

func resolveCurrencyMeta(code string) currencyMeta {
	resolvedCode := strings.ToUpper(strings.TrimSpace(code))
	if resolvedCode == "" {
		resolvedCode = DefaultCurrencyCode
	}
	if meta, ok := lookupCurrencyMeta(resolvedCode); ok {
		return meta
	}
	return currencyMeta{Code: resolvedCode, Symbol: resolvedCode, Name: resolvedCode}
}
