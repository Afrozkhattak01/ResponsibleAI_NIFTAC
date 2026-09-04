package pii

import (
	"strings"

	"ai-usage-monitor/agent/gazetteer"
)

// substantiveWordThreshold is the "long/substantive" cutoff from SRS
// §2.3c Stage 2 rule (b): text at or above this length escalates to
// semantic classification even without a Stage 1 lexical hit.
const substantiveWordThreshold = 15

type Result struct {
	Flagged  bool
	Category string // "personnel" | "project" | "department" | "structured_id" | "semantic"
	Severity string // "High" | "Medium"
	Snippet  string
	Stage    string // "stage1" (clear lexical hit) | "stage2" (LLM-confirmed)
}

// Classify runs the full two-stage pipeline (SRS §2.3c) on one piece of
// captured input: a structured ID regex match is checked first (TRD §3.1
// — deterministic, no ambiguity to resolve), then Stage 1 gazetteer
// matching resolves clear hits/misses instantly; a borderline Stage 1
// match or substantive unmatched text escalates to Stage 2 for
// confirmation. Nothing is flagged — and Stage 2 is never called — for
// short, unmatched, benign text.
func Classify(text string, entries []gazetteer.Entry, structuredID *StructuredIDMatcher, gen Generator) (Result, error) {
	if structuredID.Match(text) {
		return Result{Flagged: true, Category: "structured_id", Severity: "High", Snippet: text, Stage: "stage1"}, nil
	}

	stage1 := EvaluateStage1(text, entries)

	if clear := bestOfTier(stage1, TierClear); clear != nil {
		severity := "High"
		if clear.ListType == "department" {
			severity = "Medium" // FR3.4: department matches score Medium, not High
		}
		return Result{Flagged: true, Category: clear.ListType, Severity: severity, Snippet: text, Stage: "stage1"}, nil
	}

	borderline := bestOfTier(stage1, TierBorderline)
	substantive := len(strings.Fields(text)) >= substantiveWordThreshold
	if borderline == nil && !substantive {
		return Result{}, nil
	}

	stage2, err := EvaluateStage2(text, entries, gen)
	if err != nil {
		return Result{}, err
	}
	if !stage2.Matched {
		return Result{}, nil
	}

	category := "semantic" // substantive-text path: a semantic association, not a lexical match
	if borderline != nil {
		category = borderline.ListType // confirmed near-miss keeps its original personnel/project category
	}
	return Result{Flagged: true, Category: category, Severity: "Medium", Snippet: text, Stage: "stage2"}, nil
}

func bestOfTier(matches []Stage1Match, tier Tier) *Stage1Match {
	var best *Stage1Match
	for i, m := range matches {
		if m.Tier != tier {
			continue
		}
		if best == nil || m.Similarity > best.Similarity {
			best = &matches[i]
		}
	}
	return best
}
