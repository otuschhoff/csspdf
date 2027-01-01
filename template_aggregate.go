package csspdf

import (
	"encoding/json"
	htmltmpl "html/template"
	"math"
)

func aggregateTemplateFuncs() htmltmpl.FuncMap {
	return htmltmpl.FuncMap{
		"sumNumbers": func(rows any, key string) float64 {
			items, ok := rows.([]any)
			if !ok {
				return 0
			}
			total := 0.0
			for _, item := range items {
				obj, ok := item.(map[string]any)
				if !ok {
					continue
				}
				total += asFloat64(obj[key])
			}
			return total
		},
	}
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
