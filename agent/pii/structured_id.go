package pii

import (
	"regexp"

	"ai-usage-monitor/agent/gazetteer"
)

// StructuredIDMatcher holds pre-compiled org-specific structured ID
// patterns (TRD §3.1, e.g. a CNIC-style regex), so capture requests don't
// pay regex-compilation cost on every call — only once per gazetteer sync.
type StructuredIDMatcher struct {
	compiled []*regexp.Regexp
}

// NewStructuredIDMatcher compiles patterns, silently skipping any that
// don't compile. The server already validates patterns are valid regex at
// submission time (backend/models.py's StructuredIdPatternIn); a
// malformed pattern reaching here would be a defense-in-depth edge case,
// not the expected path — skipping it just means that one org-specific
// pattern doesn't match locally, not that the agent crashes.
func NewStructuredIDMatcher(patterns []gazetteer.StructuredIDPattern) *StructuredIDMatcher {
	m := &StructuredIDMatcher{}
	for _, p := range patterns {
		re, err := regexp.Compile(p.Pattern)
		if err != nil {
			continue
		}
		m.compiled = append(m.compiled, re)
	}
	return m
}

// Match reports whether text matches any configured structured ID pattern.
// A nil matcher (no patterns synced yet) never matches.
func (m *StructuredIDMatcher) Match(text string) bool {
	if m == nil {
		return false
	}
	for _, re := range m.compiled {
		if re.MatchString(text) {
			return true
		}
	}
	return false
}
