// Package pii implements Module 2's two-stage detection pipeline (SRS
// §2.3c): Stage 1 gazetteer/fuzzy match runs on all captured input; Stage
// 2 (see stage2.go) escalates only borderline or substantive unmatched
// text to a local LLM.
package pii

import (
	"strings"
	"unicode"

	"ai-usage-monitor/agent/gazetteer"
)

type Tier string

const (
	TierClear      Tier = "clear"      // similarity >= clearThreshold: flag immediately, no Stage 2 call needed
	TierBorderline Tier = "borderline" // similarity in [borderlineLow, clearThreshold): escalate to Stage 2
)

const (
	clearThreshold = 0.85
	borderlineLow  = 0.60
)

type Stage1Match struct {
	ListType   string // "personnel" | "project" | "department"
	Value      string // the matched gazetteer entry
	Similarity float64
	Tier       Tier
}

// EvaluateStage1 scans text against the gazetteer: personnel and project
// entries are fuzzy-matched (SRS: "catching typos, partial mentions, and
// minor variations"), department entries are exact whole-word matched only
// ("direct match against department name list" — no fuzzy tier).
//
// Department names are often ordinary words ("Research", "Operations", "IT"),
// so two guards keep everyday text from being flagged:
//   - the match is case-sensitive, because a department is a proper noun:
//     "the Research team" matches, "can you research flights" and "is it
//     done" (for "IT") do not;
//   - a hit is borderline, never clear, so Stage 2 still confirms the text is
//     about the organization (e.g. a sentence that merely starts with
//     "Research").
//
// The Similarity sits at the bottom of the borderline band so a fuzzy
// personnel/project near-miss in the same text keeps its more specific
// category.
func EvaluateStage1(text string, entries []gazetteer.Entry) []Stage1Match {
	var matches []Stage1Match

	for _, entry := range entries {
		if entry.ListType == "department" {
			if containsWords(text, entry.Value, true) {
				matches = append(matches, Stage1Match{
					ListType: entry.ListType, Value: entry.Value, Similarity: borderlineLow, Tier: TierBorderline,
				})
			}
			continue
		}

		similarity := bestWindowSimilarity(text, entry.Value)
		switch {
		case similarity >= clearThreshold:
			matches = append(matches, Stage1Match{entry.ListType, entry.Value, similarity, TierClear})
		case similarity >= borderlineLow:
			matches = append(matches, Stage1Match{entry.ListType, entry.Value, similarity, TierBorderline})
		}
	}

	return matches
}

// bestWindowSimilarity slides a window the same word-length as target
// across text's tokens and returns the highest similarity found, so a
// multi-word gazetteer entry (e.g. "Jane Doe") can be found anywhere
// inside a longer sentence rather than requiring text to equal it exactly.
func bestWindowSimilarity(text, target string) float64 {
	tokens := words(text)
	targetWords := words(target)
	windowSize := len(targetWords)
	if windowSize == 0 || len(tokens) < windowSize {
		return 0
	}

	best := 0.0
	for i := 0; i+windowSize <= len(tokens); i++ {
		window := strings.Join(tokens[i:i+windowSize], " ")
		if s := Similarity(window, target); s > best {
			best = s
		}
	}
	return best
}

// words splits text on whitespace and trims punctuation from each word's
// ends, so "Raven?" or "Ahmed," compare as "Raven" and "Ahmed" — otherwise
// the stray character alone costs enough similarity to push an exact
// mention below the clear threshold. Inner punctuation ("O'Brien") is kept.
func words(text string) []string {
	fields := strings.Fields(text)
	out := fields[:0]
	for _, f := range fields {
		if w := strings.TrimFunc(f, unicode.IsPunct); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// containsWords reports whether phrase appears in text as a run of whole
// words, so "Finance" matches "the Finance team" but not "refinanced".
func containsWords(text, phrase string, caseSensitive bool) bool {
	tokens, target := words(text), words(phrase)
	if len(target) == 0 {
		return false
	}
	want := strings.Join(target, " ")
	for i := 0; i+len(target) <= len(tokens); i++ {
		got := strings.Join(tokens[i:i+len(target)], " ")
		if got == want || (!caseSensitive && strings.EqualFold(got, want)) {
			return true
		}
	}
	return false
}

// Similarity returns a normalized [0,1] score based on Levenshtein edit
// distance: 1.0 means identical (case-insensitive), 0.0 means completely
// dissimilar.
func Similarity(a, b string) float64 {
	a, b = strings.ToLower(a), strings.ToLower(b)
	if a == b {
		return 1.0
	}
	maxLen := max(len([]rune(a)), len([]rune(b)))
	if maxLen == 0 {
		return 1.0
	}
	return 1.0 - float64(levenshtein(a, b))/float64(maxLen)
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)

	for j := range prev {
		prev[j] = j
	}

	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}
