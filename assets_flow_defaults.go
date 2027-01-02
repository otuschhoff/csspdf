package csspdf

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"text/template/parse"
)

const defaultSectionTransformer = "generic"

var templateDefinePattern = regexp.MustCompile(`\{\{\-?\s*define\s+"([^"]+)"\s*\-?\}\}`)

func applyFlowDefaults(flow *Flow, htmlSources []string) error {
	if flow == nil {
		return errors.New("flow is nil")
	}
	pageTemplate := strings.TrimSpace(flow.PageNumber.Template)
	if pageTemplate == "" || len(flow.MainFlow) == 0 {
		names, err := extractDefinedTemplateNames(htmlSources)
		if err != nil {
			return fmt.Errorf("failed to inspect HTML templates for flow defaults: %w", err)
		}
		if pageTemplate == "" {
			pageTemplate = defaultPageNumberTemplateName(names)
			flow.PageNumber.Template = pageTemplate
		}
		if len(flow.MainFlow) == 0 {
			flow.MainFlow = inferDefaultMainFlow(names, pageTemplate)
		}
	}
	if flow.PageNumber.Transformer == "" {
		flow.PageNumber.Transformer = defaultSectionTransformer
	}

	if len(flow.MainFlow) == 0 {
		return errors.New("flow must include at least one mainFlow section (or define at least one non-page template in HTML)")
	}

	for i := range flow.MainFlow {
		if strings.TrimSpace(flow.MainFlow[i].Transformer) == "" {
			flow.MainFlow[i].Transformer = defaultSectionTransformer
		}
	}

	return nil
}

func inferDefaultMainFlow(templateNames []string, pageTemplate string) []Section {
	if slices.Contains(templateNames, "doc") {
		return []Section{defaultMainFlowSection("doc")}
	}

	sections := make([]Section, 0, len(templateNames))
	for _, name := range templateNames {
		if name == pageTemplate {
			continue
		}
		sections = append(sections, defaultMainFlowSection(name))
	}
	return sections
}

func defaultMainFlowSection(templateName string) Section {
	return Section{
		Template:    templateName,
		Transformer: defaultSectionTransformer,
		Payload: PayloadConfig{
			IncludeSource: true,
		},
	}
}

func extractDefinedTemplateNames(htmlSources []string) ([]string, error) {
	parsedNames := make(map[string]struct{})
	orderedCandidates := make([]string, 0)
	for index, htmlSource := range htmlSources {
		names, candidates, err := parseTemplateSourceNames(index, htmlSource)
		if err != nil {
			return nil, err
		}
		for name := range names {
			parsedNames[name] = struct{}{}
		}
		orderedCandidates = append(orderedCandidates, candidates...)
	}
	return filterOrderedTemplateNames(orderedCandidates, parsedNames), nil
}

func parseTemplateSourceNames(index int, htmlSource string) (map[string]*parse.Tree, []string, error) {
	tree := parse.New(fmt.Sprintf("source-%d", index))
	tree.Mode = parse.SkipFuncCheck
	parsed := make(map[string]*parse.Tree)
	if _, err := tree.Parse(htmlSource, "{{", "}}", parsed); err != nil {
		return nil, nil, fmt.Errorf("failed to parse template source[%d]: %w", index, err)
	}
	matches := templateDefinePattern.FindAllStringSubmatch(htmlSource, -1)
	candidates := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) == 2 {
			candidates = append(candidates, match[1])
		}
	}
	return parsed, candidates, nil
}

func filterOrderedTemplateNames(candidates []string, parsedNames map[string]struct{}) []string {
	seen := make(map[string]struct{}, len(candidates))
	out := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		name := strings.TrimSpace(candidate)
		if name == "" {
			continue
		}
		if _, ok := parsedNames[name]; !ok {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func defaultPageNumberTemplateName(templateNames []string) string {
	for _, name := range templateNames {
		if name == "page-number" {
			return name
		}
	}
	for _, name := range templateNames {
		lower := strings.ToLower(name)
		if strings.Contains(lower, "page") && strings.Contains(lower, "number") {
			return name
		}
	}
	return "page-number"
}
