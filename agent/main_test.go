package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ai-usage-monitor/agent/config"
	"ai-usage-monitor/agent/coverage"
	"ai-usage-monitor/agent/discovery"
	"ai-usage-monitor/agent/gazetteer"
	"ai-usage-monitor/agent/queue"
	"ai-usage-monitor/agent/transport"
)

// fakeEnumerator is a test double for discovery.Enumerator so discovery-loop
// tests don't depend on real OS instrumentation.
type fakeEnumerator struct {
	apps  []discovery.AppInfo
	procs []discovery.ProcessInfo
	err   error
}

func (f fakeEnumerator) Processes() ([]discovery.ProcessInfo, error) { return f.procs, nil }
func (f fakeEnumerator) InstalledApps() ([]discovery.AppInfo, error) { return f.apps, f.err }

// fakeGenerator is a test double for discovery.Generator. calls tracks how
// many times Generate was invoked, so tests can assert the classification
// cache actually prevented a redundant call for an already-known fingerprint.
type fakeGenerator struct {
	response string
	err      error
	calls    int
}

func (f *fakeGenerator) Generate(prompt string) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return f.response, nil
}

// tempApp writes a small file and returns an AppInfo pointing at it, so
// discovery.GatherEvidence can fingerprint it like a real installed app.
func tempApp(t *testing.T, name, content string) discovery.AppInfo {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".exe")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing temp app file: %v", err)
	}
	return discovery.AppInfo{Name: name, Path: path}
}

func TestLoadOrEnrollRegistersOnFirstRunAndPersistsToken(t *testing.T) {
	var gotBody map[string]string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"endpoint_id": "11111111-1111-1111-1111-111111111111",
			"agent_token": "issued-token",
		})
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "agent.json")
	t.Setenv("AGENT_SERVER_URL", server.URL)
	t.Setenv("AGENT_ENROLLMENT_KEY", "dev-key")
	t.Setenv("AGENT_PC_NAME", "PC-ENG-014")

	cfg, err := loadOrEnroll(path)
	if err != nil {
		t.Fatalf("loadOrEnroll failed: %v", err)
	}

	if !cfg.IsEnrolled() {
		t.Fatal("expected config to be enrolled after first run")
	}
	if cfg.AgentToken != "issued-token" || cfg.EndpointID != "11111111-1111-1111-1111-111111111111" {
		t.Errorf("unexpected enrolled config: %+v", cfg)
	}
	if cfg.TokenRotatedAt.IsZero() {
		t.Error("expected TokenRotatedAt to be set at enrollment")
	}
	if gotBody["enrollment_key"] != "dev-key" || gotBody["pc_name"] != "PC-ENG-014" {
		t.Errorf("unexpected register request body: %+v", gotBody)
	}

	persisted, err := config.Load(path)
	if err != nil {
		t.Fatalf("expected config to be persisted to disk: %v", err)
	}
	if persisted.AgentToken != "issued-token" {
		t.Errorf("expected persisted token to match, got %+v", persisted)
	}
}

func TestLoadOrEnrollSkipsRegistrationWhenAlreadyEnrolled(t *testing.T) {
	registerCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		registerCalled = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "agent.json")
	existing := &config.Config{
		ServerURL:  server.URL,
		PCName:     "PC-ENG-014",
		OS:         "windows",
		AgentToken: "already-issued",
		EndpointID: "11111111-1111-1111-1111-111111111111",
	}
	if err := existing.Save(path); err != nil {
		t.Fatalf("seeding config: %v", err)
	}

	cfg, err := loadOrEnroll(path)
	if err != nil {
		t.Fatalf("loadOrEnroll failed: %v", err)
	}

	if registerCalled {
		t.Error("expected register endpoint not to be called for an already-enrolled agent")
	}
	if cfg.AgentToken != "already-issued" {
		t.Errorf("expected the existing token to be kept, got %q", cfg.AgentToken)
	}
}

func TestMaybeRotateTokenRotatesWhenDue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/agent/rotate-token" {
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"agent_token": "rotated-token"})
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "agent.json")
	client := transport.New(server.URL, "old-token")
	cfg := &config.Config{AgentToken: "old-token"} // zero-value TokenRotatedAt is immediately due

	maybeRotateToken(client, cfg, path, 24*time.Hour)

	if cfg.AgentToken != "rotated-token" {
		t.Errorf("expected cfg.AgentToken to be updated, got %q", cfg.AgentToken)
	}
	if cfg.TokenRotatedAt.IsZero() {
		t.Error("expected TokenRotatedAt to be updated")
	}

	persisted, err := config.Load(path)
	if err != nil {
		t.Fatalf("expected the rotated token to be persisted: %v", err)
	}
	if persisted.AgentToken != "rotated-token" {
		t.Errorf("expected persisted config to have the rotated token, got %q", persisted.AgentToken)
	}
}

func TestMaybeRotateTokenSkipsWhenNotDue(t *testing.T) {
	rotateCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rotateCalled = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "agent.json")
	client := transport.New(server.URL, "current-token")
	cfg := &config.Config{AgentToken: "current-token", TokenRotatedAt: time.Now()}

	maybeRotateToken(client, cfg, path, 24*time.Hour)

	if rotateCalled {
		t.Error("expected no rotate-token request when the token isn't due yet")
	}
	if cfg.AgentToken != "current-token" {
		t.Errorf("expected the token to be unchanged, got %q", cfg.AgentToken)
	}
}

func TestMaybeRotateTokenLeavesConfigUnchangedOnServerFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "agent.json")
	client := transport.New(server.URL, "old-token")
	cfg := &config.Config{AgentToken: "old-token"}

	maybeRotateToken(client, cfg, path, 24*time.Hour)

	if cfg.AgentToken != "old-token" {
		t.Errorf("expected the token to be unchanged on a failed rotation, got %q", cfg.AgentToken)
	}
}

func newTestServer(t *testing.T, onPath map[string]func(w http.ResponseWriter, r *http.Request)) (*httptest.Server, *[]string) {
	t.Helper()
	var received []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = append(received, r.URL.Path)
		if h, ok := onPath[r.URL.Path]; ok {
			h(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	return server, &received
}

func TestRunDiscoveryTickClassifiesNewFingerprintAndSyncsInventory(t *testing.T) {
	var classifyBody, inventoryBody map[string]any
	server, received := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/catalog/classify": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&classifyBody)
			w.WriteHeader(http.StatusOK)
		},
		"/api/v1/inventory/sync": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&inventoryBody)
			w.WriteHeader(http.StatusOK)
		},
	})

	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	app := tempApp(t, "ollama", "pretend ollama binary")
	enum := fakeEnumerator{apps: []discovery.AppInfo{app}}
	gen := &fakeGenerator{response: `{"is_ai_product": true, "category": "llm_chat", "product_name_guess": "Ollama", "confidence": "high"}`}

	cache := runDiscoveryTick(client, q, enum, gen, discovery.Cache{})

	if gen.calls != 1 {
		t.Fatalf("expected exactly 1 classification call, got %d", gen.calls)
	}
	if len(cache) != 1 {
		t.Fatalf("expected 1 cached fingerprint, got %+v", cache)
	}
	for _, entry := range cache {
		if !entry.IsAIProduct || entry.ProductNameGuess != "Ollama" {
			t.Errorf("unexpected cache entry: %+v", entry)
		}
	}

	if classifyBody["is_ai_product"] != true || classifyBody["product_name_guess"] != "Ollama" {
		t.Errorf("unexpected catalog classify body: %+v", classifyBody)
	}
	items, ok := inventoryBody["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("expected 1 inventory item, got %+v", inventoryBody)
	}

	if !containsPath(*received, "/api/v1/catalog/classify") {
		t.Errorf("expected a catalog classify request, got %v", *received)
	}
}

func TestRunDiscoveryTickReportsInstalledNameWhenModelGuessIsUnrelated(t *testing.T) {
	var classifyBody map[string]any
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/catalog/classify": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&classifyBody)
		},
	})
	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	app := tempApp(t, "Kiro (User)", "pretend kiro binary")
	enum := fakeEnumerator{apps: []discovery.AppInfo{app}}
	gen := &fakeGenerator{response: `{"is_ai_product": true, "category": "coding_assistant", "product_name_guess": "AWS CodeComment", "confidence": high}`}

	cache := runDiscoveryTick(client, q, enum, gen, discovery.Cache{})

	for _, entry := range cache {
		if entry.ProductNameGuess != "Kiro (User)" || entry.Confidence != "high" {
			t.Errorf("expected the installed name and a parsed confidence, got %+v", entry)
		}
	}
	if classifyBody["product_name_guess"] != "Kiro (User)" {
		t.Errorf("expected the installed name to be reported, got %+v", classifyBody)
	}
}

func TestRunDiscoveryTickSkipsClassificationForKnownFingerprint(t *testing.T) {
	server, _ := newTestServer(t, nil)
	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	app := tempApp(t, "ollama", "pretend ollama binary")
	fp, err := discovery.Fingerprint(app.Path)
	if err != nil {
		t.Fatalf("fingerprinting test app: %v", err)
	}
	enum := fakeEnumerator{apps: []discovery.AppInfo{app}}
	gen := &fakeGenerator{err: errors.New("classify should not have called Generate for a cached fingerprint")}

	seeded := discovery.Cache{fp: {IsAIProduct: true, ProductNameGuess: "Ollama"}}
	runDiscoveryTick(client, q, enum, gen, seeded)

	if gen.calls != 0 {
		t.Errorf("expected no classification call for an already-cached fingerprint, got %d calls", gen.calls)
	}
}

func TestRunDiscoveryTickQueuesInventorySyncOnServerFailure(t *testing.T) {
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/inventory/sync": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		},
	})
	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	app := tempApp(t, "ollama", "pretend ollama binary")
	enum := fakeEnumerator{apps: []discovery.AppInfo{app}}
	gen := &fakeGenerator{response: `{"is_ai_product": true, "category": "llm_chat", "product_name_guess": "Ollama", "confidence": "high"}`}

	runDiscoveryTick(client, q, enum, gen, discovery.Cache{})

	items, err := q.Pending()
	if err != nil {
		t.Fatalf("Pending failed: %v", err)
	}
	found := false
	for _, item := range items {
		if item.Path == "/api/v1/inventory/sync" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected the failed inventory sync to be queued, got %+v", items)
	}
}

func TestDrainQueueSendsQueuedItems(t *testing.T) {
	server, received := newTestServer(t, nil)
	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	if _, err := q.Enqueue("/api/v1/inventory/sync", []byte(`{"agent_version":"stale","items":[]}`)); err != nil {
		t.Fatalf("seeding queue: %v", err)
	}

	drainQueue(client, q)

	if !containsPath(*received, "/api/v1/inventory/sync") {
		t.Fatalf("expected the drained queue item to be sent, got %v", *received)
	}

	items, _ := q.Pending()
	if len(items) != 0 {
		t.Errorf("expected queue to be empty after a successful drain, got %d item(s)", len(items))
	}
}

func containsPath(paths []string, target string) bool {
	for _, p := range paths {
		if p == target {
			return true
		}
	}
	return false
}

func TestSendPiiEventPostsToEventsEndpoint(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	sendPiiEvent(client, q, PiiEventPayload{
		Source: "local_agent", Fingerprint: "abc123", Category: "personnel_name",
		FlaggedSnippet: "Jane Doe", Severity: "high", DetectionStage: "stage1", AiTool: "Ollama",
	})

	if gotPath != "/api/v1/events/pii" {
		t.Errorf("expected path /api/v1/events/pii, got %s", gotPath)
	}
	if gotBody["source"] != "local_agent" || gotBody["flagged_snippet"] != "Jane Doe" || gotBody["severity"] != "high" {
		t.Errorf("unexpected event body: %+v", gotBody)
	}
	if gotBody["detection_stage"] != "stage1" || gotBody["fingerprint"] != "abc123" {
		t.Errorf("unexpected event body: %+v", gotBody)
	}
	if gotBody["ai_tool"] != "Ollama" {
		t.Errorf("expected the tool name to be sent so the dashboard can show it, got %+v", gotBody)
	}

	items, _ := q.Pending()
	if len(items) != 0 {
		t.Errorf("expected nothing queued after a successful send, got %d item(s)", len(items))
	}
}

func TestSendPiiEventQueuesOnServerFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	sendPiiEvent(client, q, PiiEventPayload{
		Source: "browser_extension", Category: "project_name",
		FlaggedSnippet: "Project Nightingale", Severity: "high", DetectionStage: "stage1",
	})

	items, err := q.Pending()
	if err != nil {
		t.Fatalf("Pending failed: %v", err)
	}
	if len(items) != 1 || items[0].Path != "/api/v1/events/pii" {
		t.Fatalf("expected the failed event to be queued under /api/v1/events/pii, got %+v", items)
	}
}

func TestToDetectionSourceMapsEngineNames(t *testing.T) {
	if got := toDetectionSource("browser"); got != "browser_extension" {
		t.Errorf("expected browser_extension, got %q", got)
	}
	if got := toDetectionSource("local_ai"); got != "local_agent" {
		t.Errorf("expected local_agent, got %q", got)
	}
}

func TestToWireCategoryMapsInternalVocabulary(t *testing.T) {
	cases := map[string]string{
		"personnel":  "personnel_name",
		"project":    "project_name",
		"department": "department",
		"semantic":   "semantic",
	}
	for in, want := range cases {
		if got := toWireCategory(in); got != want {
			t.Errorf("toWireCategory(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestToWireSeverityMapsInternalVocabulary(t *testing.T) {
	cases := map[string]string{"High": "high", "Medium": "medium"}
	for in, want := range cases {
		if got := toWireSeverity(in); got != want {
			t.Errorf("toWireSeverity(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDrainQueueDropsPermanentlyRejectedItemAndContinues(t *testing.T) {
	server, received := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/events/pii": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
		},
	})
	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	_, _ = q.Enqueue("/api/v1/events/pii", []byte(`{"bad":"payload"}`))
	_, _ = q.Enqueue("/api/v1/inventory/sync", []byte(`{"items":[]}`))

	drainQueue(client, q)

	if !containsPath(*received, "/api/v1/inventory/sync") {
		t.Fatalf("expected the item behind the rejected one to be sent, got %v", *received)
	}
	if items, _ := q.Pending(); len(items) != 0 {
		t.Errorf("expected the queue to be empty, got %d item(s)", len(items))
	}
}

func TestDrainQueueKeepsItemsWhenServerIsDown(t *testing.T) {
	server, received := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/events/pii": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		},
	})
	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	_, _ = q.Enqueue("/api/v1/events/pii", []byte(`{}`))
	_, _ = q.Enqueue("/api/v1/inventory/sync", []byte(`{"items":[]}`))

	drainQueue(client, q)

	if containsPath(*received, "/api/v1/inventory/sync") {
		t.Errorf("expected draining to stop at the first transient failure, got %v", *received)
	}
	if items, _ := q.Pending(); len(items) != 2 {
		t.Errorf("expected both items kept for retry, got %d", len(items))
	}
}

func TestReenrollReplacesRejectedTokenAndPersistsIt(t *testing.T) {
	var registerBody map[string]string
	var heartbeatAuth string
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/agent/register": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&registerBody)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"endpoint_id": "22222222-2222-2222-2222-222222222222", "agent_token": "fresh-token",
				"signing_public_key": "new-key",
			})
		},
		"/api/v1/heartbeat": func(w http.ResponseWriter, r *http.Request) {
			heartbeatAuth = r.Header.Get("Authorization")
		},
	})
	t.Setenv("AGENT_ENROLLMENT_KEY", "")
	t.Setenv("AGENT_PC_NAME", "PC-NEW")

	path := filepath.Join(t.TempDir(), "agent.json")
	cfg := &config.Config{
		ServerURL: server.URL, EnrollmentKey: "dev-key", PCName: "PC-OLD", OS: "windows",
		AgentToken: "dead-token", EndpointID: "old-id", SigningPublicKey: "old-key",
	}
	client := transport.New(server.URL, cfg.AgentToken)

	reenroll(client, cfg, path)

	if registerBody["enrollment_key"] != "dev-key" || registerBody["pc_name"] != "PC-NEW" {
		t.Errorf("unexpected register body: %+v", registerBody)
	}
	if cfg.AgentToken != "fresh-token" || cfg.EndpointID != "22222222-2222-2222-2222-222222222222" || cfg.SigningPublicKey != "new-key" {
		t.Errorf("expected the config to carry the new enrollment, got %+v", cfg)
	}
	persisted, err := config.Load(path)
	if err != nil || persisted.AgentToken != "fresh-token" {
		t.Fatalf("expected the new token persisted, got %+v (%v)", persisted, err)
	}

	_ = postHeartbeat(client, heartbeatPayload{AgentVersion: agentVersion})
	if heartbeatAuth != "Bearer fresh-token" {
		t.Errorf("expected later requests to use the new token, got %q", heartbeatAuth)
	}
}

func TestPostHeartbeatReportsUnauthorized(t *testing.T) {
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/heartbeat": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		},
	})
	client := transport.New(server.URL, "dead-token")

	if err := postHeartbeat(client, heartbeatPayload{AgentVersion: agentVersion}); !transport.IsUnauthorized(err) {
		t.Fatalf("expected an unauthorized error, got %v", err)
	}
}

func TestSyncMonitoringConfigAppliesServerToggles(t *testing.T) {
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/agent/config": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"web_extension_enabled": false, "desktop_discovery_enabled": true,
				"desktop_pii_monitoring_enabled": true, "source": "department-default",
			})
		},
	})
	state := newLiveState()

	syncMonitoringConfig(transport.New(server.URL, "token"), state)

	if state.CaptureEnabled("browser") {
		t.Error("expected browser capture switched off by the server config")
	}
	if !state.DiscoveryEnabled() {
		t.Error("expected discovery to stay on")
	}
}

func TestSyncMonitoringConfigKeepsCurrentSettingsOnFailure(t *testing.T) {
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/agent/config": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		},
	})
	state := newLiveState()

	syncMonitoringConfig(transport.New(server.URL, "token"), state)

	if !state.CaptureEnabled("browser") {
		t.Error("expected monitoring to stay on when the config pull fails")
	}
}

func TestReenrollKeepsCurrentTokenWhenServerRefusesAsAlreadyEnrolled(t *testing.T) {
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/agent/register": func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusConflict)
		},
	})
	t.Setenv("AGENT_ENROLLMENT_KEY", "")
	t.Setenv("AGENT_PC_NAME", "")

	path := filepath.Join(t.TempDir(), "agent.json")
	cfg := &config.Config{ServerURL: server.URL, EnrollmentKey: "dev-key", PCName: "PC-1", OS: "windows", AgentToken: "dead-token"}

	reenroll(transport.New(server.URL, cfg.AgentToken), cfg, path)

	if cfg.AgentToken != "dead-token" {
		t.Errorf("expected the config untouched after a refused re-enrollment, got %+v", cfg)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected nothing written after a refused re-enrollment, stat err = %v", err)
	}
}

func TestLoadOrEnrollExplainsAlreadyEnrolledRefusal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
	}))
	defer server.Close()
	t.Setenv("AGENT_SERVER_URL", server.URL)
	t.Setenv("AGENT_ENROLLMENT_KEY", "dev-key")
	t.Setenv("AGENT_PC_NAME", "PC-ENG-014")

	_, err := loadOrEnroll(filepath.Join(t.TempDir(), "agent.json"))
	if err == nil || !transport.IsConflict(err) {
		t.Fatalf("expected an already-enrolled error, got %v", err)
	}
}

func TestPostHeartbeatSendsConsoleUserAndLLMHealth(t *testing.T) {
	var body map[string]any
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/heartbeat": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&body)
		},
	})

	err := postHeartbeat(transport.New(server.URL, "token"), heartbeatPayload{
		AgentVersion: "1.0", LoggedInUser: `CORP\alice`, LlmStatus: "unreachable", LlmError: "connection refused",
		Stage2Failures: 4,
	})
	if err != nil {
		t.Fatalf("postHeartbeat failed: %v", err)
	}
	if body["logged_in_user"] != `CORP\alice` || body["llm_status"] != "unreachable" || body["stage2_failures"] != float64(4) {
		t.Fatalf("unexpected heartbeat body: %+v", body)
	}
}

func TestSyncBrowserCoverageReportsPingsAndUnseenInstalledBrowsers(t *testing.T) {
	var body struct {
		Coverage []map[string]any `json:"coverage"`
	}
	server, _ := newTestServer(t, map[string]func(w http.ResponseWriter, r *http.Request){
		"/api/v1/browser-coverage/sync": func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&body)
		},
	})
	now := time.Now()
	tracker := coverage.NewTracker()
	tracker.Record(coverage.Ping{Browser: "Chrome", State: coverage.StateNoToken, At: now})
	enum := fakeEnumerator{apps: []discovery.AppInfo{{Name: "Google Chrome"}, {Name: "Mozilla Firefox (x64 en-US)"}, {Name: "Git"}}}

	syncBrowserCoverage(transport.New(server.URL, "token"), tracker, enum, now)

	if len(body.Coverage) != 2 {
		t.Fatalf("expected Chrome and Firefox, got %+v", body.Coverage)
	}
	if body.Coverage[0]["browser_name"] != "Chrome" || body.Coverage[0]["coverage_state"] != "no_token" {
		t.Errorf("unexpected Chrome row: %+v", body.Coverage[0])
	}
	if body.Coverage[1]["browser_name"] != "Firefox" || body.Coverage[1]["coverage_state"] != "not_seen" {
		t.Errorf("unexpected Firefox row: %+v", body.Coverage[1])
	}
}

func TestRunDiscoveryTickClassifiesPortableRunningExecutables(t *testing.T) {
	server, _ := newTestServer(t, nil)
	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	installed := tempApp(t, "installed-tool", "installed binary")
	portable := tempApp(t, "lmstudio", "portable binary")
	enum := fakeEnumerator{
		apps: []discovery.AppInfo{installed},
		procs: []discovery.ProcessInfo{
			{Name: "lmstudio.exe", Path: portable.Path},
			{Name: "installed-tool.exe", Path: installed.Path},
		},
	}
	gen := &fakeGenerator{response: `{"is_ai_product": true, "category": "llm_chat", "product_name_guess": "lmstudio", "confidence": "high"}`}

	cache := runDiscoveryTick(client, q, enum, gen, discovery.Cache{})

	if gen.calls != 2 || len(cache) != 2 {
		t.Fatalf("expected the installed app and the portable executable classified once each, got %d calls, cache %+v", gen.calls, cache)
	}
}

func TestRunDiscoveryTickCapsPortableClassificationsPerTick(t *testing.T) {
	server, _ := newTestServer(t, nil)
	client := transport.New(server.URL, "issued-token")
	q, err := queue.Open(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatalf("opening queue: %v", err)
	}
	defer q.Close()

	var procs []discovery.ProcessInfo
	for i := 0; i < maxPortableClassificationsPerTick+3; i++ {
		app := tempApp(t, fmt.Sprintf("tool%d", i), fmt.Sprintf("binary %d", i))
		procs = append(procs, discovery.ProcessInfo{Name: app.Name, Path: app.Path})
	}
	gen := &fakeGenerator{response: `{"is_ai_product": false, "category": "", "product_name_guess": "x", "confidence": "high"}`}

	cache := runDiscoveryTick(client, q, fakeEnumerator{procs: procs}, gen, discovery.Cache{})
	if gen.calls != maxPortableClassificationsPerTick {
		t.Fatalf("expected %d classifications this tick, got %d", maxPortableClassificationsPerTick, gen.calls)
	}

	runDiscoveryTick(client, q, fakeEnumerator{procs: procs}, gen, cache)
	if gen.calls != maxPortableClassificationsPerTick+3 {
		t.Fatalf("expected the deferred executables classified on the next tick, got %d calls in total", gen.calls)
	}
}

func TestLoadCachedGazetteerSeedsDetectionAtStartup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gazetteer_cache.json")
	snap := gazetteer.Snapshot{
		Entries:              []gazetteer.Entry{{ListType: "personnel", Value: "Jane Doe"}},
		StructuredIDPatterns: []gazetteer.StructuredIDPattern{{Label: "CNIC", Pattern: `\d{5}-\d{7}-\d`}},
	}
	if err := gazetteer.SaveCache(path, snap); err != nil {
		t.Fatalf("saving cache: %v", err)
	}
	state := newLiveState()

	loadCachedGazetteer(path, state)

	if len(state.Entries()) != 1 || state.Entries()[0].Value != "Jane Doe" {
		t.Fatalf("expected the cached entries loaded, got %+v", state.Entries())
	}
	if !state.StructuredIDMatcher().Match("ID 35202-1234567-1") {
		t.Fatal("expected the cached structured ID patterns loaded")
	}

	empty := newLiveState()
	loadCachedGazetteer(filepath.Join(t.TempDir(), "missing.json"), empty)
	if len(empty.Entries()) != 0 {
		t.Fatalf("expected no entries without a cache, got %+v", empty.Entries())
	}
}
