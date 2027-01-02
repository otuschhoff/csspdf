package csspdf

import (
	"context"
	"fmt"
	htmltmpl "html/template"
	"log/slog"
	"maps"
	"strings"
	"time"
)

func warningFunc(input *RenderInput) func(string, ...any) {
	if input.SlogLogger != nil {
		logger := input.SlogLogger
		return func(format string, args ...any) {
			logger.Warn(fmt.Sprintf(format, args...)) //nolint:sloglint // printf-style callback adapter for internal layout/SVG warnings
		}
	}
	if input.Logger != nil {
		return input.Logger.Warnf
	}
	if input.WarningWriter != nil {
		logger := slog.New(slog.NewTextHandler(input.WarningWriter, &slog.HandlerOptions{Level: slog.LevelWarn}))
		return func(format string, args ...any) {
			logger.Warn(fmt.Sprintf(format, args...)) //nolint:sloglint // printf-style callback adapter for WarningWriter sink
		}
	}
	return func(string, ...any) {}
}

func warnStructured(ctx context.Context, input *RenderInput, warnf func(string, ...any), msg string, attrs []slog.Attr, fallbackFmt string, fallbackArgs ...any) {
	if input != nil && input.SlogLogger != nil {
		input.SlogLogger.LogAttrs(ctx, slog.LevelWarn, msg, attrs...) //nolint:sloglint // msg is a static string literal at every caller
		return
	}
	if warnf != nil {
		warnf(fallbackFmt, fallbackArgs...)
	}
}

func buildSectionFuncMap(input *RenderInput, defaultLocale, payloadLocale string) (htmltmpl.FuncMap, bool) {
	if input.FuncMapFactoryEx == nil && input.FuncMapFactory == nil {
		return staticCompareFuncMap, true
	}
	return buildFuncMap(input, defaultLocale, payloadLocale), false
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
	var funcs htmltmpl.FuncMap
	switch {
	case input.FuncMapFactoryEx != nil:
		funcs = input.FuncMapFactoryEx(FuncContext{
			DefaultLocale:       defaultLocale,
			PayloadLocale:       payloadLocale,
			DefaultCurrencyCode: defaultCurrencyCode,
			Now:                 nowFn,
		})
	case input.FuncMapFactory != nil:
		funcs = input.FuncMapFactory(defaultLocale, payloadLocale)
	}
	if funcs == nil {
		funcs = make(htmltmpl.FuncMap, len(staticCompareFuncMap))
		maps.Copy(funcs, staticCompareFuncMap)
		return funcs
	}
	for name, fn := range staticCompareFuncMap {
		if _, exists := funcs[name]; !exists {
			funcs[name] = fn
		}
	}
	return funcs
}
