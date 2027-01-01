// Package i18n provides locale-aware translation lookups.
// It has no dependencies on PDF rendering, layout, or domain models.
package i18n

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// I18n handles internationalization and translation lookups.
type I18n struct {
	translations map[string]string
	locale       string
}

func isGermanLocale(locale string) bool {
	lower := strings.ToLower(strings.TrimSpace(locale))
	return lower == "de" || strings.HasPrefix(lower, "de-") || strings.HasPrefix(lower, "de_")
}

func baseLanguageTag(locale string) string {
	trimmed := strings.TrimSpace(locale)
	if idx := strings.IndexAny(trimmed, "-_"); idx > 0 {
		return strings.ToLower(trimmed[:idx])
	}
	return ""
}

// New creates a self-contained I18n instance with generic number separators.
func New(locale string) (*I18n, error) {
	i := newI18n(locale)
	i.translations["_floatSeparator"] = "."
	i.translations["_kiloSeparator"] = ","
	if isGermanLocale(locale) {
		i.translations["_floatSeparator"] = ","
		i.translations["_kiloSeparator"] = "."
	}
	return i, nil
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
	return i, nil
}

func newI18n(locale string) *I18n {
	return &I18n{
		locale:       locale,
		translations: make(map[string]string),
	}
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
	if base := baseLanguageTag(locale); base != "" {
		if val, ok := typed[base]; ok {
			return val, base, true
		}
	}
	return nil, "", false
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
	return i.rawT(key)
}

// rawT returns the raw translated string without any variable substitution.
func (i *I18n) rawT(key string) string {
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
	return applyVars(i.rawT(key), vars)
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

// TemplateData returns all translations as a nested template object, applying
// placeholder vars to every value in deterministic key order.
func (i *I18n) TemplateData(vars map[string]string) map[string]any {
	out := make(map[string]any)
	if i == nil {
		return out
	}
	keys := make([]string, 0, len(i.translations))
	for key := range i.translations {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		setNestedValue(out, strings.Split(key, "."), i.TWithVars(key, vars))
	}
	return out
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
