package csspdf

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var payloadPathPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

func isReservedPayloadRoot(root string) bool {
	switch root {
	case "Payload", "Source", "i18n", "locale", "page":
		return true
	default:
		return false
	}
}

// Validate verifies that the flow defines valid main-flow and page-number
// sections.
func (f Flow) Validate() error {
	if len(f.MainFlow) == 0 {
		return errors.New("flow must include at least one mainFlow section")
	}
	if f.PageNumber.Template == "" || f.PageNumber.Transformer == "" {
		return errors.New("flow must define pageNumber template and transformer")
	}
	for i, section := range f.MainFlow {
		if section.Template == "" || section.Transformer == "" {
			return errors.New("every mainFlow section must define template and transformer")
		}
		if err := section.Validate(); err != nil {
			return fmt.Errorf("mainFlow[%d] (%s): %w", i, section.Template, err)
		}
	}
	if err := f.PageNumber.Validate(); err != nil {
		return fmt.Errorf("pageNumber (%s): %w", f.PageNumber.Template, err)
	}
	return nil
}

// Validate verifies that a section's payload configuration is well-formed.
func (s Section) Validate() error {
	if s.Template == "" {
		return errors.New("template must not be empty")
	}
	if s.Transformer != defaultSectionTransformer {
		return fmt.Errorf("unsupported transformer %q", s.Transformer)
	}
	if err := validatePayloadPathMap(s.Payload.Runtime, "runtime"); err != nil {
		return err
	}
	if err := validatePayloadPathMap(s.Payload.Static, "static"); err != nil {
		return err
	}
	if err := validatePayloadTargetPaths(s.Payload.Runtime, s.Payload.Static); err != nil {
		return err
	}
	for name, path := range s.Payload.I18nVars {
		if !payloadPathPattern.MatchString(path) {
			return fmt.Errorf("invalid i18n var path %q for key %q", path, name)
		}
	}
	if s.Payload.LocalePath != "" && !payloadPathPattern.MatchString(s.Payload.LocalePath) {
		return fmt.Errorf("invalid localePath %q", s.Payload.LocalePath)
	}
	for _, expr := range s.Payload.Runtime {
		if err := validateRuntimeExpression(expr); err != nil {
			return err
		}
	}
	return nil
}

func validatePayloadPathMap[T any](values map[string]T, kind string) error {
	for path := range values {
		if !payloadPathPattern.MatchString(path) {
			return fmt.Errorf("invalid %s target path %q", kind, path)
		}
	}
	return nil
}

func validatePayloadTargetPaths(runtime map[string]string, static map[string]any) error {
	paths := make([]string, 0, len(runtime))
	owners := make(map[string]string, len(runtime))
	for path := range runtime {
		paths = append(paths, path)
		owners[path] = "runtime"
	}
	for path := range static {
		if owner, exists := owners[path]; exists {
			return fmt.Errorf("payload target path %q is defined by both %s and static values", path, owner)
		}
		paths = append(paths, path)
		owners[path] = "static"
	}
	sort.Strings(paths)
	for index, path := range paths {
		root, _, _ := strings.Cut(path, ".")
		if isReservedPayloadRoot(root) {
			return fmt.Errorf("payload target path %q uses reserved root %q", path, root)
		}
		if index > 0 && strings.HasPrefix(path, paths[index-1]+".") {
			return fmt.Errorf("payload target paths %q and %q conflict", paths[index-1], path)
		}
	}
	return nil
}

func validateRuntimeExpression(expr string) error {
	switch {
	case expr == "flow.tableWidth":
		return nil
	case strings.HasPrefix(expr, "flow.remainingWidth:"):
		spec := strings.TrimPrefix(expr, "flow.remainingWidth:")
		if strings.TrimSpace(spec) == "" {
			return fmt.Errorf("invalid runtime expression %q: missing width offsets", expr)
		}
		for part := range strings.SplitSeq(spec, ",") {
			value := strings.TrimSpace(part)
			if value == "" {
				return fmt.Errorf("invalid runtime expression %q: empty width offset", expr)
			}
			parsed, err := strconv.ParseFloat(value, 64)
			if err != nil {
				return fmt.Errorf("invalid runtime expression %q: %w", expr, err)
			}
			if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
				return fmt.Errorf("invalid runtime expression %q: offset must be finite", expr)
			}
		}
		return nil
	case expr == "page.number":
		return nil
	case expr == "page.total":
		return nil
	default:
		return fmt.Errorf("unsupported runtime expression %q", expr)
	}
}
