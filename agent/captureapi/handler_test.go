package captureapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"ai-usage-monitor/agent/gazetteer"
	"ai-usage-monitor/agent/pii"
)

var errGeneratorDown = errors.New("ollama unreachable")

type fakeGenerator struct {
	response string
	err      error
}

func (f fakeGenerator) Generate(prompt string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.response, nil
}

const testToken = "test-shared-secret"

func newTestHandler(localAllowed, browserAllowed map[string]bool, entries []gazetteer.Entry, gen pii.Generator) (*Handler, *[]FlaggedEvent) {
	var flagged []FlaggedEvent
	h := &Handler{
		Entries:             func() []gazetteer.Entry { return entries },
		Generator:           gen,
		AllowedLocalTools:   func() map[string]bool { return localAllowed },
		AllowedBrowserTools: func() map[string]bool { return browserAllowed },
		OnFlagged: func(e FlaggedEvent) {
			flagged = append(flagged, e)
		},
		Token: testToken,
	}
	return h, &flagged
}

func post(t *testing.T, h *Handler, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshaling request body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/capture", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestCaptureFlagsStructuredIDMatchAndInvokesCallback(t *testing.T) {
	h, flagged := newTestHandler(map[string]bool{"Ollama": true}, nil, nil, fakeGenerator{})
	h.StructuredIDMatcher = func() *pii.StructuredIDMatcher {
		return pii.NewStructuredIDMatcher([]gazetteer.StructuredIDPattern{{Label: "CNIC", Pattern: `\d{5}-\d{7}-\d`}})
	}

	rec := post(t, h, map[string]string{"engine": "local_ai", "ai_tool": "Ollama", "text": "my ID is 12345-1234567-1"})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(*flagged) != 1 || (*flagged)[0].Category != "structured_id" {
		t.Fatalf("expected a structured_id match, got %+v", *flagged)
	}
}

func TestCaptureWithNoStructuredIDMatcherConfiguredStillWorks(t *testing.T) {
	// Handler.StructuredIDMatcher is nil unless main.go wires it up — must
	// not panic, and must fall through to normal gazetteer matching.
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	h, flagged := newTestHandler(map[string]bool{"Ollama": true}, nil, entries, fakeGenerator{})

	rec := post(t, h, map[string]string{"engine": "local_ai", "ai_tool": "Ollama", "text": "notes for Jane Doe"})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(*flagged) != 1 || (*flagged)[0].Category != "personnel" {
		t.Fatalf("expected a personnel match via gazetteer fallback, got %+v", *flagged)
	}
}

func TestCaptureFlagsClearMatchAndInvokesCallback(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	h, flagged := newTestHandler(map[string]bool{"Ollama": true}, nil, entries, fakeGenerator{})

	rec := post(t, h, map[string]string{"engine": "local_ai", "ai_tool": "Ollama", "text": "notes for Jane Doe"})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]bool
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if !resp["flagged"] {
		t.Errorf("expected flagged:true in response, got %s", rec.Body.String())
	}
	if len(*flagged) != 1 || (*flagged)[0].Category != "personnel" || (*flagged)[0].DetectionStage != "stage1" {
		t.Fatalf("expected OnFlagged to be called with a stage1 personnel match, got %+v", *flagged)
	}
}

func TestCaptureReturnsNotFlaggedForBenignText(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	h, flagged := newTestHandler(map[string]bool{"Ollama": true}, nil, entries, fakeGenerator{})

	rec := post(t, h, map[string]string{"engine": "local_ai", "ai_tool": "Ollama", "text": "what time is lunch"})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp map[string]bool
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["flagged"] {
		t.Errorf("expected flagged:false for benign text, got %s", rec.Body.String())
	}
	if len(*flagged) != 0 {
		t.Errorf("expected OnFlagged not to be called for benign text, got %+v", *flagged)
	}
}

func TestCaptureRejectsLocalAiToolNotConfirmedByDiscovery(t *testing.T) {
	// FR2.1 enforcement for the Local AI Engine: a caller can't relay text
	// for a desktop tool Module 1 hasn't confirmed present.
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	h, flagged := newTestHandler(map[string]bool{"Ollama": true}, nil, entries, fakeGenerator{})

	rec := post(t, h, map[string]string{"engine": "local_ai", "ai_tool": "SomeRandomApp", "text": "notes for Jane Doe"})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for an unconfirmed tool, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(*flagged) != 0 {
		t.Errorf("expected OnFlagged not to be called for a rejected tool, got %+v", *flagged)
	}
}

func TestCaptureAllowsBrowserToolFromStaticAllowlistRegardlessOfDesktopDiscovery(t *testing.T) {
	// Browser-based AI tools (e.g. chat.openai.com) never show up in
	// Module 1's desktop process/app discovery, so engine=browser must be
	// validated against a separate, static allowlist — not the live
	// desktop-discovered set (which is deliberately left empty here).
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	h, flagged := newTestHandler(map[string]bool{}, map[string]bool{"ChatGPT": true}, entries, fakeGenerator{})

	rec := post(t, h, map[string]string{"engine": "browser", "ai_tool": "ChatGPT", "text": "notes for Jane Doe"})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(*flagged) != 1 {
		t.Fatalf("expected the browser-sourced event to be flagged, got %+v", *flagged)
	}
}

func TestCaptureRejectsBrowserToolNotOnAllowlist(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	h, flagged := newTestHandler(nil, map[string]bool{"ChatGPT": true}, entries, fakeGenerator{})

	rec := post(t, h, map[string]string{"engine": "browser", "ai_tool": "SomeRandomSite", "text": "notes for Jane Doe"})

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for a browser tool not on the allowlist, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(*flagged) != 0 {
		t.Errorf("expected OnFlagged not to be called for a rejected tool, got %+v", *flagged)
	}
}

func TestCaptureRejectsInvalidEngine(t *testing.T) {
	h, _ := newTestHandler(map[string]bool{"Ollama": true}, nil, nil, fakeGenerator{})

	rec := post(t, h, map[string]string{"engine": "not-a-real-engine", "ai_tool": "Ollama", "text": "hello"})

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for an invalid engine, got %d", rec.Code)
	}
}

func TestCaptureRejectsMalformedJSON(t *testing.T) {
	h, _ := newTestHandler(map[string]bool{"Ollama": true}, nil, nil, fakeGenerator{})

	req := httptest.NewRequest(http.MethodPost, "/capture", bytes.NewReader([]byte("{not json")))
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed JSON, got %d", rec.Code)
	}
}

func TestCaptureRejectsNonPostMethod(t *testing.T) {
	h, _ := newTestHandler(map[string]bool{"Ollama": true}, nil, nil, fakeGenerator{})

	req := httptest.NewRequest(http.MethodGet, "/capture", nil)
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for a non-POST request, got %d", rec.Code)
	}
}

func TestCaptureRejectsRequestWithNoAuthorizationHeader(t *testing.T) {
	// Security Gate Checklist: the local capture API must require a shared
	// secret, not just be an open localhost port — an unauthenticated local
	// request must be rejected before any capture logic runs.
	h, flagged := newTestHandler(map[string]bool{"Ollama": true}, nil, nil, fakeGenerator{})

	raw, _ := json.Marshal(map[string]string{"engine": "local_ai", "ai_tool": "Ollama", "text": "notes for Jane Doe"})
	req := httptest.NewRequest(http.MethodPost, "/capture", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for a request with no Authorization header, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(*flagged) != 0 {
		t.Errorf("expected OnFlagged not to be called for an unauthenticated request, got %+v", *flagged)
	}
}

func TestCaptureRejectsRequestWithWrongToken(t *testing.T) {
	h, _ := newTestHandler(map[string]bool{"Ollama": true}, nil, nil, fakeGenerator{})

	raw, _ := json.Marshal(map[string]string{"engine": "local_ai", "ai_tool": "Ollama", "text": "notes for Jane Doe"})
	req := httptest.NewRequest(http.MethodPost, "/capture", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer wrong-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for a request with an incorrect token, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCaptureRejectsWhenHandlerTokenUnconfigured(t *testing.T) {
	// A misconfigured agent (empty Token) must fail closed, never open.
	h, _ := newTestHandler(map[string]bool{"Ollama": true}, nil, nil, fakeGenerator{})
	h.Token = ""

	raw, _ := json.Marshal(map[string]string{"engine": "local_ai", "ai_tool": "Ollama", "text": "notes for Jane Doe"})
	req := httptest.NewRequest(http.MethodPost, "/capture", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+testToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when the handler has no configured token, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestCaptureFailsOpenWhenStage2GeneratorErrors(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "department", Value: "Engineering", Description: "core product"}}
	h, flagged := newTestHandler(map[string]bool{"Ollama": true}, nil, entries, fakeGenerator{err: errGeneratorDown})

	longText := "we spent the whole afternoon reviewing plans for the next major internal rollout across every team"
	rec := post(t, h, map[string]string{"engine": "local_ai", "ai_tool": "Ollama", "text": longText})

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 (fail-open) when Stage 2 errors, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]bool
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["flagged"] {
		t.Errorf("expected flagged:false when Stage 2 errors (fail open), got %s", rec.Body.String())
	}
	if len(*flagged) != 0 {
		t.Errorf("expected OnFlagged not to be called when Stage 2 errors, got %+v", *flagged)
	}
}

func TestCaptureSkipsInspectionWhenMonitoringDisabledForEngine(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}}
	h, flagged := newTestHandler(nil, map[string]bool{"ChatGPT": true}, entries, fakeGenerator{})
	h.Enabled = func(engine string) bool { return engine != "browser" }

	rec := post(t, h, map[string]string{"engine": "browser", "ai_tool": "ChatGPT", "text": "notes for Jane Doe"})

	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"flagged":false`)) {
		t.Fatalf("expected 200 not flagged, got %d %s", rec.Code, rec.Body.String())
	}
	if len(*flagged) != 0 {
		t.Fatalf("expected no flagged event while monitoring is disabled, got %+v", *flagged)
	}
}

func TestCaptureCountsStage2FailuresItReportsAsNotFlagged(t *testing.T) {
	entries := []gazetteer.Entry{{ListType: "department", Value: "Engineering"}}
	h, _ := newTestHandler(nil, map[string]bool{"ChatGPT": true}, entries, fakeGenerator{err: errGeneratorDown})
	failures := 0
	h.OnStage2Failure = func() { failures++ }

	rec := post(t, h, map[string]string{"engine": "browser", "ai_tool": "ChatGPT", "text": "ask the Engineering team"})

	if rec.Code != http.StatusOK || failures != 1 {
		t.Fatalf("expected one counted Stage 2 failure, got status %d, failures %d", rec.Code, failures)
	}
}
