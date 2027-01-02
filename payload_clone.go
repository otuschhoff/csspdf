package csspdf

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	jsonFloatPlainMin       = 1e-6
	jsonFloatPlainMax       = 1e21
	jsonWorstCaseEscapeMult = 6
	jsonContainerOverhead   = 2
	jsonScalarMaxBytes      = 24
)

func asJSONObject(data any) (map[string]any, error) {
	return asJSONObjectWithLimit(data, 0)
}

func asJSONObjectWithLimit(data any, limit int64) (map[string]any, error) {
	if srcMap, ok := data.(map[string]any); ok && srcMap != nil {
		if normalized, fastOK, err := normalizeSourceMapWithLimit(srcMap, limit); err != nil {
			return nil, err
		} else if fastOK {
			return normalized, nil
		}
	}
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

func normalizeSourceMapWithLimit(src map[string]any, limit int64) (map[string]any, bool, error) {
	var approxBytes int64
	out, ok, err := normalizeSourceObjectMap(src, &approxBytes, limit)
	if err != nil || !ok {
		return nil, false, err
	}
	return out, true, nil
}

func addApproxJSONBytes(total *int64, delta, limit int64) bool {
	if delta > math.MaxInt64-*total {
		*total = math.MaxInt64
	} else {
		*total += delta
	}
	return limit <= 0 || *total <= limit
}

func approxJSONStringMaxBytes(s string) int64 {
	n := int64(len(s))
	if n > (math.MaxInt64-jsonContainerOverhead)/jsonWorstCaseEscapeMult {
		return math.MaxInt64
	}
	return jsonContainerOverhead + n*jsonWorstCaseEscapeMult
}

func normalizeSourceObjectMap(src map[string]any, approxBytes *int64, limit int64) (map[string]any, bool, error) {
	if !addApproxJSONBytes(approxBytes, jsonContainerOverhead, limit) {
		return nil, false, nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		key := sanitizeJSONUTF8(k)
		if !addApproxJSONBytes(approxBytes, approxJSONStringMaxBytes(key)+jsonContainerOverhead, limit) {
			return nil, false, nil
		}
		nv, ok, err := normalizeSourceElem(v, approxBytes, limit)
		if err != nil || !ok {
			return nil, false, err
		}
		out[key] = nv
	}
	return out, true, nil
}

func normalizeSourceElem(value any, approxBytes *int64, limit int64) (any, bool, error) {
	switch typed := value.(type) {
	case nil, bool:
		return typed, addApproxJSONBytes(approxBytes, jsonScalarMaxBytes, limit), nil
	case string:
		clean := sanitizeJSONUTF8(typed)
		return clean, addApproxJSONBytes(approxBytes, approxJSONStringMaxBytes(clean), limit), nil
	case json.Number:
		if !isValidJSONNumber(typed) {
			return nil, false, nil
		}
		return typed, addApproxJSONBytes(approxBytes, int64(len(typed))+1, limit), nil
	case float64:
		num, err := jsonNumberFloat(typed)
		if err != nil {
			return nil, false, fmt.Errorf("failed to marshal data to JSON: %w", err)
		}
		return num, addApproxJSONBytes(approxBytes, int64(len(num)), limit), nil
	case float32:
		num, err := jsonNumberFloat(float64(typed))
		if err != nil {
			return nil, false, fmt.Errorf("failed to marshal data to JSON: %w", err)
		}
		return num, addApproxJSONBytes(approxBytes, int64(len(num)), limit), nil
	case map[string]any:
		if typed == nil {
			return nil, addApproxJSONBytes(approxBytes, jsonScalarMaxBytes, limit), nil
		}
		return normalizeSourceObjectMap(typed, approxBytes, limit)
	case []any:
		if typed == nil {
			return nil, addApproxJSONBytes(approxBytes, jsonScalarMaxBytes, limit), nil
		}
		return normalizeSourceSlice(typed, approxBytes, limit)
	default:
		if num, ok := normalizeIntegerJSONNumber(value); ok {
			return num, addApproxJSONBytes(approxBytes, int64(len(num)), limit), nil
		}
		return nil, false, nil
	}
}

func normalizeSourceSlice(src []any, approxBytes *int64, limit int64) ([]any, bool, error) {
	if !addApproxJSONBytes(approxBytes, jsonContainerOverhead, limit) {
		return nil, false, nil
	}
	out := make([]any, len(src))
	for i, v := range src {
		if !addApproxJSONBytes(approxBytes, 1, limit) {
			return nil, false, nil
		}
		nv, ok, err := normalizeSourceElem(v, approxBytes, limit)
		if err != nil || !ok {
			return nil, false, err
		}
		out[i] = nv
	}
	return out, true, nil
}

func sanitizeJSONUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	return strings.ToValidUTF8(s, "\ufffd")
}

func isValidJSONNumber(num json.Number) bool {
	if num == "" {
		return false
	}
	_, err := strconv.ParseFloat(num.String(), 64)
	return err == nil
}

// normalizeSectionPayload normalizes a section payload map into decodeJSON
// representation while reusing already-normalized Source, i18n, and locale
// entries in O(1) without re-marshaling or deep-cloning them.
func normalizeSectionPayload(payload map[string]any) (map[string]any, error) {
	out := make(map[string]any, len(payload))
	for key, val := range payload {
		switch key {
		case payloadKeySource, payloadKeyI18n, payloadKeyLocale:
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

// jsonNumberFloat formats a finite float64 using Go's encoding/json floatEncoder
// rules ('f' when 0 or 1e-6 <= |v| < 1e21, 'e' with compact exponent otherwise).
func jsonNumberFloat(v float64) (json.Number, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "", fmt.Errorf("unsupported non-finite float value %v", v)
	}
	abs := math.Abs(v)
	fmtByte := byte('f')
	if abs != 0 && (abs < jsonFloatPlainMin || abs >= jsonFloatPlainMax) {
		fmtByte = 'e'
	}
	var buf [32]byte
	b := strconv.AppendFloat(buf[:0], v, fmtByte, -1, 64)
	if fmtByte == 'e' {
		n := len(b)
		if n >= 4 && b[n-4] == 'e' && (b[n-3] == '-' || b[n-3] == '+') && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return json.Number(b), nil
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

func jsonNumInt(v int) json.Number {
	return json.Number(strconv.Itoa(v))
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
