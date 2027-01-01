package csspdf

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"strconv"
)

func asJSONObject(data any) (map[string]any, error) {
	return asJSONObjectWithLimit(data, 0)
}

func asJSONObjectWithLimit(data any, limit int64) (map[string]any, error) {
	buf, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal data to JSON: %w", err)
	}
	if limit > 0 && int64(len(buf)) > limit {
		return nil, &BudgetError{Stage: "source data bytes", Limit: limit, Actual: int64(len(buf))}
	}
	out := make(map[string]any)
	if err := decodeJSON(buf, &out, false); err != nil {
		return nil, fmt.Errorf("failed to unmarshal data from JSON: %w", err)
	}
	return out, nil
}

// normalizeSectionPayload normalizes a section payload map into decodeJSON
// representation while reusing already-normalized Source, i18n, and locale
// entries in O(1) without re-marshaling or deep-cloning them.
func normalizeSectionPayload(payload map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(payload))
	for key, val := range payload {
		switch key {
		case "Source", "i18n", "locale":
			out[key] = val
		default:
			norm, err := normalizeJSONValue(val)
			if err != nil {
				return nil, err
			}
			out[key] = norm
		}
	}
	return out, nil
}

func jsonNumberFloat(v float64) (json.Number, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "", fmt.Errorf("unsupported non-finite float value %v", v)
	}
	return json.Number(strconv.FormatFloat(v, 'g', -1, 64)), nil
}

// normalizeJSONValue converts common in-memory Go primitives, maps, and slices
// into the exact representation produced by decodeJSON (with UseNumber) without
// round-tripping through json.Marshal, falling back to JSON encoding only for
// custom structs or typed containers.
func normalizeJSONValue(value any) (any, error) {
	switch typed := value.(type) {
	case nil, bool, string, json.Number:
		return typed, nil
	case float64:
		return jsonNumberFloat(typed)
	case float32:
		return jsonNumberFloat(float64(typed))
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			nv, err := normalizeJSONValue(v)
			if err != nil {
				return nil, err
			}
			out[k] = nv
		}
		return out, nil
	case []any:
		out := make([]any, len(typed))
		for i, v := range typed {
			nv, err := normalizeJSONValue(v)
			if err != nil {
				return nil, err
			}
			out[i] = nv
		}
		return out, nil
	default:
		if num, ok := normalizeIntegerJSONNumber(value); ok {
			return num, nil
		}
		return marshalDecodeJSONValue(value)
	}
}

func normalizeIntegerJSONNumber(value any) (json.Number, bool) {
	switch typed := value.(type) {
	case int:
		return json.Number(strconv.Itoa(typed)), true
	case int8:
		return json.Number(strconv.FormatInt(int64(typed), 10)), true
	case int16:
		return json.Number(strconv.FormatInt(int64(typed), 10)), true
	case int32:
		return json.Number(strconv.FormatInt(int64(typed), 10)), true
	case int64:
		return json.Number(strconv.FormatInt(typed, 10)), true
	case uint:
		return json.Number(strconv.FormatUint(uint64(typed), 10)), true
	case uint8:
		return json.Number(strconv.FormatUint(uint64(typed), 10)), true
	case uint16:
		return json.Number(strconv.FormatUint(uint64(typed), 10)), true
	case uint32:
		return json.Number(strconv.FormatUint(uint64(typed), 10)), true
	case uint64:
		return json.Number(strconv.FormatUint(typed, 10)), true
	default:
		return "", false
	}
}

func marshalDecodeJSONValue(value any) (any, error) {
	buf, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal static value to JSON: %w", err)
	}
	var out any
	if err := decodeJSON(buf, &out, false); err != nil {
		return nil, fmt.Errorf("failed to decode static value from JSON: %w", err)
	}
	return out, nil
}

func requiredString(root map[string]any, key string) string {
	if value, ok := root[key].(string); ok {
		return value
	}
	return ""
}

func cloneFlow(flow Flow) Flow {
	return Flow{
		MainFlow:   cloneSections(flow.MainFlow),
		PageNumber: cloneSection(flow.PageNumber),
	}
}

func cloneSections(sections []Section) []Section {
	if sections == nil {
		return nil
	}
	out := make([]Section, len(sections))
	for index, section := range sections {
		out[index] = cloneSection(section)
	}
	return out
}

func cloneSection(section Section) Section {
	section.Payload.Runtime = cloneStringMap(section.Payload.Runtime)
	section.Payload.I18nVars = cloneStringMap(section.Payload.I18nVars)
	static := section.Payload.Static
	if static != nil {
		section.Payload.Static = make(map[string]any, len(static))
		for key, value := range static {
			section.Payload.Static[key] = cloneJSONValue(value)
		}
	}
	return section
}

func cloneStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	out := make(map[string]string, len(source))
	maps.Copy(out, source)
	return out
}

func cloneJSONValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, child := range typed {
			out[key] = cloneJSONValue(child)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, child := range typed {
			out[index] = cloneJSONValue(child)
		}
		return out
	default:
		return value
	}
}
