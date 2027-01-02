package csspdf

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

func isValidPayloadPath(path string) bool {
	if path == "" {
		return false
	}
	for seg := range strings.SplitSeq(path, ".") {
		if seg == "" || !isASCIIIdentStart(seg[0]) {
			return false
		}
		for i := 1; i < len(seg); i++ {
			if !isASCIIIdentCont(seg[i]) {
				return false
			}
		}
	}
	return true
}

func isASCIIIdentStart(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || b == '_'
}

func isASCIIIdentCont(b byte) bool {
	return isASCIIIdentStart(b) || (b >= '0' && b <= '9')
}

func isReservedPayloadRoot(root string) bool {
	switch root {
	case "Payload", payloadKeySource, payloadKeyI18n, payloadKeyLocale, payloadKeyPage:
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
		if !isValidPayloadPath(path) {
			return fmt.Errorf("invalid i18n var path %q for key %q", path, name)
		}
	}
	if s.Payload.LocalePath != "" && !isValidPayloadPath(s.Payload.LocalePath) {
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
		if !isValidPayloadPath(path) {
			return fmt.Errorf("invalid %s target path %q", kind, path)
		}
	}
	return nil
}

func validatePayloadTargetPaths(runtime map[string]string, static map[string]any) error {
	total := len(runtime) + len(static)
	if total == 0 {
		return nil
	}
	paths := make([]string, 0, total)
	owners := make(map[string]string, total)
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
