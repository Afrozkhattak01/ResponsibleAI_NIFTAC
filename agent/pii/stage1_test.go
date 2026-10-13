package pii

import (
	"testing"

	"ai-usage-monitor/agent/gazetteer"
)

func TestEvaluateClearMatchOnExactPersonnelName(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}

	matches := EvaluateStage1("please summarize notes for Jane Doe before Friday", entries)

	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d: %+v", len(matches), matches)
	}
	if matches[0].Tier != TierClear || matches[0].Value != "Jane Doe" || matches[0].ListType != "personnel" {
		t.Errorf("unexpected match: %+v", matches[0])
	}
}

func TestEvaluateBorderlineMatchOnNearMissName(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Ana Li"}}

	// "Ana Wi" differs from "Ana Li" by one character out of 6 -> ~0.83 similarity, inside the borderline band.
	matches := EvaluateStage1("can you check with Ana Wi about the rollout", entries)

	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d: %+v", len(matches), matches)
	}
	if matches[0].Tier != TierBorderline {
		t.Errorf("expected a borderline match, got tier %q (similarity %.2f)", matches[0].Tier, matches[0].Similarity)
	}
}

func TestEvaluateNoMatchForUnrelatedText(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}

	matches := EvaluateStage1("the weather today is sunny and warm", entries)

	if len(matches) != 0 {
		t.Fatalf("expected no matches for unrelated text, got %+v", matches)
	}
}

func TestEvaluateMatchesProjectCodenames(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "project", Value: "Project Nightingale"}}

	matches := EvaluateStage1("the timeline for Project Nightingale slipped a week", entries)

	if len(matches) != 1 || matches[0].ListType != "project" || matches[0].Tier != TierClear {
		t.Fatalf("expected a clear project match, got %+v", matches)
	}
}

func TestEvaluateDepartmentRequiresExactSubstring(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "department", Value: "Engineering"}}

	exact := EvaluateStage1("the Engineering team owns this", entries)
	if len(exact) != 1 || exact[0].Tier != TierBorderline {
		t.Fatalf("expected an exact department match escalated as borderline, got %+v", exact)
	}

	typoed := EvaluateStage1("the Enginering team owns this", entries)
	if len(typoed) != 0 {
		t.Fatalf("expected department matching to be exact-only (no fuzzy), got %+v", typoed)
	}
}

func TestEvaluateIsCaseInsensitive(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}

	matches := EvaluateStage1("a note about jane doe", entries)

	if len(matches) != 1 || matches[0].Tier != TierClear {
		t.Fatalf("expected a case-insensitive clear match, got %+v", matches)
	}
}

func TestEvaluateWithEmptyGazetteerReturnsNoMatches(t *testing.T) {
	matches := EvaluateStage1("Jane Doe works on Project Nightingale", nil)
	if len(matches) != 0 {
		t.Fatalf("expected no matches with an empty gazetteer, got %+v", matches)
	}
}

func TestEvaluateReturnsBestMatchPerEntryNotDuplicates(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}

	// "Jane Doe" appears twice; only one match should be reported for this entry.
	matches := EvaluateStage1("Jane Doe met with Jane Doe's manager", entries)

	if len(matches) != 1 {
		t.Fatalf("expected exactly 1 match (deduped per entry), got %d: %+v", len(matches), matches)
	}
}

func TestEvaluateDepartmentMatchesWholeWordsOnly(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "department", Value: "Finance"}}

	if got := EvaluateStage1("we refinanced the loan", entries); len(got) != 0 {
		t.Fatalf("expected no match inside another word, got %+v", got)
	}
	if got := EvaluateStage1("ask Finance, please", entries); len(got) != 1 {
		t.Fatalf("expected a whole-word match despite punctuation, got %+v", got)
	}
}

func TestEvaluateIgnoresPunctuationAroundWords(t *testing.T) {
	entries := []gazetteer.Entry{
		{ListType: "project", Value: "Raven"},
		{ListType: "personnel", Value: "Zainab Ahmed"},
	}

	matches := EvaluateStage1("What is the deadline for Raven? Ask Zainab Ahmed.", entries)
	if len(matches) != 2 {
		t.Fatalf("expected both entries to match, got %+v", matches)
	}
	for _, m := range matches {
		if m.Tier != TierClear || m.Similarity != 1.0 {
			t.Errorf("expected an exact clear match for %q, got %+v", m.Value, m)
		}
	}
}

func TestEvaluateDepartmentMatchIsCaseSensitive(t *testing.T) {
	entries := []gazetteer.Entry{
		{ListType: "department", Value: "Research"},
		{ListType: "department", Value: "IT"},
	}

	if got := EvaluateStage1("can you research cheap flights, is it done", entries); len(got) != 0 {
		t.Fatalf("expected everyday words not to match department names, got %+v", got)
	}
	if got := EvaluateStage1("ask the Research team and IT", entries); len(got) != 2 {
		t.Fatalf("expected both department names to match, got %+v", got)
	}
}
