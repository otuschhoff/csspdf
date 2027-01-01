package csspdf

import (
	"encoding/json"
	"fmt"
	"maps"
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
