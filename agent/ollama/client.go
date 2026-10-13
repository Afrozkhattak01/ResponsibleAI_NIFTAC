// Package ollama is a thin REST client for the local Ollama runtime
// (localhost:11434), shared by Module 1's discovery-assist classification
// and Module 2's Stage 2 zero-shot classification (SRS §2.2b/§2.3c) — no
// cloud calls, no per-token cost.
package ollama

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	baseURL    string
	model      string
	format     string
	httpClient *http.Client
}

func New(baseURL, model string) *Client {
	return &Client{
		baseURL:    baseURL,
		model:      model,
		httpClient: &http.Client{Timeout: 60 * time.Second}, // local CPU inference can be slow
	}
}

// WithJSONFormat returns a copy of c that asks Ollama to constrain the
// model's output to valid JSON. Small local models otherwise drift from
// the requested shape (e.g. `"confidence": high` with no quotes), which
// fails parsing and leaves the request to be retried forever. Only use it
// for prompts whose answer is a JSON object.
func (c *Client) WithJSONFormat() *Client {
	cp := *c
	cp.format = "json"
	return &cp
}

type generateRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	Stream bool   `json:"stream"`
	Format string `json:"format,omitempty"`
	// Think disables chain-of-thought output on models that support it
	// (e.g. Qwen3). Every caller here wants a single short answer or a
	// JSON object, never a reasoning preamble — harmless to send on a
	// model that doesn't support the option at all, since Ollama ignores
	// unknown request fields.
	Think bool `json:"think"`
}

type generateResponse struct {
	Response string `json:"response"`
}

// Generate sends a single-shot (non-streaming) prompt and returns the
// model's trimmed text response.
func (c *Client) Generate(prompt string) (string, error) {
	reqBody, err := json.Marshal(generateRequest{Model: c.model, Prompt: prompt, Stream: false, Format: c.format, Think: false})
	if err != nil {
		return "", fmt.Errorf("encoding generate request: %w", err)
	}

	req, err := http.NewRequest(http.MethodPost, c.baseURL+"/api/generate", bytes.NewReader(reqBody))
	if err != nil {
		return "", fmt.Errorf("building generate request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("calling Ollama at %s: %w", c.baseURL, err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("reading Ollama response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Ollama request failed with status %d: %s", resp.StatusCode, body)
	}

	var out generateResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("decoding Ollama response: %w", err)
	}
	return strings.TrimSpace(out.Response), nil
}
