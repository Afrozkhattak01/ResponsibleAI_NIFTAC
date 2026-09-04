package pii

import (
	"errors"
	"strings"
	"testing"

	"ai-usage-monitor/agent/gazetteer"
)

type fakeGenerator struct {
	response  string
	err       error
	gotPrompt string
}

func (f *fakeGenerator) Generate(prompt string) (string, error) {
	f.gotPrompt = prompt
	if f.err != nil {
		return "", f.err
	}
	return f.response, nil
}

var testEntries = []gazetteer.Entry{
	{ListType: "department", Value: "Engineering", Description: "Builds the core product"},
	{ListType: "department", Value: "Finance", Description: "Manages budgets"},
	{ListType: "project", Value: "Project Nightingale"},
}

func TestBuildStage2PromptIncludesDepartmentsAndProjects(t *testing.T) {
	prompt := buildStage2Prompt("some candidate text", testEntries)

	if !strings.Contains(prompt, "Engineering") || !strings.Contains(prompt, "Builds the core product") {
		t.Errorf("expected prompt to include department name and description, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Project Nightingale") {
		t.Errorf("expected prompt to include project name, got:\n%s", prompt)
	}
	if !strings.Contains(prompt, "some candidate text") {
		t.Errorf("expected prompt to include the candidate text, got:\n%s", prompt)
	}
}

func TestEvaluateStage2ReturnsMatchedDepartment(t *testing.T) {
	gen := &fakeGenerator{response: "Engineering"}

	result, err := EvaluateStage2("the new hire joins the team next week", testEntries, gen)
	if err != nil {
		t.Fatalf("EvaluateStage2 failed: %v", err)
	}
	if !result.Matched || result.ListType != "department" || result.Value != "Engineering" {
		t.Errorf("unexpected result: %+v", result)
	}
}

func TestEvaluateStage2ReturnsMatchedProject(t *testing.T) {
	gen := &fakeGenerator{response: "Project Nightingale"}

	result, err := EvaluateStage2("timeline slipped again", testEntries, gen)
	if err != nil {
		t.Fatalf("EvaluateStage2 failed: %v", err)
	}
	if !result.Matched || result.ListType != "project" || result.Value != "Project Nightingale" {
		t.Errorf("unexpected result: %+v", result)
	}
}

func TestEvaluateStage2ReturnsNotMatchedOnNone(t *testing.T) {
	gen := &fakeGenerator{response: "none"}

	result, err := EvaluateStage2("just chatting about the weather", testEntries, gen)
	if err != nil {
		t.Fatalf("EvaluateStage2 failed: %v", err)
	}
	if result.Matched {
		t.Errorf("expected no match for 'none' response, got %+v", result)
	}
}

func TestEvaluateStage2HandlesModelAddingFillerText(t *testing.T) {
	gen := &fakeGenerator{response: "The answer is Finance."}

	result, err := EvaluateStage2("budget numbers for next quarter", testEntries, gen)
	if err != nil {
		t.Fatalf("EvaluateStage2 failed: %v", err)
	}
	if !result.Matched || result.Value != "Finance" {
		t.Errorf("expected a fallback substring match on Finance, got %+v", result)
	}
}

func TestEvaluateStage2ReturnsErrorWhenGeneratorFails(t *testing.T) {
	gen := &fakeGenerator{err: errors.New("ollama unreachable")}

	_, err := EvaluateStage2("some text", testEntries, gen)
	if err == nil {
		t.Fatal("expected an error when the generator fails, got nil")
	}
}
