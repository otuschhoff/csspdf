// Package i18n provides locale-aware translation lookups.
// It has no dependencies on PDF rendering, layout, or domain models.
package i18n

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

type parsedI18nKey struct {
	raw   string
	parts []string
}

// I18n handles internationalization and translation lookups.
type I18n struct {
	translations   map[string]string
	locale         string
	sortedKeys     []parsedI18nKey
	staticDataOnce sync.Once
	staticData     map[string]any
}

func isGermanLocale(locale string) bool {
	s := strings.TrimSpace(locale)
	return strings.EqualFold(s, "de") ||
		(len(s) >= 3 && strings.EqualFold(s[:2], "de") && (s[2] == '-' || s[2] == '_'))
}

func canonicalBCP47Tag(locale string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(locale)), "_", "-")
}

func baseLanguageTag(locale string) string {
	canonical := canonicalBCP47Tag(locale)
	if idx := strings.IndexByte(canonical, '-'); idx > 0 {
		return canonical[:idx]
	}
	return ""
}

const (
	keyFloatSeparator = "_floatSeparator"
	keyKiloSeparator  = "_kiloSeparator"
)

//nolint:gochecknoglobals // read-only default locale separator maps and parsed keys
var (
	defaultSortedKeys = []parsedI18nKey{
		{raw: keyFloatSeparator, parts: []string{keyFloatSeparator}},
		{raw: keyKiloSeparator, parts: []string{keyKiloSeparator}},
	}
	defaultENTranslations = map[string]string{
		keyFloatSeparator: ".",
		keyKiloSeparator:  ",",
	}
	defaultDETranslations = map[string]string{
		keyFloatSeparator: ",",
		keyKiloSeparator:  ".",
	}
	defaultENTemplateData = map[string]any{
		keyFloatSeparator: ".",
		keyKiloSeparator:  ",",
	}
	defaultDETemplateData = map[string]any{
		keyFloatSeparator: ",",
		keyKiloSeparator:  ".",
	}
)

// New creates a self-contained I18n instance with generic number separators.
func New(locale string) (*I18n, error) {
	if isGermanLocale(locale) {
		return &I18n{
			locale:       locale,
			translations: defaultDETranslations,
			sortedKeys:   defaultSortedKeys,
			staticData:   defaultDETemplateData,
		}, nil
	}
	return &I18n{
		locale:       locale,
		translations: defaultENTranslations,
		sortedKeys:   defaultSortedKeys,
		staticData:   defaultENTemplateData,
	}, nil
}

// NewFromSource creates a new I18n instance from a parsed JSON source object.
// The source should match the same i18n JSON structure used by i18n.json.
func NewFromSource(locale string, source map[string]any) (*I18n, error) {
	i := newI18n(locale)
	translations, err := flattenTranslationsForLocale(source, locale)
	if err != nil {
		return nil, fmt.Errorf("failed to load %s translations from provided source: %w", locale, err)
	}
	i.translations = translations
	i.initSortedKeys()
	return i, nil
}

func newI18n(locale string) *I18n {
	return &I18n{
		locale:       locale,
		translations: make(map[string]string),
	}
}

func (i *I18n) initSortedKeys() {
	rawKeys := make([]string, 0, len(i.translations))
	for key := range i.translations {
		rawKeys = append(rawKeys, key)
	}
	sort.Strings(rawKeys)
	parsed := make([]parsedI18nKey, len(rawKeys))
	for idx, key := range rawKeys {
		parsed[idx] = parsedI18nKey{raw: key, parts: strings.Split(key, ".")}
	}
	i.sortedKeys = parsed
}

func flattenTranslationsForLocale(source map[string]any, locale string) (map[string]string, error) {
	out := make(map[string]string)
	if err := flattenTranslationNode(source, "", locale, out); err != nil {
		return nil, err
	}
	return out, nil
}

func flattenTranslationNode(node any, prefix, locale string, out map[string]string) error {
	switch typed := node.(type) {
	case map[string]any:
		return flattenTranslationMap(typed, prefix, locale, out)
	case string:
		if prefix == "" {
			return errors.New("string value found at root")
		}
		out[prefix] = typed
		return nil
	default:
		if prefix == "" {
			return fmt.Errorf("unsupported translation node type at root: %T", node)
		}
		return fmt.Errorf("unsupported translation node type at key %q: %T", prefix, node)
	}
}

func lookupLocalizedLeaf(typed map[string]any, locale string) (any, string, bool) {
	if val, ok := typed[locale]; ok {
		return val, locale, true
	}
	canonical := canonicalBCP47Tag(locale)
	if canonical != "" {
		if val, key, ok := lookupCaseInsensitiveLocaleKey(typed, canonical); ok {
			return val, key, true
		}
	}
	if base := baseLanguageTag(locale); base != "" {
		if val, ok := typed[base]; ok {
			return val, base, true
		}
		if val, key, ok := lookupCaseInsensitiveLocaleKey(typed, base); ok {
			return val, key, true
		}
	}
	return nil, "", false
}

func lookupCaseInsensitiveLocaleKey(typed map[string]any, wantCanonical string) (any, string, bool) {
	matchedKey := ""
	var matchedVal any
	for k, v := range typed {
		if canonicalBCP47Tag(k) == wantCanonical && (matchedKey == "" || k < matchedKey) {
			matchedKey = k
			matchedVal = v
		}
	}
	return matchedVal, matchedKey, matchedKey != ""
}

func flattenTranslationMap(typed map[string]any, prefix, locale string, out map[string]string) error {
	if localizedValue, matchedLocale, ok := lookupLocalizedLeaf(typed, locale); ok {
		if prefix == "" {
			return fmt.Errorf("locale leaf %q found at root", matchedLocale)
		}
		text, isString := localizedValue.(string)
		if !isString {
			return fmt.Errorf("key %q locale %q is not a string", prefix, matchedLocale)
		}
		out[prefix] = text
		return nil
	}

	keys := make([]string, 0, len(typed))
	for key := range typed {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	for _, key := range keys {
		nextPrefix := key
		if prefix != "" {
			nextPrefix = prefix + "." + key
		}
		if err := flattenTranslationNode(typed[key], nextPrefix, locale, out); err != nil {
			return err
		}
	}
	return nil
}

// T translates a key to the current locale.
// If the key is not found, returns the key itself.
func (i *I18n) T(key string) string {
	if i == nil {
		return key
	}
	if val, ok := i.translations[key]; ok {
		return val
	}
	return key
}

// TWithVars translates a key and replaces {{varName}} placeholders.
func (i *I18n) TWithVars(key string, vars map[string]string) string {
	return applyVars(i.T(key), vars)
}

func applyVars(text string, vars map[string]string) string {
	if len(vars) == 0 || !strings.Contains(text, "{{") {
		return text
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys)*2)
	for _, k := range keys {
		pairs = append(pairs, "{{"+k+"}}", vars[k])
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// TemplateData returns all translations as a fresh nested template object,
// applying placeholder vars to every value in deterministic key order.
func (i *I18n) TemplateData(vars map[string]string) map[string]any {
	out := make(map[string]any)
	if i == nil {
		return out
	}
	for _, entry := range i.sortedKeys {
		setNestedValue(out, entry.parts, i.TWithVars(entry.raw, vars))
	}
	return out
}

// ReadOnlyTemplateData returns a shared read-only nested translation map when
// vars is empty, avoiding per-section and per-page map rebuilds during
// concurrent rendering. Callers must not mutate the returned map.
func (i *I18n) ReadOnlyTemplateData(vars map[string]string) map[string]any {
	if i == nil {
		return nil
	}
	if len(vars) > 0 {
		return i.TemplateData(vars)
	}
	i.staticDataOnce.Do(func() {
		if i.staticData == nil {
			i.staticData = i.TemplateData(nil)
		}
	})
	return i.staticData
}

func setNestedValue(target map[string]any, path []string, value string) {
	if len(path) == 1 {
		target[path[0]] = value
		return
	}

	next, ok := target[path[0]].(map[string]any)
	if !ok {
		next = make(map[string]any)
		target[path[0]] = next
	}

	setNestedValue(next, path[1:], value)
}

// FloatSeparator returns the decimal separator for the current locale, falling
// back to locale defaults when "_floatSeparator" is omitted from source JSON.
func (i *I18n) FloatSeparator() string {
	if i != nil {
		if val, ok := i.translations["_floatSeparator"]; ok && val != "" {
			return val
		}
		if isGermanLocale(i.locale) {
			return ","
		}
	}
	return "."
}

// KiloSeparator returns the thousands separator for the current locale, falling
// back to locale defaults when "_kiloSeparator" is omitted from source JSON.
func (i *I18n) KiloSeparator() string {
	if i != nil {
		if val, ok := i.translations["_kiloSeparator"]; ok && val != "" {
			return val
		}
		if isGermanLocale(i.locale) {
			return "."
		}
	}
	return ","
}

// Locale returns the current locale.
func (i *I18n) Locale() string {
	if i == nil {
		return ""
	}
	return i.locale
}
