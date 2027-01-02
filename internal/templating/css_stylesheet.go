package templating

import (
	"fmt"
	"io"
	"strings"

	"github.com/andybalholm/cascadia"
	css "github.com/aymerick/douceur/css"
	"golang.org/x/net/html"
)

// PreparedStylesheet holds pre-compiled CSS selectors and declarations for
// repeated application across HTML fragments.
type PreparedStylesheet struct {
	rules        []preparedCSSRule
	hasImportant bool
}

type preparedCSSRule struct {
	selector cascadia.SelectorGroup
	attrs    []preparedCSSAttr
}

type preparedCSSAttr struct {
	name      string
	value     string
	important bool
}

// ParseStyledFragment parses cssText and applies matching rules to htmlStr.
func ParseStyledFragment(htmlStr, cssText string) (*html.Node, error) {
	stylesheet, err := PrepareStylesheet(cssText)
	if err != nil {
		return nil, err
	}
	return ParsePreparedStyledFragment(htmlStr, stylesheet)
}

// CSSBundle holds the single-pass parsed CSS AST and @page margin-box rules
// so layout preparation and DOM stylesheet compilation share one CSS parse.
type CSSBundle struct {
	MarginBoxes []PageMarginBoxRule
	sheet       *css.Stylesheet
}

// ParseCSSBundle parses cssText once into an AST and @page margin-box rules.
func ParseCSSBundle(cssText string) (*CSSBundle, error) {
	if strings.TrimSpace(cssText) == "" {
		return &CSSBundle{}, nil
	}
	sheet, err := parseCSSStylesheet(cssText)
	if err != nil {
		return nil, fmt.Errorf("css parse: %w", err)
	}
	return &CSSBundle{
		MarginBoxes: ParsePageMarginBoxes(cssText),
		sheet:       sheet,
	}, nil
}

// MergeCSSBundles combines already-parsed layer CSSBundles in low-to-high
// cascade order without re-tokenizing or re-parsing concatenated CSS text.
func MergeCSSBundles(bundles ...*CSSBundle) *CSSBundle {
	totalRules := 0
	totalBoxes := 0
	for _, b := range bundles {
		if b == nil {
			continue
		}
		totalBoxes += len(b.MarginBoxes)
		if b.sheet != nil {
			totalRules += len(b.sheet.Rules)
		}
	}
	if totalRules == 0 && totalBoxes == 0 {
		return &CSSBundle{}
	}
	merged := &CSSBundle{}
	if totalBoxes > 0 {
		merged.MarginBoxes = make([]PageMarginBoxRule, 0, totalBoxes)
	}
	var rules []*css.Rule
	if totalRules > 0 {
		rules = make([]*css.Rule, 0, totalRules)
	}
	for _, b := range bundles {
		if b == nil {
			continue
		}
		merged.MarginBoxes = append(merged.MarginBoxes, b.MarginBoxes...)
		if b.sheet != nil {
			rules = append(rules, b.sheet.Rules...)
		}
	}
	if len(rules) > 0 {
		merged.sheet = &css.Stylesheet{Rules: rules}
	}
	return merged
}

// PageSettings resolves @page and @page :first settings from the parsed AST.
func (b *CSSBundle) PageSettings(defaults PageSettings, parseLength func(string) (float64, bool)) (PageSettings, PageSettings, error) {
	if b == nil || b.sheet == nil {
		return defaults, defaults, nil
	}
	return pageSettingsFromSheet(b.sheet, defaults, parseLength)
}

// CompileStylesheet compiles Cascadia selectors and normalized attribute pairs
// from the already-parsed CSS AST.
func (b *CSSBundle) CompileStylesheet() (*PreparedStylesheet, error) {
	if b == nil || b.sheet == nil {
		return &PreparedStylesheet{}, nil
	}
	return prepareStylesheetFromAST(b.sheet)
}

// SupportDiagnostics inspects the already-parsed CSS AST for unsupported CSS
// declarations without scanning or parsing cssText a second time.
func (b *CSSBundle) SupportDiagnostics() []CSSSupportDiagnostic {
	if b == nil || b.sheet == nil {
		return nil
	}
	return analyzeSheetSupport(b.sheet)
}

// PrepareStylesheet compiles CSS selectors once for repeated fragment styling.
func PrepareStylesheet(cssText string) (*PreparedStylesheet, error) {
	if strings.TrimSpace(cssText) == "" {
		return &PreparedStylesheet{}, nil
	}
	sheet, err := parseCSSStylesheet(cssText)
	if err != nil {
		return nil, fmt.Errorf("css parse: %w", err)
	}
	return prepareStylesheetFromAST(sheet)
}

func prepareStylesheetFromAST(sheet *css.Stylesheet) (*PreparedStylesheet, error) {
	prepared := &PreparedStylesheet{}
	for _, rule := range sheet.Rules {
		if len(rule.Selectors) == 0 || len(rule.Declarations) == 0 {
			continue
		}
		attrs, anyImportant := compileCSSDeclarations(rule.Declarations)
		if anyImportant {
			prepared.hasImportant = true
		}
		for _, selectorText := range rule.Selectors {
			selector, err := cascadia.ParseGroup(selectorText)
			if err != nil {
				return nil, fmt.Errorf("css selector parse %q: %w", selectorText, err)
			}
			if len(attrs) > 0 {
				prepared.rules = append(prepared.rules, preparedCSSRule{selector: selector, attrs: attrs})
			}
		}
	}
	return prepared, nil
}

func compileCSSDeclarations(declarations []*css.Declaration) ([]preparedCSSAttr, bool) {
	attrs := make([]preparedCSSAttr, 0, len(declarations))
	anyImportant := false
	for _, decl := range declarations {
		if decl == nil {
			continue
		}
		if name, value, ok := CSSDeclarationToAttr(decl); ok {
			attrs = append(attrs, preparedCSSAttr{name: name, value: value, important: decl.Important})
			if decl.Important {
				anyImportant = true
			}
		}
	}
	return attrs, anyImportant
}

const htmlFragmentWrapStages = 3

type wrappedHTMLReader struct {
	prefix string
	body   string
	suffix string
	stage  int
	offset int
}

func (r *wrappedHTMLReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	total := 0
	for total < len(p) && r.stage < htmlFragmentWrapStages {
		cur := r.part(r.stage)
		if r.offset >= len(cur) {
			r.stage++
			r.offset = 0
			continue
		}
		n := copy(p[total:], cur[r.offset:])
		r.offset += n
		total += n
	}
	if total == 0 {
		return 0, io.EOF
	}
	return total, nil
}

func (r *wrappedHTMLReader) part(stage int) string {
	switch stage {
	case 0:
		return r.prefix
	case 1:
		return r.body
	default:
		return r.suffix
	}
}

// ParsePreparedStyledFragment parses an HTML fragment and applies stylesheet.
func ParsePreparedStyledFragment(htmlStr string, stylesheet *PreparedStylesheet) (*html.Node, error) {
	doc, err := html.Parse(&wrappedHTMLReader{prefix: "<html><body>", body: htmlStr, suffix: "</body></html>"})
	if err != nil {
		return nil, fmt.Errorf("html parse: %w", err)
	}
	if err := ApplyPreparedStylesheet(doc, stylesheet); err != nil {
		return nil, err
	}
	return doc, nil
}

// ApplyPreparedStylesheet applies pre-compiled CSS rules and HTML inline
// style="..." declarations onto root in CSS Cascade Level 4 §6.1-6.2 origin and
// !important precedence order without overwriting attributes explicitly declared
// directly as HTML attributes.
func ApplyPreparedStylesheet(root *html.Node, stylesheet *PreparedStylesheet) error {
	if root == nil {
		return nil
	}
	hasRules := stylesheet != nil && len(stylesheet.rules) > 0
	hasInlineStyle := hasInlineStyleAttr(root)
	if !hasRules && !hasInlineStyle {
		return nil
	}
	inlineAttrs := CaptureAttrNames(root)
	if hasRules && !stylesheet.hasImportant {
		for _, rule := range stylesheet.rules {
			applyPreparedRule(root, rule, inlineAttrs, false, false)
		}
		if hasInlineStyle {
			applyInlineStyleAttrs(root, inlineAttrs, false, false)
			applyInlineStyleAttrs(root, inlineAttrs, true, true)
		}
		return nil
	}
	if hasRules {
		for _, rule := range stylesheet.rules {
			applyPreparedRule(root, rule, inlineAttrs, true, false)
		}
	}
	if hasInlineStyle {
		applyInlineStyleAttrs(root, inlineAttrs, true, false)
	}
	if hasRules {
		for _, rule := range stylesheet.rules {
			applyPreparedRule(root, rule, inlineAttrs, true, true)
		}
	}
	if hasInlineStyle {
		applyInlineStyleAttrs(root, inlineAttrs, true, true)
	}
	return nil
}

func applyPreparedRule(root *html.Node, rule preparedCSSRule, inlineAttrs map[*html.Node]map[string]struct{}, filterImportance, wantImportant bool) {
	for _, node := range cascadia.QueryAll(root, rule.selector) {
		if node.Type != html.ElementNode {
			continue
		}
		nodeInline := inlineAttrs[node]
		for _, attr := range rule.attrs {
			if filterImportance && attr.important != wantImportant {
				continue
			}
			if _, exists := nodeInline[attr.name]; exists {
				continue
			}
			setCSSAttributeOnNode(node, attr.name, attr.value, nodeInline)
		}
	}
}

func hasInlineStyleAttr(n *html.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == html.ElementNode {
		if strings.EqualFold(n.Data, "svg") {
			return false
		}
		for _, attr := range n.Attr {
			if attr.Key == "style" && strings.TrimSpace(attr.Val) != "" {
				return true
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if hasInlineStyleAttr(c) {
			return true
		}
	}
	return false
}

func applyInlineStyleAttrs(n *html.Node, inlineAttrs map[*html.Node]map[string]struct{}, filterImportance, wantImportant bool) {
	if n == nil {
		return
	}
	if n.Type == html.ElementNode {
		if strings.EqualFold(n.Data, "svg") {
			return
		}
		if rawStyle := AttrVal(n, "style"); strings.TrimSpace(rawStyle) != "" {
			applyNodeInlineStyle(n, rawStyle, inlineAttrs[n], filterImportance, wantImportant)
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		applyInlineStyleAttrs(c, inlineAttrs, filterImportance, wantImportant)
	}
}

func applyNodeInlineStyle(node *html.Node, rawStyle string, nodeInline map[string]struct{}, filterImportance, wantImportant bool) {
	for segment := range strings.SplitSeq(rawStyle, ";") {
		prop, val, ok := strings.Cut(segment, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		const importantSuffix = "!important"
		isImportant := false
		if len(val) >= len(importantSuffix) && strings.EqualFold(val[len(val)-len(importantSuffix):], importantSuffix) {
			val = strings.TrimSpace(val[:len(val)-len(importantSuffix)])
			isImportant = true
		}
		if filterImportance && isImportant != wantImportant {
			continue
		}
		attrName, attrValue, mapped := CSSDeclarationToAttr(&css.Declaration{Property: prop, Value: val})
		if !mapped {
			continue
		}
		if _, exists := nodeInline[attrName]; exists {
			continue
		}
		setCSSAttributeOnNode(node, attrName, attrValue, nodeInline)
	}
}

// setCSSAttributeOnNode writes a CSS-origin attribute onto node and clears any
// earlier CSS-origin longhand attributes superseded by a shorthand (padding,
// margin, or border) per W3C CSS Cascading and Inheritance Level 4 §7.2,
// preserving attributes explicitly declared directly in HTML (nodeInline).
func setCSSAttributeOnNode(node *html.Node, attrName, attrValue string, nodeInline map[string]struct{}) {
	switch attrName {
	case cssPropPadding:
		removeNonInlineAttrs(node, nodeInline, "padding-top", "padding-right", "padding-bottom", "padding-left")
	case cssPropMargin:
		removeNonInlineAttrs(node, nodeInline, cssPropMarginTop, cssPropMarginRight, cssPropMarginBottom, cssPropMarginLeft)
	case "border":
		removeNonInlineAttrs(node, nodeInline, "border-width", "border-style", "border-color", "border-top", "border-right", "border-bottom", "border-left")
	}
	SetOrReplaceAttr(node, attrName, attrValue)
}

func removeNonInlineAttrs(node *html.Node, nodeInline map[string]struct{}, keys ...string) {
	if node == nil || len(node.Attr) == 0 {
		return
	}
	out := node.Attr[:0]
	for _, a := range node.Attr {
		drop := false
		for _, k := range keys {
			if a.Key == k {
				if _, isHTMLInline := nodeInline[k]; !isHTMLInline {
					drop = true
				}
				break
			}
		}
		if !drop {
			out = append(out, a)
		}
	}
	node.Attr = out
}

// ApplyCSSDeclaration maps a single CSS declaration to an HTML attribute on
// node unless inlineAttrs already declares that attribute.
func ApplyCSSDeclaration(node *html.Node, decl *css.Declaration, inlineAttrs map[string]struct{}) {
	if node == nil || decl == nil {
		return
	}
	attrName, attrValue, ok := CSSDeclarationToAttr(decl)
	if !ok {
		return
	}
	if _, exists := inlineAttrs[attrName]; exists {
		return
	}
	SetOrReplaceAttr(node, attrName, attrValue)
}

// CSSDeclarationToAttr translates a supported CSS declaration into its
// normalized internal DOM attribute key and value.
func CSSDeclarationToAttr(decl *css.Declaration) (string, string, bool) {
	property := strings.ToLower(strings.TrimSpace(decl.Property))
	value := strings.TrimSpace(decl.Value)
	if property == cssPropDisplay {
		if isSupportedDisplayValue(value) {
			return cssPropDisplay, strings.ToLower(value), true
		}
		return "", "", false
	}
	if mapping, ok := lookupCSSAttributeMapping(property); ok {
		if mapping.lowercase {
			value = strings.ToLower(value)
		}
		return mapping.attribute, value, true
	}
	if property == cssPropFontWeight {
		if normalized, ok := NormalizeCSSFontWeight(value); ok {
			return cssPropFontWeight, normalized, true
		}
	}
	return "", "", false
}

type cssAttributeMapping struct {
	attribute string
	lowercase bool
}

func lookupCSSAttributeMapping(property string) (cssAttributeMapping, bool) {
	switch property {
	case "text-align":
		return cssAttributeMapping{attribute: "align", lowercase: true}, true
	case "position", "break-before", "break-after", "break-inside", "white-space",
		"table-layout", "vertical-align", "border-collapse", "text-decoration",
		"text-transform", "justify-content", "align-items":
		return cssAttributeMapping{attribute: property, lowercase: true}, true
	case "top", "right", "bottom", "left", "width", "height", "max-width", "max-height", "fill",
		"border", "border-width", "border-style", "border-color", "border-spacing",
		"border-top", "border-right", "border-bottom", "border-left", "border-radius",
		cssPropPadding, "padding-top", "padding-right", "padding-bottom", "padding-left",
		"font-size", "font-style", "line-height", "letter-spacing", "background-color",
		cssPropMargin, cssPropMarginTop, cssPropMarginRight, cssPropMarginBottom, cssPropMarginLeft,
		"gap", "row-height-min":
		return cssAttributeMapping{attribute: property}, true
	case "font-family":
		return cssAttributeMapping{attribute: "font-face"}, true
	case "color":
		return cssAttributeMapping{attribute: "font-color"}, true
	default:
		return cssAttributeMapping{}, false
	}
}
