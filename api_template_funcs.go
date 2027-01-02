package csspdf

import (
	"fmt"
	htmltmpl "html/template"
	"log/slog"
	"maps"
	"strings"
	"time"

	"github.com/goodsign/monday"
)

// Logger receives non-fatal render warnings.
type Logger interface {
	Warnf(format string, args ...any)
}

type slogWarningAdapter struct {
	logger *slog.Logger
}

func (a slogWarningAdapter) Warnf(format string, args ...any) {
	a.logger.Warn(fmt.Sprintf(format, args...)) //nolint:sloglint // printf-style Logger.Warnf compatibility adapter
}

// NewSlogLogger adapts a *slog.Logger to the Logger warning interface.
// When logger is nil, slog.Default() is used.
func NewSlogLogger(logger *slog.Logger) Logger { //nolint:ireturn // explicit public adapter constructor returning the Logger interface
	if logger == nil {
		logger = slog.Default()
	}
	return slogWarningAdapter{logger: logger}
}

// FuncContext provides deterministic context to template function factories.
type FuncContext struct {
	DefaultLocale       string
	PayloadLocale       string
	DefaultCurrencyCode string
	Now                 func() time.Time
}

// FuncMapFactoryWithContext builds template functions using contextual runtime
// values including a clock hook.
type FuncMapFactoryWithContext func(ctx FuncContext) htmltmpl.FuncMap

// FuncMapFactory is the legacy template function factory signature.
type FuncMapFactory func(defaultLocale, payloadLocale string) htmltmpl.FuncMap

// DefaultTemplateFuncMap returns a reusable set of generic template helper
// functions that can be embedded into profile-specific function maps.
func DefaultTemplateFuncMap(defaultLocale, payloadLocale string) htmltmpl.FuncMap {
	return DefaultTemplateFuncMapWithContext(FuncContext{
		DefaultLocale:       defaultLocale,
		PayloadLocale:       payloadLocale,
		DefaultCurrencyCode: DefaultCurrencyCode,
		Now:                 time.Now,
	})
}

const defaultTemplateFuncCount = 19

// DefaultTemplateFuncMapWithContext returns the same generic helper set as
// DefaultTemplateFuncMap but uses FuncContext to support deterministic clocks.
func DefaultTemplateFuncMapWithContext(ctx FuncContext) htmltmpl.FuncMap {
	nowFn := ctx.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	currency := resolveCurrencyMeta(ctx.DefaultCurrencyCode)
	funcs := make(htmltmpl.FuncMap, defaultTemplateFuncCount)
	registerDateTemplateFuncs(funcs, ctx, nowFn)
	funcs["sumNumbers"] = sumRowNumbers
	registerCurrencyTemplateFuncs(funcs, currency)
	maps.Copy(funcs, staticCompareFuncMap)
	return funcs
}

// FormatLocalizedTime formats a time value using locale-aware styles.
//
// Supported styles:
//   - "written-month" (or "month", "month-name"): month name only
//   - "local" (or "locale", "default"): locale-default full date
//   - "short": short numeric date format
//   - "datetime": locale-default date + time
//   - "layout:<go time layout>": custom Go layout using localized month/day names
func FormatLocalizedTime(t time.Time, locale, style string) string {
	loc := mondayLocale(locale)
	trimmedStyle := strings.TrimSpace(style)
	resolvedStyle := strings.ToLower(trimmedStyle)
	german := isGermanLocale(locale)

	if strings.HasPrefix(resolvedStyle, "layout:") {
		layout := strings.TrimSpace(trimmedStyle[len("layout:"):])
		if layout == "" {
			return ""
		}
		return monday.Format(t, layout, loc)
	}

	switch resolvedStyle {
	case "written-month", "month", "month-name":
		return monday.Format(t, "January", loc)
	case "short":
		if german {
			return monday.Format(t, "02.01.2006", loc)
		}
		return monday.Format(t, "01/02/2006", loc)
	case "datetime":
		if german {
			return monday.Format(t, "02. January 2006 15:04", loc)
		}
		return monday.Format(t, "January 2 2006 15:04", loc)
	default:
		if german {
			return monday.Format(t, "02. January 2006", loc)
		}
		return monday.Format(t, "January 2 2006", loc)
	}
}
