package discovery

import (
	"errors"
	"strings"
	"testing"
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

func TestClassifyParsesAIProductVerdict(t *testing.T) {
	gen := &fakeGenerator{response: `{"is_ai_product": true, "category": "llm_chat", "product_name_guess": "ChatGPT", "confidence": "high"}`}

	got, err := Classify(Evidence{Name: "ChatGPT.exe", Publisher: "OpenAI"}, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if !got.IsAIProduct || got.Category != "llm_chat" || got.ProductNameGuess != "ChatGPT" || got.Confidence != "high" {
		t.Errorf("unexpected classification: %+v", got)
	}
	if !strings.Contains(gen.gotPrompt, "ChatGPT.exe") || !strings.Contains(gen.gotPrompt, "OpenAI") {
		t.Errorf("expected prompt to include evidence name and publisher, got:\n%s", gen.gotPrompt)
	}
}

func TestClassifyParsesNonAIProductVerdict(t *testing.T) {
	gen := &fakeGenerator{response: `{"is_ai_product": false, "category": "", "product_name_guess": "Notepad++", "confidence": "high"}`}

	got, err := Classify(Evidence{Name: "notepad++.exe"}, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if got.IsAIProduct {
		t.Errorf("expected IsAIProduct false, got %+v", got)
	}
}

func TestClassifyToleratesFilterTextAroundJSON(t *testing.T) {
	gen := &fakeGenerator{response: "Sure, here you go:\n{\"is_ai_product\": true, \"category\": \"coding_assistant\", \"product_name_guess\": \"Copilot\", \"confidence\": \"medium\"}\nHope that helps!"}

	got, err := Classify(Evidence{Name: "Copilot"}, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if !got.IsAIProduct || got.ProductNameGuess != "Copilot" {
		t.Errorf("unexpected classification: %+v", got)
	}
}

func TestClassifyFailsSafeToLowConfidenceForInvalidConfidenceValue(t *testing.T) {
	gen := &fakeGenerator{response: `{"is_ai_product": true, "category": "llm_chat", "product_name_guess": "X", "confidence": "extremely sure"}`}

	got, err := Classify(Evidence{Name: "X"}, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if got.Confidence != "low" {
		t.Errorf("expected an invalid confidence value to fail safe to low, got %q", got.Confidence)
	}
}

func TestClassifyReturnsErrorWhenGeneratorFails(t *testing.T) {
	gen := &fakeGenerator{err: errors.New("ollama unreachable")}

	_, err := Classify(Evidence{Name: "X"}, gen)
	if err == nil {
		t.Fatal("expected an error when the generator fails, got nil")
	}
}

func TestClassifyReturnsErrorForNoJSONObject(t *testing.T) {
	gen := &fakeGenerator{response: "I'm not sure what this is."}

	_, err := Classify(Evidence{Name: "X"}, gen)
	if err == nil {
		t.Fatal("expected an error when the response has no JSON object, got nil")
	}
}

func TestClassifyReturnsErrorForMalformedJSON(t *testing.T) {
	gen := &fakeGenerator{response: `{"is_ai_product": true, "category": }`}

	_, err := Classify(Evidence{Name: "X"}, gen)
	if err == nil {
		t.Fatal("expected an error for malformed JSON, got nil")
	}
}

func TestClassifyAcceptsUnquotedConfidence(t *testing.T) {
	gen := &fakeGenerator{response: `{"is_ai_product": false, "category": "", "product_name_guess": "Git", "confidence": high}`}

	c, err := Classify(Evidence{Name: "Git"}, gen)
	if err != nil {
		t.Fatalf("Classify failed: %v", err)
	}
	if c.Confidence != "high" || c.IsAIProduct {
		t.Errorf("unexpected classification: %+v", c)
	}
}

func TestProductNameKeepsGuessOnlyWhenPartOfInstalledName(t *testing.T) {
	cases := []struct{ installed, guess, want string }{
		{"Ollama version 0.40.0", "Ollama", "Ollama"},
		{"Kiro (User)", "AWS CodeComment", "Kiro (User)"},
		{"Cursor", "", "Cursor"},
	}
	for _, tc := range cases {
		got := ProductName(Evidence{Name: tc.installed}, Classification{ProductNameGuess: tc.guess})
		if got != tc.want {
			t.Errorf("ProductName(%q, %q) = %q, want %q", tc.installed, tc.guess, got, tc.want)
		}
	}
}
