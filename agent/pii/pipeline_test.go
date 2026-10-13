package pii

import (
	"errors"
	"testing"

	"ai-usage-monitor/agent/gazetteer"
)

func TestClassifyFlagsClearPersonnelMatchWithHighSeverityNoStage2Call(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	gen := &fakeGenerator{response: "should not be called"}

	result, err := Classify("please review this with Jane Doe", entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}

	if !result.Flagged || result.Category != "personnel" || result.Severity != "High" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if gen.gotPrompt != "" {
		t.Error("expected Stage 2 not to be called for a clear Stage 1 match")
	}
}

func TestClassifyFlagsClearProjectMatchWithHighSeverity(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "project", Value: "Project Nightingale"}}
	gen := &fakeGenerator{response: "should not be called"}

	result, err := Classify("status update on Project Nightingale", entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if !result.Flagged || result.Category != "project" || result.Severity != "High" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestClassifyFlagsStage2ConfirmedDepartmentMatchWithMediumSeverity(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "department", Value: "Engineering"}}
	gen := &fakeGenerator{response: "Engineering"}

	result, err := Classify("the Engineering team owns this", entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if !result.Flagged || result.Category != "department" || result.Severity != "Medium" || result.Stage != "stage2" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestClassifyDiscardsDepartmentWordUsedInOrdinarySense(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "department", Value: "Research"}}
	gen := &fakeGenerator{response: "none"}

	result, err := Classify("Research says cheap flights to Dubai are best on Tuesdays", entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if result.Flagged {
		t.Fatalf("expected an ordinary use of a department name not to be flagged, got %+v", result)
	}
}

func TestClassifyEscalatesBorderlineMatchToStage2AndConfirms(t *testing.T) {
	// Stage 2's classification vocabulary is department/project labels only
	// (it never re-confirms a personnel name) — its role for a borderline
	// personnel match is corroborating that the surrounding text has real
	// organizational substance, not verifying the name itself.
	entries := []gazetteer.Entry{
		{ListType: "personnel", Value: "Ana Li"},
		{ListType: "department", Value: "Engineering"},
	}
	gen := &fakeGenerator{response: "Engineering"}

	result, err := Classify("can you check with Ana Wi about the rollout", entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if !result.Flagged || result.Category != "personnel" || result.Severity != "Medium" {
		t.Fatalf("expected a confirmed borderline personnel match at Medium severity, got %+v", result)
	}
	if gen.gotPrompt == "" {
		t.Error("expected Stage 2 to be called for a borderline Stage 1 match")
	}
}

func TestClassifyDiscardsBorderlineMatchWhenStage2SaysNone(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Ana Li"}}
	gen := &fakeGenerator{response: "none"}

	result, err := Classify("can you check with Ana Wi about the rollout", entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if result.Flagged {
		t.Fatalf("expected the borderline match to be discarded when Stage 2 says none, got %+v", result)
	}
}

func TestClassifyEscalatesSubstantiveUnmatchedTextToStage2(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "department", Value: "Engineering", Description: "Builds the core product"}}
	gen := &fakeGenerator{response: "Engineering"}

	longText := "we just finished a major internal review of our core product roadmap and infrastructure plans for next year"
	result, err := Classify(longText, entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if !result.Flagged || result.Category != "semantic" || result.Severity != "Medium" {
		t.Fatalf("expected a semantic-category flag at Medium severity, got %+v", result)
	}
	if gen.gotPrompt == "" {
		t.Error("expected Stage 2 to be called for substantive unmatched text")
	}
}

func TestClassifyDiscardsShortUnmatchedTextWithoutCallingStage2(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "department", Value: "Engineering"}}
	gen := &fakeGenerator{response: "should not be called"}

	result, err := Classify("what time is lunch", entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if result.Flagged {
		t.Fatalf("expected short benign text to be discarded, got %+v", result)
	}
	if gen.gotPrompt != "" {
		t.Error("expected Stage 2 not to be called for short unmatched text")
	}
}

func TestClassifyFlagsStructuredIDMatchWithHighSeverityNoStage2Call(t *testing.T) {
	matcher := NewStructuredIDMatcher([]gazetteer.StructuredIDPattern{{Label: "CNIC", Pattern: `\d{5}-\d{7}-\d`}})
	gen := &fakeGenerator{response: "should not be called"}

	result, err := Classify("here is my ID 12345-1234567-1 for the form", nil, matcher, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if !result.Flagged || result.Category != "structured_id" || result.Severity != "High" || result.Stage != "stage1" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if gen.gotPrompt != "" {
		t.Error("expected Stage 2 not to be called for a structured ID match")
	}
}

func TestClassifyStructuredIDMatchTakesPriorityOverGazetteerMatch(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	matcher := NewStructuredIDMatcher([]gazetteer.StructuredIDPattern{{Label: "CNIC", Pattern: `\d{5}-\d{7}-\d`}})
	gen := &fakeGenerator{}

	result, err := Classify("Jane Doe's ID is 12345-1234567-1", entries, matcher, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if result.Category != "structured_id" {
		t.Fatalf("expected structured_id to take priority, got %+v", result)
	}
}

func TestClassifyWithNilStructuredIDMatcherFallsThroughToGazetteer(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	gen := &fakeGenerator{response: "should not be called"}

	result, err := Classify("please review this with Jane Doe", entries, nil, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if !result.Flagged || result.Category != "personnel" {
		t.Fatalf("expected a nil matcher to fall through to gazetteer matching, got %+v", result)
	}
}

func TestClassifyPropagatesStage2Error(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Ana Li"}}
	gen := &fakeGenerator{err: errors.New("ollama unreachable")}

	_, err := Classify("can you check with Ana Wi about the rollout", entries, nil, gen)
	if err == nil {
		t.Fatal("expected Classify to propagate a Stage 2 error, got nil")
	}
}
