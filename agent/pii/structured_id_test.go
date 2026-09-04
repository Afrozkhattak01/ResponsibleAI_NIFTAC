package pii

import (
	"testing"

	"ai-usage-monitor/agent/gazetteer"
)

func TestStructuredIDMatcherMatchesConfiguredPattern(t *testing.T) {
	m := NewStructuredIDMatcher([]gazetteer.StructuredIDPattern{{Label: "CNIC", Pattern: `\d{5}-\d{7}-\d`}})

	if !m.Match("my ID is 12345-1234567-1") {
		t.Error("expected a match for a valid CNIC-shaped string")
	}
}

func TestStructuredIDMatcherReturnsFalseForNonMatchingText(t *testing.T) {
	m := NewStructuredIDMatcher([]gazetteer.StructuredIDPattern{{Label: "CNIC", Pattern: `\d{5}-\d{7}-\d`}})

	if m.Match("just a normal sentence") {
		t.Error("expected no match for unrelated text")
	}
}

func TestStructuredIDMatcherChecksAllConfiguredPatterns(t *testing.T) {
	m := NewStructuredIDMatcher([]gazetteer.StructuredIDPattern{
		{Label: "CNIC", Pattern: `\d{5}-\d{7}-\d`},
		{Label: "Employee ID", Pattern: `EMP-\d{6}`},
	})

	if !m.Match("badge EMP-004821 lost") {
		t.Error("expected a match against the second configured pattern")
	}
}

func TestStructuredIDMatcherSkipsInvalidPatternWithoutPanicking(t *testing.T) {
	m := NewStructuredIDMatcher([]gazetteer.StructuredIDPattern{
		{Label: "Bad", Pattern: "("}, // invalid regex — server validates, but defense in depth here
		{Label: "Good", Pattern: `EMP-\d{6}`},
	})

	if !m.Match("badge EMP-004821 lost") {
		t.Error("expected the valid pattern to still match despite an invalid sibling pattern")
	}
}

func TestStructuredIDMatcherOnNilMatcherNeverMatches(t *testing.T) {
	var m *StructuredIDMatcher
	if m.Match("12345-1234567-1") {
		t.Error("expected a nil matcher to never match")
	}
}

func TestStructuredIDMatcherWithNoPatternsNeverMatches(t *testing.T) {
	m := NewStructuredIDMatcher(nil)
	if m.Match("12345-1234567-1") {
		t.Error("expected a matcher with no patterns to never match")
	}
}
