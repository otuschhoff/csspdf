package pdfdom

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	tmpl "github.com/otuschhoff/csspdf/internal/templating"
)

func parseFiniteValueAttr(node *html.Node, tag string) (float64, error) {
	raw := strings.TrimSpace(htmlAttrValWithFallback(node, "v", "value"))
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		if err != nil {
			return 0, fmt.Errorf("<%s> invalid v=%q: %w", tag, raw, err)
		}
		return 0, fmt.Errorf("<%s> invalid non-finite v=%q", tag, raw)
	}
	return value, nil
}

func htmlBuildCurrencyValue(node *html.Node) (*ElemCurrencyValue, error) {
	value, err := parseFiniteValueAttr(node, "currency-value")
	if err != nil {
		return nil, err
	}
	element := NewElemCurrencyValue(value)
	copyValueElementAttributes(element, node, "value", "v")
	return element, nil
}

func htmlBuildDateValue(node *html.Node) *ElemDateValue {
	element := NewElemDateValue(htmlAttrValWithFallback(node, "value", "v"))
	copyValueElementAttributes(element, node, "value", "v")
	return element
}

func htmlBuildDurationValue(node *html.Node) (*ElemDurationValue, error) {
	value, err := parseFiniteValueAttr(node, "duration-value")
	if err != nil {
		return nil, err
	}
	element := NewElemDurationValue(value)
	copyValueElementAttributes(element, node, "value", "v")
	return element, nil
}

func htmlBuildManDaysValue(node *html.Node) (*ElemManDaysValue, error) {
	value, err := parseFiniteValueAttr(node, "man-days-value")
	if err != nil {
		return nil, err
	}
	element := NewElemManDaysValue(value)
	copyValueElementAttributes(element, node, "value", "v")
	return element, nil
}

func copyValueElementAttributes(element PDFElementNode, node *html.Node, excluded ...string) {
	for _, attribute := range node.Attr {
		if !slices.Contains(excluded, attribute.Key) {
			element.SetAttribute(htmlNormaliseAttrKey(attribute.Key), attribute.Val)
		}
	}
}

func htmlAttrValWithFallback(node *html.Node, primary, fallback string) string {
	if value := tmpl.AttrVal(node, primary); value != "" {
		return value
	}
	return tmpl.AttrVal(node, fallback)
}
