package pii

import (
	"fmt"
	"strings"

	"ai-usage-monitor/agent/gazetteer"
)

// Generator is the seam to ollama.Client, so prompt-building and response
// parsing are testable without a real (slow, non-deterministic) LLM call.
type Generator interface {
	Generate(prompt string) (string, error)
}

type Stage2Result struct {
	Matched  bool
	ListType string // "department" | "project"
	Value    string
}

// EvaluateStage2 runs the zero-shot classification described in SRS
// §2.3c Stage 2: given the org's department/project context, the model
// names a department, a project, or "none".
func EvaluateStage2(text string, entries []gazetteer.Entry, gen Generator) (Stage2Result, error) {
	prompt := buildStage2Prompt(text, entries)
	raw, err := gen.Generate(prompt)
	if err != nil {
		return Stage2Result{}, fmt.Errorf("stage 2 classification: %w", err)
	}
	return parseStage2Response(raw, entries), nil
}

func buildStage2Prompt(text string, entries []gazetteer.Entry) string {
	var b strings.Builder
	b.WriteString("You are a data-loss-prevention classifier for an organization. ")
	b.WriteString("Given the text and the department/project context below, respond with EXACTLY ONE of: ")
	b.WriteString("a department name from the list, a project name from the list, or the single word \"none\". ")
	b.WriteString("Do not explain your answer.\n\n")

	if departments := gazetteer.FilterByListType(entries, "department"); len(departments) > 0 {
		b.WriteString("Departments:\n")
		for _, d := range departments {
			if d.Description != "" {
				fmt.Fprintf(&b, "- %s: %s\n", d.Value, d.Description)
			} else {
				fmt.Fprintf(&b, "- %s\n", d.Value)
			}
		}
		b.WriteString("\n")
	}

	if projects := gazetteer.FilterByListType(entries, "project"); len(projects) > 0 {
		b.WriteString("Projects:\n")
		for _, p := range projects {
			fmt.Fprintf(&b, "- %s\n", p.Value)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(&b, "Text: %q\n\nAnswer:", text)
	return b.String()
}

func parseStage2Response(raw string, entries []gazetteer.Entry) Stage2Result {
	cleaned := strings.Trim(strings.TrimSpace(raw), ".\"'")
	lower := strings.ToLower(cleaned)
	if lower == "" || lower == "none" {
		return Stage2Result{}
	}

	for _, e := range entries {
		if isClassifiable(e) && strings.EqualFold(e.Value, cleaned) {
			return Stage2Result{Matched: true, ListType: e.ListType, Value: e.Value}
		}
	}
	// Fall back to substring containment in case the model added filler
	// text despite instructions (e.g. "The answer is Finance.").
	for _, e := range entries {
		if isClassifiable(e) && strings.Contains(lower, strings.ToLower(e.Value)) {
			return Stage2Result{Matched: true, ListType: e.ListType, Value: e.Value}
		}
	}
	return Stage2Result{}
}

func isClassifiable(e gazetteer.Entry) bool {
	return e.ListType == "department" || e.ListType == "project"
}
