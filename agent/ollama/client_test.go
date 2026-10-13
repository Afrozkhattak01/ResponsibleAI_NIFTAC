package ollama

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGenerateSendsModelAndPromptAndReturnsResponse(t *testing.T) {
	var gotBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/generate" {
			t.Errorf("expected path /api/generate, got %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":    "llama3.2:3b",
			"response": "Engineering",
			"done":     true,
		})
	}))
	defer server.Close()

	c := New(server.URL, "llama3.2:3b")
	out, err := c.Generate("classify this text")
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	if out != "Engineering" {
		t.Errorf("expected response 'Engineering', got %q", out)
	}
	if gotBody["model"] != "llama3.2:3b" {
		t.Errorf("expected model llama3.2:3b, got %v", gotBody["model"])
	}
	if gotBody["prompt"] != "classify this text" {
		t.Errorf("expected prompt to be sent verbatim, got %v", gotBody["prompt"])
	}
	if gotBody["stream"] != false {
		t.Errorf("expected stream:false for a single-shot response, got %v", gotBody["stream"])
	}
}

func TestGenerateTrimsWhitespaceFromResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"response": "  none  \n"})
	}))
	defer server.Close()

	c := New(server.URL, "llama3.2:3b")
	out, err := c.Generate("classify this text")
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if out != "none" {
		t.Errorf("expected trimmed response 'none', got %q", out)
	}
}

func TestGenerateReturnsErrorOnServerFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(server.URL, "llama3.2:3b")
	_, err := c.Generate("classify this text")
	if err == nil {
		t.Fatal("expected an error for a 500 response, got nil")
	}
}

func TestGenerateReturnsErrorWhenOllamaUnreachable(t *testing.T) {
	c := New("http://127.0.0.1:1", "llama3.2:3b") // nothing listens here
	_, err := c.Generate("classify this text")
	if err == nil {
		t.Fatal("expected an error when Ollama is unreachable, got nil")
	}
}

func TestWithJSONFormatRequestsJSONOutput(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = nil
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]string{"response": "{}"})
	}))
	defer server.Close()

	base := New(server.URL, "llama3.2:3b")
	if _, err := base.WithJSONFormat().Generate("p"); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if body["format"] != "json" {
		t.Errorf("expected format=json, got %+v", body)
	}

	if _, err := base.Generate("p"); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if _, present := body["format"]; present {
		t.Errorf("expected the original client to stay plain-text, got %+v", body)
	}
}
