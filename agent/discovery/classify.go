package discovery

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Generator is the seam to ollama.Client (mirrors pii.Generator), so
// prompt-building and response parsing are testable without a real LLM call.
type Generator interface {
	Generate(prompt string) (string, error)
}

// Classification is the zero-shot verdict for one piece of Evidence — the
// list-free replacement for matching against a static signature list
// (SRS §2.2b "genius discovery"; confirmed architectural decision to drop
// signature-list discovery in favor of evidence + local-LLM classification).
type Classification struct {
	IsAIProduct      bool
	Category         string
	ProductNameGuess string
	Confidence       string // "high" | "medium" | "low"
}

var allowedConfidence = map[string]bool{"high": true, "medium": true, "low": true}

var jsonObject = regexp.MustCompile(`(?s)\{.*\}`)

// bareConfidence matches a confidence label the model left unquoted
// (`"confidence": high`), which small local models do often enough that
// rejecting it would leave those apps unclassified on every tick.
var bareConfidence = regexp.MustCompile(`("confidence"\s*:\s*)(high|medium|low)\b`)

// Classify asks the local model whether the evidence describes an AI
// product (an LLM chat client, AI coding assistant, AI image/video
// generator, etc.). On any failure to call or parse the model's response,
// it returns an error and a zero-value Classification — callers must treat
// that as "not classified this round" and retry later, never as a
// negative verdict, so a transient Ollama outage can't silently mislabel a
// real AI tool as not-AI in the fleet-wide catalog.
func Classify(ev Evidence, gen Generator) (Classification, error) {
	raw, err := gen.Generate(buildClassifyPrompt(ev))
	if err != nil {
		return Classification{}, fmt.Errorf("discovery classification: %w", err)
	}
	return parseClassification(raw)
}

func buildClassifyPrompt(ev Evidence) string {
	var b strings.Builder
	b.WriteString("You are classifying a desktop application installed on an employee's work computer. ")
	b.WriteString("Decide whether it is an AI product: an LLM chat client, an AI coding assistant, an AI ")
	b.WriteString("image/video/audio generator, or a similar generative-AI tool. Ordinary productivity, ")
	b.WriteString("system, or utility software is not an AI product even if its marketing mentions AI features.\n\n")
	fmt.Fprintf(&b, "Application name: %s\n", ev.Name)
	if ev.Publisher != "" {
		fmt.Fprintf(&b, "Publisher: %s\n", ev.Publisher)
	}
	b.WriteString("\nRespond with ONLY a JSON object with exactly these keys:\n")
	b.WriteString(`  "is_ai_product": true or false` + "\n")
	b.WriteString(`  "category": a short category label (e.g. "llm_chat", "coding_assistant", "image_generation"), or "" if not an AI product` + "\n")
	b.WriteString(`  "product_name_guess": your best guess at the product's proper name` + "\n")
	b.WriteString(`  "confidence": exactly one of high, medium, low` + "\n")
	b.WriteString("No other text, no markdown fences.")
	return b.String()
}

func parseClassification(raw string) (Classification, error) {
	match := jsonObject.FindString(raw)
	if match == "" {
		return Classification{}, fmt.Errorf("discovery classification: model returned no JSON object: %.200s", raw)
	}

	match = bareConfidence.ReplaceAllString(match, `$1"$2"`)

	var parsed struct {
		IsAIProduct      bool   `json:"is_ai_product"`
		Category         string `json:"category"`
		ProductNameGuess string `json:"product_name_guess"`
		Confidence       string `json:"confidence"`
	}
	if err := json.Unmarshal([]byte(match), &parsed); err != nil {
		return Classification{}, fmt.Errorf("discovery classification: malformed JSON: %.200s", raw)
	}

	confidence := strings.ToLower(strings.TrimSpace(parsed.Confidence))
	if !allowedConfidence[confidence] {
		confidence = "low" // fail safe to the least-trusted label rather than reject the whole classification
	}

	return Classification{
		IsAIProduct:      parsed.IsAIProduct,
		Category:         strings.TrimSpace(parsed.Category),
		ProductNameGuess: strings.TrimSpace(parsed.ProductNameGuess),
		Confidence:       confidence,
	}, nil
}

// ProductName picks the name to report for a classified app. The model's
// guess is only trusted when it is part of the installer's own display name
// (e.g. "Ollama" for "Ollama version 0.40.0"); otherwise the guess may be
// invented (a model once named Kiro "AWS CodeComment"), so the real
// installed name is reported instead.
func ProductName(ev Evidence, c Classification) string {
	guess := strings.TrimSpace(c.ProductNameGuess)
	if guess != "" && strings.Contains(strings.ToLower(ev.Name), strings.ToLower(guess)) {
		return guess
	}
	if ev.Name != "" {
		return ev.Name
	}
	return guess
}
