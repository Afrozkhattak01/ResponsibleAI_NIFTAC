// Package captureapi is the agent's local-only HTTP surface (SRS §2.3a,
// Implementation Guide §5.5): any capture source — the browser extension
// today, and any future local-app capture mechanism — relays candidate
// text here. It never listens beyond 127.0.0.1 (wired in main.go) and
// enforces FR2.1 ("not a general keylogger") by rejecting any AI tool
// name Module 1 hasn't already confirmed present on this endpoint.
package captureapi

import (
	"crypto/subtle"
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"ai-usage-monitor/agent/gazetteer"
	"ai-usage-monitor/agent/pii"
)

// FlaggedEvent is what OnFlagged receives when Classify flags candidate text.
type FlaggedEvent struct {
	Engine         string
	AiTool         string
	Category       string
	Severity       string
	Snippet        string
	DetectionStage string
}

type Handler struct {
	// Entries returns the current gazetteer snapshot (refreshed periodically elsewhere).
	Entries func() []gazetteer.Entry
	// StructuredIDMatcher returns the current compiled structured ID
	// pattern matcher (refreshed alongside Entries; may return nil before
	// the first successful gazetteer sync).
	StructuredIDMatcher func() *pii.StructuredIDMatcher
	// Generator is the Stage 2 classifier (an *ollama.Client in production).
	Generator pii.Generator
	// AllowedLocalTools returns the set of AI tool names Module 1
	// currently confirms are running as desktop processes/apps on this
	// endpoint — the FR2.1 scoping enforcement point for engine=local_ai.
	AllowedLocalTools func() map[string]bool
	// AllowedBrowserTools returns the set of known browser-based AI tool
	// names (SRS §2.3a's AI-domain allowlist). Browser-sourced tools
	// never appear in desktop discovery, so they can't be validated
	// against AllowedLocalTools; the real scoping boundary for the
	// Browser Engine is the extension's own host_permissions restricting
	// which domains it runs on at all — this is a static defense-in-depth
	// check, not the primary guarantee.
	AllowedBrowserTools func() map[string]bool
	// OnFlagged is invoked once for each flagged event (wired to
	// sendPiiEvent in main.go).
	OnFlagged func(FlaggedEvent)
	// OnStage2Failure is called each time a prompt couldn't get its Stage 2
	// check (local LLM down or erroring) and was therefore reported as not
	// flagged. The agent counts these and reports them on its heartbeat.
	OnStage2Failure func()
	// Enabled reports whether monitoring is currently switched on for an
	// engine ("browser" or "local_ai"), per the admin's Configuration page
	// toggles. When it reports false the text is not inspected at all and
	// the caller gets {"flagged": false}. A nil Enabled means always on.
	Enabled func(engine string) bool
	// Token authenticates callers of this localhost API (Security Gate
	// Checklist: an open localhost port could otherwise be called by any
	// other local process on the machine). Callers send it as a Bearer
	// token; the browser extension receives it via Chrome managed storage
	// policy. A request with a missing or wrong token is rejected before
	// any capture logic runs.
	Token string
}

type captureRequest struct {
	Engine string `json:"engine"`
	AiTool string `json:"ai_tool"`
	Text   string `json:"text"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !isAuthorized(r, h.Token) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req captureRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "malformed request body", http.StatusBadRequest)
		return
	}
	var allowed map[string]bool
	switch req.Engine {
	case "local_ai":
		allowed = h.AllowedLocalTools()
	case "browser":
		allowed = h.AllowedBrowserTools()
	default:
		http.Error(w, "engine must be 'browser' or 'local_ai'", http.StatusBadRequest)
		return
	}

	if !allowed[req.AiTool] {
		http.Error(w, "ai_tool is not a recognized AI tool for this engine", http.StatusForbidden)
		return
	}

	if h.Enabled != nil && !h.Enabled(req.Engine) {
		writeFlagged(w, false)
		return
	}

	entries := h.Entries()
	var matcher *pii.StructuredIDMatcher
	if h.StructuredIDMatcher != nil {
		matcher = h.StructuredIDMatcher()
	}
	result, err := pii.Classify(req.Text, entries, matcher, h.Generator)
	if err != nil {
		// Fail open: v1 is detect-only, so a Stage 2 outage should never
		// block the caller — just log it and report nothing flagged.
		log.Printf("stage 2 classification failed, treating as not flagged: %v", err)
		if h.OnStage2Failure != nil {
			h.OnStage2Failure()
		}
		writeFlagged(w, false)
		return
	}

	if result.Flagged {
		h.OnFlagged(FlaggedEvent{
			Engine:         req.Engine,
			AiTool:         req.AiTool,
			Category:       result.Category,
			Severity:       result.Severity,
			Snippet:        result.Snippet,
			DetectionStage: result.Stage,
		})
	}
	writeFlagged(w, result.Flagged)
}

// isAuthorized reports whether the request's Authorization header carries
// the configured shared secret as a bearer token. An empty configured token
// is never valid — a misconfigured agent must fail closed, not open.
func isAuthorized(r *http.Request, token string) bool {
	if token == "" {
		return false
	}
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

func writeFlagged(w http.ResponseWriter, flagged bool) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"flagged": flagged})
}
