package templating

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	css "github.com/aymerick/douceur/css"
)

type PageMargins struct {
	Top    float64
	Right  float64
	Bottom float64
	Left   float64
}

type PageSettings struct {
	Width   float64
	Height  float64
	Margins PageMargins
}

type pageSettingsOverride struct {
	sizeSet   bool
	width     float64
	height    float64
	topSet    bool
	rightSet  bool
	bottomSet bool
	leftSet   bool
	top       float64
	right     float64
	bottom    float64
	left      float64
}

const (
	A4Width  = 595.28
	A4Height = 841.89
)

// ResolveNamedPageSize returns width and height in points for a known CSS
// named page size, case-insensitive.
func ResolveNamedPageSize(name string) (float64, float64, bool) {
	named, ok := namedPageSizes[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return 0, 0, false
	}
	return named[0], named[1], true
}

//nolint:gochecknoglobals // read-only CSS named page size lookup table
var namedPageSizes = map[string][2]float64{
	"a0":        {2383.94, 3370.39},
	"a1":        {1683.78, 2383.94},
	"a2":        {1190.55, 1683.78},
	"a3":        {841.89, 1190.55},
	"a4":        {A4Width, A4Height},
	"a5":        {419.53, 595.28},
	"a6":        {297.64, 419.53},
	"b4":        {729.13, 1031.81},
	"b5":        {515.91, 729.13},
	"jis-b4":    {728.50, 1031.81},
	"jis-b5":    {515.91, 728.50},
	"letter":    {612.00, 792.00},
	"legal":     {612.00, 1008.00},
	"tabloid":   {792.00, 1224.00},
	"ledger":    {1224.00, 792.00},
	"executive": {521.86, 756.00},
	"statement": {396.00, 612.00},
	"folio":     {612.00, 936.00},
	"quarto":    {610.00, 780.00},
}

func ParseCSSPageSettings(cssText string, defaults PageSettings, parseLength func(string) (float64, bool)) (PageSettings, PageSettings, error) {
	if strings.TrimSpace(cssText) == "" {
		return defaults, defaults, nil
	}

	sheet, err := parseCSSStylesheet(cssText)
	if err != nil {
		return PageSettings{}, PageSettings{}, fmt.Errorf("css parse: %w", err)
	}
	return pageSettingsFromSheet(sheet, defaults, parseLength)
}

func pageSettingsFromSheet(sheet *css.Stylesheet, defaults PageSettings, parseLength func(string) (float64, bool)) (PageSettings, PageSettings, error) {
	if sheet == nil {
		return defaults, defaults, nil
	}
	var defaultOverride pageSettingsOverride
	var firstOverride pageSettingsOverride

	for _, wantImportant := range [...]bool{false, true} {
		for _, rule := range sheet.Rules {
			if rule == nil || rule.Kind != css.AtRule || !strings.EqualFold(strings.TrimSpace(rule.Name), "@page") {
				continue
			}

			override, err := parsePageRuleDeclarations(rule.Declarations, defaults, parseLength, wantImportant)
			if err != nil {
				return PageSettings{}, PageSettings{}, err
			}

			switch strings.ToLower(strings.TrimSpace(rule.Prelude)) {
			case "", "all":
				defaultOverride = defaultOverride.merge(override)
			case ":first":
				firstOverride = firstOverride.merge(override)
			}
		}
	}

	defaultSettings := defaultOverride.apply(defaults)
	firstSettings := firstOverride.apply(defaultSettings)
	return defaultSettings, firstSettings, nil
}

func (o pageSettingsOverride) merge(next pageSettingsOverride) pageSettingsOverride {
	if next.sizeSet {
		o.sizeSet = true
		o.width = next.width
		o.height = next.height
	}
	if next.topSet {
		o.topSet = true
		o.top = next.top
	}
	if next.rightSet {
		o.rightSet = true
		o.right = next.right
	}
	if next.bottomSet {
		o.bottomSet = true
		o.bottom = next.bottom
	}
	if next.leftSet {
		o.leftSet = true
		o.left = next.left
	}
	return o
}

func (o pageSettingsOverride) apply(base PageSettings) PageSettings {
	if o.sizeSet {
		base.Width = o.width
		base.Height = o.height
	}
	if o.topSet {
		base.Margins.Top = o.top
	}
	if o.rightSet {
		base.Margins.Right = o.right
	}
	if o.bottomSet {
		base.Margins.Bottom = o.bottom
	}
	if o.leftSet {
		base.Margins.Left = o.left
	}
	return base
}

func parsePageRuleDeclarations(decls []*css.Declaration, defaults PageSettings, parseLength func(string) (float64, bool), wantImportant bool) (pageSettingsOverride, error) {
	var override pageSettingsOverride
	for _, decl := range decls {
		if decl == nil || decl.Important != wantImportant {
			continue
		}
		if err := applyPageRuleDeclaration(&override, decl, defaults, parseLength); err != nil {
			return override, err
		}
	}
	return override, nil
}

func applyPageRuleDeclaration(override *pageSettingsOverride, decl *css.Declaration, defaults PageSettings, parseLength func(string) (float64, bool)) error {
	property := strings.ToLower(strings.TrimSpace(decl.Property))
	value := strings.TrimSpace(decl.Value)
	switch property {
	case "size":
		width, height, err := parseCSSPageSize(value, defaults, parseLength)
		if err != nil {
			return err
		}
		override.sizeSet, override.width, override.height = true, width, height
	case cssPropMargin:
		top, right, bottom, left, err := parseCSSMarginShorthand(value, parseLength)
		if err != nil {
			return err
		}
		override.topSet, override.rightSet, override.bottomSet, override.leftSet = true, true, true, true
		override.top, override.right, override.bottom, override.left = top, right, bottom, left
	default:
		return applyIndividualPageMargin(override, property, value, parseLength)
	}
	return nil
}

func applyIndividualPageMargin(override *pageSettingsOverride, property, value string, parseLength func(string) (float64, bool)) error {
	var (
		setDst *bool
		valDst *float64
	)
	switch property {
	case cssPropMarginTop:
		setDst, valDst = &override.topSet, &override.top
	case cssPropMarginRight:
		setDst, valDst = &override.rightSet, &override.right
	case cssPropMarginBottom:
		setDst, valDst = &override.bottomSet, &override.bottom
	case cssPropMarginLeft:
		setDst, valDst = &override.leftSet, &override.left
	default:
		return nil
	}
	parsed, err := parseCSSPageLength(value, property, parseLength)
	if err != nil {
		return err
	}
	*setDst = true
	*valDst = parsed
	return nil
}

func parseCSSPageSize(raw string, defaults PageSettings, parseLength func(string) (float64, bool)) (float64, float64, error) {
	parts := strings.Fields(strings.ToLower(strings.TrimSpace(raw)))
	if len(parts) == 0 {
		return 0, 0, errors.New("@page size cannot be empty")
	}
	var parsed pageSizeValue
	for _, part := range parts {
		if err := parsed.consume(part, defaults, parseLength); err != nil {
			return 0, 0, fmt.Errorf("unsupported @page size value %q", raw)
		}
	}
	return parsed.resolve(defaults, raw)
}

type pageSizeValue struct {
	orientation    string
	orientationSet bool
	autoSet        bool
	namedSet       bool
	width, height  float64
	lengths        [2]float64
	lengthCount    int
}

func (value *pageSizeValue) consume(part string, _ PageSettings, parseLength func(string) (float64, bool)) error {
	switch part {
	case "portrait", "landscape":
		if value.orientationSet {
			return errors.New("duplicate orientation")
		}
		value.orientation = part
		value.orientationSet = true
	case "auto":
		if value.autoSet {
			return errors.New("duplicate auto")
		}
		value.autoSet = true
	default:
		if width, height, ok := ResolveNamedPageSize(part); ok {
			if value.namedSet {
				return errors.New("duplicate named page size")
			}
			value.width, value.height, value.namedSet = width, height, true
			return nil
		}
		if value.lengthCount >= len(value.lengths) {
			return errors.New("too many page size lengths")
		}
		length, ok := parseLength(part)
		if !ok {
			return errors.New("invalid page size")
		}
		value.lengths[value.lengthCount] = length
		value.lengthCount++
	}
	return nil
}

// resolve validates and computes page width/height supporting CSS Paged Media
// Level 3 §7.1 single-length square pages, two-length explicit boxes, auto,
// named page sizes, and portrait/landscape orientation modifiers.
func (value *pageSizeValue) resolve(defaults PageSettings, raw string) (float64, float64, error) {
	if (value.autoSet && (value.namedSet || value.lengthCount > 0)) || (value.namedSet && value.lengthCount > 0) {
		return 0, 0, fmt.Errorf("unsupported @page size value %q", raw)
	}
	switch {
	case value.autoSet:
		value.width, value.height = defaults.Width, defaults.Height
	case value.lengthCount == 1:
		value.width, value.height = value.lengths[0], value.lengths[0]
	case value.lengthCount == 2:
		value.width, value.height = value.lengths[0], value.lengths[1]
	case !value.namedSet && !value.orientationSet:
		return 0, 0, fmt.Errorf("@page size %q must be auto, a known page name, or 1-2 lengths", raw)
	case !value.namedSet:
		value.width, value.height = defaults.Width, defaults.Height
	}
	if value.width <= 0 || value.height <= 0 {
		return 0, 0, fmt.Errorf("@page size %q dimensions must be positive", raw)
	}
	width, height := applyPageOrientation(value.width, value.height, value.orientation, value.lengthCount > 0)
	return width, height, nil
}

func applyPageOrientation(width, height float64, orientation string, explicitLengths bool) (float64, float64) {
	if orientation == "landscape" {
		if height > width {
			return height, width
		}
		return width, height
	}
	if width > height && !explicitLengths {
		return height, width
	}
	return width, height
}

const (
	marginShorthandThree = 3
	marginShorthandMax   = 4
)

func parseCSSMarginShorthand(raw string, parseLength func(string) (float64, bool)) (float64, float64, float64, float64, error) {
	parts := strings.Fields(strings.TrimSpace(raw))
	if len(parts) == 0 || len(parts) > marginShorthandMax {
		return 0, 0, 0, 0, fmt.Errorf("invalid @page margin value %q", raw)
	}

	values := make([]float64, 0, len(parts))
	for _, part := range parts {
		value, err := parseCSSPageLength(part, cssPropMargin, parseLength)
		if err != nil {
			return 0, 0, 0, 0, err
		}
		values = append(values, value)
	}

	switch len(values) {
	case 1:
		return values[0], values[0], values[0], values[0], nil
	case 2:
		return values[0], values[1], values[0], values[1], nil
	case marginShorthandThree:
		return values[0], values[1], values[2], values[1], nil
	default:
		return values[0], values[1], values[2], values[3], nil
	}
}

func parseCSSPageLength(raw, property string, parseLength func(string) (float64, bool)) (float64, error) {
	value, ok := parseLength(raw)
	if !ok {
		return 0, fmt.Errorf("invalid %s value %q", property, raw)
	}
	return value, nil
}

var (
	runningFooterRe = regexp.MustCompile(`(?is)footer\s*\{[^}]*position\s*:\s*running\(\s*([a-z0-9_-]+)\s*\)\s*;?[^}]*\}`)
	pageElementRe   = regexp.MustCompile(`(?is)@page(?:\s+[^\{]+)?\s*\{[\s\S]*?@bottom-center\s*\{[^}]*content\s*:\s*element\(\s*([a-z0-9_-]+)\s*\)\s*;?[^}]*\}`)
)

func containsASCIIFold(s, needleLower string) bool {
	n := len(needleLower)
	if n == 0 {
		return true
	}
	if len(s) < n {
		return false
	}
	first := needleLower[0]
	for i := 0; i <= len(s)-n; i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c == first && strings.EqualFold(s[i:i+n], needleLower) {
			return true
		}
	}
	return false
}

// ParseRunningFooterName returns the running footer name when both rules exist:
//   - footer { position: running(name); }
//   - @page { @bottom-center { content: element(name); } }
//
// and both names match.
func ParseRunningFooterName(cssText string) (string, bool) {
	if !containsASCIIFold(cssText, "running(") {
		return "", false
	}
	cleaned := strings.ToLower(stripCSSComments(cssText))
	runningMatch := runningFooterRe.FindStringSubmatch(cleaned)
	if len(runningMatch) < 2 {
		return "", false
	}
	elementMatch := pageElementRe.FindStringSubmatch(cleaned)
	if len(elementMatch) < 2 {
		return "", false
	}
	if runningMatch[1] != elementMatch[1] {
		return "", false
	}
	return runningMatch[1], true
}
