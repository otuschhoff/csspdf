package csspdf

import (
	"encoding/json"
	htmltmpl "html/template"
	"math"
	"strings"
)

func aggregateTemplateFuncs() htmltmpl.FuncMap {
	return htmltmpl.FuncMap{
		"sumNumbers": sumRowNumbers,
	}
}

func sumRowNumbers(rows any, key string) float64 {
	total := 0.0
	switch typed := rows.(type) {
	case []any:
		for _, item := range typed {
			if obj, ok := item.(map[string]any); ok {
				total = addFiniteSum(total, lookupRowFloat64(obj, key))
			}
		}
	case []map[string]any:
		for _, obj := range typed {
			total = addFiniteSum(total, lookupRowFloat64(obj, key))
		}
	}
	return total
}

func lookupRowFloat64(obj map[string]any, key string) float64 {
	if obj == nil || key == "" {
		return 0
	}
	if strings.IndexByte(key, '.') < 0 {
		return asFloat64(obj[key])
	}
	val, ok := getValueAtPath(obj, key)
	if !ok {
		return 0
	}
	return asFloat64(val)
}

func addFiniteSum(total, delta float64) float64 {
	next := total + delta
	if math.IsNaN(next) || math.IsInf(next, 0) {
		return total
	}
	return next
}

func asFloat64(value any) float64 {
	var v float64
	switch typed := value.(type) {
	case float64:
		v = typed
	case float32:
		v = float64(typed)
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0
		}
		v = parsed
	default:
		return intAsFloat64(value)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func intAsFloat64(value any) float64 {
	switch typed := value.(type) {
	case int:
		return float64(typed)
	case int8:
		return float64(typed)
	case int16:
		return float64(typed)
	case int32:
		return float64(typed)
	case int64:
		return float64(typed)
	case uint:
		return float64(typed)
	case uint8:
		return float64(typed)
	case uint16:
		return float64(typed)
	case uint32:
		return float64(typed)
	case uint64:
		return float64(typed)
	default:
		return 0
	}
}
