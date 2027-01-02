package csspdf

import (
	htmltmpl "html/template"
	"strconv"
	"strings"
	"time"

	"github.com/goodsign/monday"
)

func registerDateTemplateFuncs(funcs htmltmpl.FuncMap, ctx FuncContext, nowFn func() time.Time) {
	funcs["now"] = nowFn
	funcs["formatLocalizedDate"] = func(value any, style string, localeOverride ...string) string {
		return formatTemplateLocalizedDate(value, style, localeOverride, ctx, nil)
	}
	funcs["formatLocalizedDateOrNow"] = func(value any, style string, localeOverride ...string) string {
		return formatTemplateLocalizedDate(value, style, localeOverride, ctx, nowFn)
	}
	funcs["formatDate"] = func(value any, localeOverride ...string) string {
		return formatTemplateDateValue(value, localeOverride, ctx, nil, formatTemplateDate)
	}
	funcs["formatDateTime"] = func(value any, localeOverride ...string) string {
		return formatTemplateDateValue(value, localeOverride, ctx, nil, formatTemplateDateTime)
	}
	funcs["dateLocalizedOrNow"] = func(value any, localeOverride ...string) string {
		return formatTemplateDateValue(value, localeOverride, ctx, nowFn, formatTemplateDate)
	}
	funcs["firstDate"] = firstTemplateDate
	funcs["workWeek"] = formatTemplateWorkWeek
}

func formatTemplateLocalizedDate(value any, style string, localeOverride []string, ctx FuncContext, fallbackNow func() time.Time) string {
	t, ok := parseTemplateTime(value)
	if !ok {
		if fallbackNow == nil {
			return ""
		}
		t = fallbackNow()
	}
	locale := resolveTemplateLocale(localeOverride, ctx.PayloadLocale, ctx.DefaultLocale)
	return FormatLocalizedTime(t, locale, style)
}

func formatTemplateDateValue(value any, localeOverride []string, ctx FuncContext, fallbackNow func() time.Time, formatter func(time.Time, string) string) string {
	t, ok := parseTemplateTime(value)
	if !ok {
		if fallbackNow == nil {
			return ""
		}
		t = fallbackNow()
	}
	return formatter(t, resolveTemplateLocale(localeOverride, ctx.PayloadLocale, ctx.DefaultLocale))
}

func firstTemplateDate(values ...any) any {
	for _, value := range values {
		if _, ok := parseTemplateTime(value); ok {
			return value
		}
	}
	return ""
}

func formatTemplateWorkWeek(value any) string {
	t, ok := parseTemplateTime(value)
	if !ok {
		return ""
	}
	_, week := t.ISOWeek()
	weekday := int(t.Weekday())
	if weekday == 0 {
		weekday = isoSundayWeekday
	}
	return strconv.Itoa(week) + "." + strconv.Itoa(weekday)
}

func resolveTemplateLocale(overrides []string, payloadLocale, fallback string) string {
	if len(overrides) > 0 {
		if locale := strings.TrimSpace(overrides[0]); locale != "" {
			return locale
		}
	}
	if locale := strings.TrimSpace(payloadLocale); locale != "" {
		return locale
	}
	if locale := strings.TrimSpace(fallback); locale != "" {
		return locale
	}
	return "en"
}

const (
	isoSundayWeekday = 7
	isoYearMonthLen  = 7
	isoDateLen       = 10
)

func parseTemplateTime(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case *time.Time:
		if typed == nil {
			return time.Time{}, false
		}
		return *typed, true
	case string:
		return parseTemplateTimeString(strings.TrimSpace(typed))
	}
	return time.Time{}, false
}

func parseTemplateTimeString(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	switch len(value) {
	case isoDateLen:
		if parsed, err := time.Parse("2006-01-02", value); err == nil {
			return parsed, true
		}
	case isoYearMonthLen:
		if parsed, err := time.Parse("2006-01", value); err == nil {
			return parsed, true
		}
	}
	for _, layout := range [...]string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
		"2006-01",
	} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func isGermanLocale(locale string) bool {
	s := strings.TrimSpace(locale)
	return strings.EqualFold(s, "de") ||
		(len(s) >= 3 && strings.EqualFold(s[:2], "de") && (s[2] == '-' || s[2] == '_'))
}

func mondayLocale(locale string) monday.Locale {
	if isGermanLocale(locale) {
		return monday.LocaleDeDE
	}
	return monday.LocaleEnUS
}

func formatTemplateDate(value time.Time, locale string) string {
	loc := mondayLocale(locale)
	if isGermanLocale(locale) {
		return monday.Format(value, "2. January 2006", loc)
	}
	return monday.Format(value, "01/02/2006", loc)
}

func formatTemplateDateTime(value time.Time, locale string) string {
	loc := mondayLocale(locale)
	if isGermanLocale(locale) {
		return monday.Format(value, "02. January 2006 15:04", loc)
	}
	return monday.Format(value, "01/02/2006 15:04", loc)
}
