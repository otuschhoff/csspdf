package csspdf

import (
	"fmt"
	htmltmpl "html/template"
	"maps"
	"strings"
	"time"
)

func warningFunc(input *RenderInput) func(string, ...any) {
	if input.Logger != nil {
		return input.Logger.Warnf
	}
	if input.WarningWriter != nil {
		return func(format string, args ...any) {
			fmt.Fprintf(input.WarningWriter, "Warning: "+format+"\n", args...)
		}
	}
	return func(string, ...any) {}
}

func buildFuncMap(input *RenderInput, defaultLocale, payloadLocale string) htmltmpl.FuncMap {
	if defaultLocale == "" {
		defaultLocale = DefaultLocale
	}
	defaultCurrencyCode := strings.TrimSpace(input.DefaultCurrencyCode)
	if defaultCurrencyCode == "" {
		defaultCurrencyCode = DefaultCurrencyCode
	}
	nowFn := input.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	funcs := compareTemplateFuncs()
	if input.FuncMapFactoryEx != nil {
		maps.Copy(funcs, input.FuncMapFactoryEx(FuncContext{
			DefaultLocale:       defaultLocale,
			PayloadLocale:       payloadLocale,
			DefaultCurrencyCode: defaultCurrencyCode,
			Now:                 nowFn,
		}))
		return funcs
	}
	if input.FuncMapFactory != nil {
		maps.Copy(funcs, input.FuncMapFactory(defaultLocale, payloadLocale))
		return funcs
	}
	return funcs
}
