// Package format provides locale-aware formatting for numbers, currency, and dates.
// It depends on internal/i18n but has no PDF/layout dependencies.
package format

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/otuschhoff/csspdf/internal/i18n"
)

// Formatter handles formatting of numbers, currency, and dates.
type Formatter struct {
	i18n     *i18n.I18n
	currency string
}

// CurrencyMeta describes display metadata for a known ISO-4217 currency code.
type CurrencyMeta struct {
	Code   string
	Symbol string
	Name   string
}

//nolint:gochecknoglobals // read-only ISO-4217 currency metadata lookup table
var currencyMetaByCode = map[string]CurrencyMeta{
	"AUD": {Code: "AUD", Symbol: "$", Name: "Australian Dollar"},
	"CAD": {Code: "CAD", Symbol: "$", Name: "Canadian Dollar"},
	"CHF": {Code: "CHF", Symbol: "CHF", Name: "Swiss Franc"},
	"CNY": {Code: "CNY", Symbol: "\u00a5", Name: "Chinese Yuan"},
	"EUR": {Code: "EUR", Symbol: "\u20ac", Name: "Euro"},
	"GBP": {Code: "GBP", Symbol: "\u00a3", Name: "British Pound"},
	"JPY": {Code: "JPY", Symbol: "\u00a5", Name: "Japanese Yen"},
	"NOK": {Code: "NOK", Symbol: "kr", Name: "Norwegian Krone"},
	"SEK": {Code: "SEK", Symbol: "kr", Name: "Swedish Krona"},
	"USD": {Code: "USD", Symbol: "$", Name: "US Dollar"},
}

// LookupCurrencyMeta returns display metadata for a known ISO-4217 currency code.
func LookupCurrencyMeta(code string) (CurrencyMeta, bool) {
	meta, ok := currencyMetaByCode[strings.ToUpper(strings.TrimSpace(code))]
	return meta, ok
}

const (
	threeDecimalMinorUnits = 3
	thousandsGroupSize     = 3
	minutesPerHour         = 60
	isoSundayWeekday       = 7
)

func lookupCurrencyMinorUnits(code string) (int, bool) {
	switch code {
	case "BHD", "KWD":
		return threeDecimalMinorUnits, true
	case "JPY":
		return 0, true
	default:
		return 0, false
	}
}

// New creates a new Formatter with the given i18n instance and currency code.
func New(i *i18n.I18n, currency string) *Formatter {
	return &Formatter{
		i18n:     i,
		currency: currency,
	}
}

func (f *Formatter) locale() string {
	if f == nil || f.i18n == nil {
		return "en"
	}
	return strings.ToLower(strings.TrimSpace(f.i18n.Locale()))
}

func (f *Formatter) floatSeparator() string {
	if f == nil || f.i18n == nil {
		return "."
	}
	return f.i18n.FloatSeparator()
}

func (f *Formatter) kiloSeparator() string {
	if f == nil || f.i18n == nil {
		return ","
	}
	return f.i18n.KiloSeparator()
}

//nolint:gochecknoglobals // read-only German month names lookup table
var germanMonths = [...]string{
	"", "Januar", "Februar", "M\u00e4rz", "April", "Mai", "Juni",
	"Juli", "August", "September", "Oktober", "November", "Dezember",
}

func (f *Formatter) isGermanLocale() bool {
	loc := f.locale()
	return loc == "de" || strings.HasPrefix(loc, "de-") || strings.HasPrefix(loc, "de_")
}

// FormatCurrency formats a float as currency with proper separators.
func (f *Formatter) FormatCurrency(value float64) string {
	currencyCode := ""
	if f != nil {
		currencyCode = strings.ToUpper(strings.TrimSpace(f.currency))
	}
	if currencyCode == "" {
		currencyCode = "EUR"
	}
	decimals := 2
	if configured, ok := lookupCurrencyMinorUnits(currencyCode); ok {
		decimals = configured
	}
	result := f.FormatFloat(value, decimals)
	currency := displayCurrency(currencyCode)
	if currency == "" {
		currency = displayCurrency("EUR")
	}

	if f.isGermanLocale() {
		return result + " " + currency
	}
	return currency + " " + result
}

func displayCurrency(currency string) string {
	if currency == "" {
		return ""
	}
	if meta, ok := LookupCurrencyMeta(currency); ok {
		return meta.Symbol
	}
	return currency
}

// FormatFloat formats a float with the specified number of decimal places.
func (f *Formatter) FormatFloat(value float64, decimals int) string {
	if math.IsNaN(value) {
		return "NaN"
	}
	if math.IsInf(value, 1) {
		return "+Inf"
	}
	if math.IsInf(value, -1) {
		return "-Inf"
	}
	if decimals < 0 {
		decimals = 0
	}

	rounded := strconv.FormatFloat(math.Abs(value), 'f', decimals, 64)
	parts := strings.SplitN(rounded, ".", 2)
	result := f.formatDigitsWithSeparator(parts[0])
	if len(parts) == 2 {
		result += f.floatSeparator() + parts[1]
	}
	if value < 0 && !isFormattedZero(parts) {
		result = "-" + result
	}
	return result
}

func (f *Formatter) formatDigitsWithSeparator(str string) string {
	sep := f.kiloSeparator()
	length := len(str)

	if length <= thousandsGroupSize {
		return str
	}

	var result strings.Builder
	for i, digit := range str {
		if i > 0 && (length-i)%thousandsGroupSize == 0 {
			result.WriteString(sep)
		}
		result.WriteRune(digit)
	}

	return result.String()
}

func isFormattedZero(parts []string) bool {
	for _, part := range parts {
		if strings.Trim(part, "0") != "" {
			return false
		}
	}
	return true
}

// FormatDate formats an ISO date string to a localized format.
// Input: "2026-03-02"; output depends on locale and longFormat flag.
func (f *Formatter) FormatDate(dateStr string, longFormat bool) string {
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return dateStr
	}

	if longFormat {
		if f.isGermanLocale() {
			return fmt.Sprintf("%d. %s %d", date.Day(), germanMonths[date.Month()], date.Year())
		}
		return date.Format("January 2, 2006")
	}

	if f.isGermanLocale() {
		return date.Format("02.01.2006")
	}
	return date.Format("01/02/2006")
}

const maxSafeDurationMinutes = float64(1 << 52)

// FormatDuration formats hours as "HH:MM", rounding to the nearest minute and
// handling negative, extreme, and non-finite inputs without integer overflow.
func (f *Formatter) FormatDuration(hours float64) string {
	if math.IsNaN(hours) {
		return "NaN"
	}
	if math.IsInf(hours, 1) {
		return "+Inf"
	}
	if math.IsInf(hours, -1) {
		return "-Inf"
	}
	roundedMinutes := math.Round(math.Abs(hours) * minutesPerHour)
	if math.IsInf(roundedMinutes, 0) || roundedMinutes > maxSafeDurationMinutes {
		if hours < 0 {
			return "-Inf"
		}
		return "+Inf"
	}
	totalMinutes := int64(roundedMinutes)
	h := totalMinutes / minutesPerHour
	m := totalMinutes % minutesPerHour
	if hours < 0 && totalMinutes > 0 {
		return fmt.Sprintf("-%d:%02d", h, m)
	}
	return fmt.Sprintf("%d:%02d", h, m)
}

// FormatWorkWeek formats a date as ISO work-week notation "W.D".
func (f *Formatter) FormatWorkWeek(dateStr string) string {
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return ""
	}

	_, week := date.ISOWeek()
	weekday := int(date.Weekday())
	if weekday == 0 {
		weekday = isoSundayWeekday
	}

	return fmt.Sprintf("%d.%d", week, weekday)
}

// FormatPercent formats a percentage value.
func (f *Formatter) FormatPercent(value float64) string {
	return f.FormatFloat(value, 0) + "%"
}

// ParseDate parses a date string in various formats.
func ParseDate(dateStr string) (time.Time, error) {
	formats := []string{
		"2006-01-02",
		"2006-01-02T15:04:05Z07:00",
		"2006-01-02T15:04:05Z",
		"02.01.2006",
		"01/02/2006",
	}

	for _, format := range formats {
		if t, err := time.Parse(format, dateStr); err == nil {
			return t, nil
		}
	}

	return time.Time{}, fmt.Errorf("unable to parse date: %s", dateStr)
}
