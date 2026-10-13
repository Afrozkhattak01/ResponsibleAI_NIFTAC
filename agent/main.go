// Command agent is the single endpoint agent binary (SRS §2.2c): it
// enrolls itself with the central server on first run, then runs a
// periodic discovery loop reporting installed/running AI tools.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"ai-usage-monitor/agent/captureapi"
	"ai-usage-monitor/agent/config"
	"ai-usage-monitor/agent/coverage"
	"ai-usage-monitor/agent/discovery"
	"ai-usage-monitor/agent/gazetteer"
	"ai-usage-monitor/agent/ollama"
	"ai-usage-monitor/agent/pii"
	"ai-usage-monitor/agent/queue"
	"ai-usage-monitor/agent/transport"
)

const serviceName = "AIUsageMonitorAgent"

const agentVersion = "0.1.0-dev"

// extensionStaleAfter is how long after its last ping a browser's extension
// counts as not seen. The extension pings every 15 minutes.
const extensionStaleAfter = 45 * time.Minute

// maxPortableClassificationsPerTick bounds how many never-seen running
// executables are sent to the local LLM per tick, so the first scan of a
// busy PC doesn't spend many minutes classifying. The rest wait a tick.
const maxPortableClassificationsPerTick = 10

// Seams for tests: the Windows directory (processes under it are never
// discovery candidates) and the version-resource reader.
var (
	systemRoot                                = os.Getenv("SystemRoot")
	fileVersionInfo discovery.VersionInfoFunc = discovery.FileVersionInfo
)

// knownBrowserTools is the agent-side half of the Browser Engine's
// AI-domain allowlist (SRS §2.3a) — a defense-in-depth check for
// engine=browser capture requests. The real scoping boundary is the
// browser extension's own host_permissions, which restrict it to these
// same products' domains (see browser-extension/allowlist.json); this
// list must be kept in sync with that file.
var knownBrowserTools = map[string]bool{
	"ChatGPT":           true,
	"Claude":            true,
	"Gemini":            true,
	"Microsoft Copilot": true,
	"Perplexity":        true,
	"DeepSeek":          true,
}

func main() {
	configPath := flag.String("config", defaultConfigPath(), "path to the agent's local config file")
	interval := flag.Duration("interval", 20*time.Minute, "discovery loop interval")
	ollamaURL := flag.String("ollama-url", "http://localhost:11434", "local Ollama base URL")
	ollamaModel := flag.String("ollama-model", "llama3.2:3b", "Ollama model used for Stage 2 classification")
	captureAddr := flag.String("capture-addr", "127.0.0.1:8734", "local-only address the capture API listens on")
	tokenRotationInterval := flag.Duration("token-rotation-interval", 24*time.Hour,
		"how often the agent requests a fresh bearer token from the server (TRD: signed rotating token auth)")
	ollamaExe := flag.String("ollama-exe", "",
		"path to ollama.exe; when set, the agent runs `ollama serve` itself whenever no Ollama server answers "+
			"at -ollama-url (the installer sets this, since Ollama's own installer only sets it up per user)")
	ollamaPull := flag.Bool("ollama-pull", false, "download -ollama-model through Ollama when it isn't pulled yet")
	insecureSkipVerify := flag.Bool("insecure-skip-verify", false,
		"skip TLS certificate verification for the central server — only for a pilot using Caddy's self-signed "+
			"internal CA before it's distributed to endpoints; never use against a production deployment")
	flag.Parse()

	var opts []transport.Option
	if *insecureSkipVerify {
		log.Printf("WARNING: -insecure-skip-verify is set; the central server's TLS certificate will not be verified")
		opts = append(opts, transport.WithInsecureSkipVerify())
	}

	cfg, err := loadOrEnroll(*configPath, opts...)
	if err != nil {
		log.Fatalf("enrollment failed: %v", err)
	}
	if cfg.EnsureLocalCaptureToken() {
		if err := cfg.Save(*configPath); err != nil {
			log.Fatalf("saving generated local capture token: %v", err)
		}
	}

	q, err := queue.Open(queuePath(*configPath))
	if err != nil {
		log.Fatalf("opening offline queue: %v", err)
	}
	defer q.Close()

	client := transport.New(cfg.ServerURL, cfg.AgentToken, opts...)
	enumerator := discovery.NewEnumerator()
	generator := ollama.New(*ollamaURL, *ollamaModel)
	// Discovery classification answers with a JSON object, so ask Ollama to
	// enforce JSON; Stage 2 answers with a bare label and keeps plain text.
	discoveryGenerator := generator.WithJSONFormat()
	state := newLiveState()
	browsers := coverage.NewTracker()
	var stage2Failures atomic.Int64

	captureHandler := &captureapi.Handler{
		Entries:             state.Entries,
		StructuredIDMatcher: state.StructuredIDMatcher,
		Generator:           generator,
		AllowedLocalTools:   state.AllowedTools,
		AllowedBrowserTools: func() map[string]bool { return knownBrowserTools },
		OnFlagged: func(e captureapi.FlaggedEvent) {
			// Fingerprint is only resolvable for engine=local_ai (the
			// endpoint's own discovery cache maps tool name -> fingerprint).
			// engine=browser events currently have no fingerprint — the
			// browser extension identifies tools by domain, which the
			// backend catalog doesn't yet have an entry for; the event is
			// still recorded, just without a resolved catalog_id, until the
			// extension is updated to report one.
			var fingerprint string
			if e.Engine == "local_ai" {
				fingerprint = state.FingerprintForTool(e.AiTool)
			}
			sendPiiEvent(client, q, PiiEventPayload{
				Source:         toDetectionSource(e.Engine),
				Fingerprint:    fingerprint,
				Category:       toWireCategory(e.Category),
				FlaggedSnippet: e.Snippet,
				Severity:       toWireSeverity(e.Severity),
				DetectionStage: e.DetectionStage,
				AiTool:         e.AiTool,
			})
		},
		Token:           cfg.LocalCaptureToken,
		Enabled:         state.CaptureEnabled,
		OnStage2Failure: func() { stage2Failures.Add(1) },
	}
	pingHandler := &captureapi.PingHandler{Token: cfg.LocalCaptureToken, Record: browsers.Record}

	cache, err := discovery.LoadCache(classificationCachePath(*configPath))
	if err != nil {
		log.Printf("loading classification cache, starting empty: %v", err)
		cache = discovery.Cache{}
	}
	state.setFromCache(cache)
	// Detect with the last synced name lists from the first prompt on; the
	// first tick's fresh sync replaces them moments later.
	loadCachedGazetteer(gazetteerCachePath(*configPath), state)

	run := func(ctx context.Context) {
		go startCaptureServer(ctx, *captureAddr, captureHandler, pingHandler)
		if *ollamaExe != "" {
			go ollama.Supervise(ctx, *ollamaExe, *ollamaURL, ollamaModelsPath(*configPath), log.Printf)
		}
		log.Printf("agent started: pc=%s os=%s server=%s interval=%s capture=%s", cfg.PCName, cfg.OS, cfg.ServerURL, *interval, *captureAddr)

		var pulling atomic.Bool
		runLoop(ctx, *interval, func() {
			health := generator.Health()
			if health.Status != ollama.StatusOK {
				log.Printf("local LLM %s: %s", health.Status, health.Error)
			}
			if health.Status == ollama.StatusModelMissing && *ollamaPull {
				startModelPull(ctx, generator, &pulling)
			}

			failures := stage2Failures.Swap(0)
			err := postHeartbeat(client, heartbeatPayload{
				AgentVersion:   agentVersion,
				LoggedInUser:   activeConsoleUser(),
				LlmStatus:      health.Status,
				LlmError:       health.Error,
				Stage2Failures: failures,
			})
			if err != nil {
				stage2Failures.Add(failures) // report them with the next heartbeat instead
			}
			if transport.IsUnauthorized(err) {
				reenroll(client, cfg, *configPath)
			}
			maybeRotateToken(client, cfg, *configPath, *tokenRotationInterval)
			syncMonitoringConfig(client, state)
			drainQueue(client, q)
			// Before discovery: classifying new apps with the local LLM can
			// take minutes, and detection shouldn't wait on it.
			syncGazetteer(client, gazetteerCachePath(*configPath), cfg.SigningPublicKey, state)
			if state.DiscoveryEnabled() {
				cache = runDiscoveryTick(client, q, enumerator, discoveryGenerator, cache)
				if err := cache.Save(classificationCachePath(*configPath)); err != nil {
					log.Printf("saving classification cache: %v", err)
				}
				state.setFromCache(cache)
			} else {
				log.Printf("desktop AI discovery is switched off for this endpoint; skipping scan")
			}
			syncBrowserCoverage(client, browsers, enumerator, time.Now())
		})
	}

	isService, err := isWindowsService()
	if err != nil {
		log.Fatalf("determining execution environment: %v", err)
	}
	if isService {
		if err := runAsService(serviceName, run); err != nil {
			log.Fatalf("running as Windows service: %v", err)
		}
		return
	}

	// Console/interactive mode (dev, or non-Windows platforms): run until
	// Ctrl+C or a termination signal, same shutdown path a service gets.
	ctx, cancel := context.WithCancel(context.Background())
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Println("shutting down")
		cancel()
	}()
	run(ctx)
}

// startCaptureServer runs the local-only HTTP listener the Local AI Engine
// and Browser Engine relay candidate text through (SRS §2.3a). Binding to
// 127.0.0.1 keeps it unreachable from outside the endpoint, consistent
// with the agent's outbound-only network model (§2.4). It shuts down
// cleanly when ctx is cancelled, so a stopped Windows service doesn't
// leave the port held by an orphaned goroutine.
func startCaptureServer(ctx context.Context, addr string, capture, ping http.Handler) {
	mux := http.NewServeMux()
	mux.Handle("/capture", capture)
	mux.Handle("/extension-ping", ping)
	srv := &http.Server{Addr: addr, Handler: mux}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("capture API server failed: %v", err)
	}
}

// syncBrowserCoverage reports, per browser, whether the extension is
// checking in with a working token. Installed browsers whose extension
// never pinged are reported too, as not seen. It's a snapshot that the next
// tick supersedes, so a failed send is just logged, not queued.
func syncBrowserCoverage(client *transport.Client, browsers *coverage.Tracker, enumerator discovery.Enumerator, now time.Time) {
	apps, err := enumerator.InstalledApps()
	if err != nil {
		log.Printf("enumerating installed apps for browser coverage: %v", err)
	}
	names := make([]string, 0, len(apps))
	for _, a := range apps {
		names = append(names, a.Name)
	}
	report := coverage.Build(browsers.Pings(), coverage.InstalledBrowsers(names), now, extensionStaleAfter)
	if err := client.Post("/api/v1/browser-coverage/sync", map[string]any{"coverage": report}); err != nil {
		log.Printf("sending browser coverage: %v", err)
	}
}

// startModelPull downloads the configured model in the background, one
// pull at a time; the next tick's health check sees the result.
func startModelPull(ctx context.Context, gen *ollama.Client, pulling *atomic.Bool) {
	if !pulling.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer pulling.Store(false)
		log.Printf("pulling Ollama model %s (this can take several minutes)", gen.Model())
		if err := gen.Pull(ctx); err != nil {
			log.Printf("pulling Ollama model: %v", err)
			return
		}
		log.Printf("pulled Ollama model %s", gen.Model())
	}()
}

// syncMonitoringConfig pulls the Configuration page toggles that apply to
// this endpoint. On failure the last known config stays in force.
func syncMonitoringConfig(client *transport.Client, state *liveState) {
	var m MonitoringConfig
	if err := client.Get("/api/v1/agent/config", &m); err != nil {
		log.Printf("fetching monitoring config, keeping current settings: %v", err)
		return
	}
	state.setMonitoring(m)
}

// loadCachedGazetteer seeds detection from the name lists saved by the last
// successful sync. A missing or unreadable cache just leaves them empty
// until the first sync.
func loadCachedGazetteer(cachePath string, state *liveState) {
	snap, err := gazetteer.LoadCache(cachePath)
	if err != nil {
		return
	}
	state.setGazetteer(snap.Entries)
	state.setStructuredIDMatcher(pii.NewStructuredIDMatcher(snap.StructuredIDPatterns))
}

func syncGazetteer(client *transport.Client, cachePath, signingPublicKey string, state *liveState) {
	snap, err := gazetteer.SyncWithCache(client, cachePath, signingPublicKey)
	if err != nil {
		log.Printf("syncing gazetteer: %v", err)
		return
	}
	state.setGazetteer(snap.Entries)
	state.setStructuredIDMatcher(pii.NewStructuredIDMatcher(snap.StructuredIDPatterns))
}

// toDetectionSource maps captureapi's engine name to the backend's
// DetectionSource wire vocabulary (backend/models.py).
func toDetectionSource(engine string) string {
	if engine == "browser" {
		return "browser_extension"
	}
	return "local_agent"
}

// toWireCategory maps the pii package's internal category vocabulary
// (matching gazetteer.Entry.ListType) to the backend's Category wire
// vocabulary (backend/models.py) — the two were deliberately kept distinct
// so this package's domain language doesn't have to track the wire format.
func toWireCategory(category string) string {
	switch category {
	case "personnel":
		return "personnel_name"
	case "project":
		return "project_name"
	default:
		return category // "department", "semantic" already match
	}
}

// toWireSeverity maps the pii package's internal severity vocabulary to the
// backend's lowercase Severity wire vocabulary (backend/models.py).
func toWireSeverity(severity string) string {
	switch severity {
	case "High":
		return "high"
	case "Medium":
		return "medium"
	default:
		return "medium" // fail safe to the more visible severity, never silently drop
	}
}

// loadOrEnroll loads the agent's persisted config, or — on first run, when
// no config file exists yet — bootstraps one from environment variables
// and registers with the central server to obtain a bearer token.
// AGENT_DEPARTMENT_ID is optional: AD/HRIS sync is not yet wired up, so an
// endpoint enrolled without one shows as unassigned on the dashboard until
// an admin sets its department manually (or a CSV import backfills it).
func loadOrEnroll(path string, opts ...transport.Option) (*config.Config, error) {
	cfg, err := config.Load(path)
	if err != nil {
		cfg = &config.Config{
			ServerURL:     requireEnv("AGENT_SERVER_URL"),
			EnrollmentKey: requireEnv("AGENT_ENROLLMENT_KEY"),
			PCName:        requireEnv("AGENT_PC_NAME"),
			OS:            runtimeOS(),
			DepartmentID:  os.Getenv("AGENT_DEPARTMENT_ID"),
		}
	}

	if cfg.IsEnrolled() {
		return cfg, nil
	}

	client := transport.New(cfg.ServerURL, "", opts...)
	result, err := client.Register(cfg.EnrollmentKey, cfg.PCName, cfg.OS, cfg.DepartmentID, currentUsername())
	if transport.IsConflict(err) {
		return nil, fmt.Errorf("%s is already enrolled on the server; an admin must reset its enrollment "+
			"on the dashboard's endpoint page, then restart the agent: %w", cfg.PCName, err)
	}
	if err != nil {
		return nil, err
	}

	cfg.AgentToken = result.AgentToken
	cfg.EndpointID = result.EndpointID
	cfg.SigningPublicKey = result.SigningPublicKey
	cfg.TokenRotatedAt = time.Now()
	if err := cfg.Save(path); err != nil {
		return nil, err
	}
	log.Printf("enrolled as endpoint %s", cfg.EndpointID)
	return cfg, nil
}

// reenroll registers this endpoint again after the server rejected its
// bearer token with a 401 — the server no longer knows it (database reset,
// endpoint deleted, or an agent.json copied from another machine). Without
// this the agent would keep sending a dead token on every tick and never
// report again. AGENT_ENROLLMENT_KEY and AGENT_PC_NAME, when set, take
// precedence over the saved values so a changed key or a copied config can
// be corrected from the environment.
//
// Re-enrolling pins whatever signing key the server returns, the same
// trust-on-first-use step as the original enrollment.
func reenroll(client *transport.Client, cfg *config.Config, path string) {
	enrollmentKey := envOr("AGENT_ENROLLMENT_KEY", cfg.EnrollmentKey)
	if enrollmentKey == "" {
		log.Printf("server rejected the agent token and no enrollment key is available to re-enroll")
		return
	}
	pcName := envOr("AGENT_PC_NAME", cfg.PCName)

	log.Printf("server rejected the agent token (401); re-enrolling as %s", pcName)
	result, err := client.Register(enrollmentKey, pcName, cfg.OS, cfg.DepartmentID, currentUsername())
	if transport.IsConflict(err) {
		log.Printf("re-enrolling refused: %s is already enrolled on the server. An admin must click "+
			"\"Reset enrollment\" on this PC's endpoint page; the agent retries every tick", pcName)
		return
	}
	if err != nil {
		log.Printf("re-enrolling: %v", err)
		return
	}
	if cfg.SigningPublicKey != "" && cfg.SigningPublicKey != result.SigningPublicKey {
		log.Printf("WARNING: the server's gazetteer signing key changed; pinning the new key")
	}

	cfg.EnrollmentKey = enrollmentKey
	cfg.PCName = pcName
	cfg.AgentToken = result.AgentToken
	cfg.EndpointID = result.EndpointID
	cfg.SigningPublicKey = result.SigningPublicKey
	cfg.TokenRotatedAt = time.Now()
	client.SetToken(result.AgentToken)
	if err := cfg.Save(path); err != nil {
		log.Printf("saving re-enrolled config: %v", err)
	}
	log.Printf("re-enrolled as endpoint %s", cfg.EndpointID)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// maybeRotateToken requests a fresh bearer token once the configured
// interval has elapsed since the last rotation (or since enrollment, if
// never rotated). A failed rotation just logs and retries next tick —
// the current token keeps working until the server actually issues a
// replacement, so there's no availability risk in leaving it be.
func maybeRotateToken(client *transport.Client, cfg *config.Config, path string, interval time.Duration) {
	if !cfg.TokenDue(interval) {
		return
	}
	newToken, err := client.RotateToken()
	if err != nil {
		log.Printf("rotating agent token: %v", err)
		return
	}
	cfg.AgentToken = newToken
	cfg.TokenRotatedAt = time.Now()
	if err := cfg.Save(path); err != nil {
		log.Printf("saving rotated agent token: %v", err)
	}
	log.Printf("agent token rotated")
}

// currentUsername best-effort resolves the logged-in OS user for the
// enrollment request; it's advisory context for the dashboard, not a
// security control, so a lookup failure just means an empty value is sent.
func currentUsername() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
}

// runDiscoveryTick gathers evidence for installed apps and classifies any
// fingerprint this endpoint hasn't seen before — the
// list-free replacement for matching installed-app names against a fixed
// signature list (SRS §2.2b "genius discovery"). Every already-classified
// fingerprint (from a prior tick or this one) is included in the inventory
// sync; only genuinely new fingerprints pay the local-LLM classification
// cost. The returned Cache is the caller's new cache to persist.
func runDiscoveryTick(
	client *transport.Client, q *queue.Queue, enumerator discovery.Enumerator, gen discovery.Generator, cache discovery.Cache,
) discovery.Cache {
	apps, err := enumerator.InstalledApps()
	if err != nil {
		log.Printf("enumerating installed apps: %v", err)
	}
	procs, err := enumerator.Processes()
	if err != nil {
		log.Printf("enumerating running processes: %v", err)
	}
	evidence := discovery.GatherEvidence(apps)
	installedCount := len(evidence)
	// Running executables no installed app accounts for (portable tools).
	evidence = append(evidence, discovery.GatherEvidence(discovery.RunningApps(procs, apps, systemRoot, fileVersionInfo))...)

	items := make([]map[string]string, 0, len(evidence))
	classifiedNow, portableClassified, portableDeferred := 0, 0, 0
	seenFingerprints := map[string]bool{}
	for i, ev := range evidence {
		if seenFingerprints[ev.Fingerprint] {
			continue // the same binary found both installed and running
		}
		seenFingerprints[ev.Fingerprint] = true
		_, known := cache[ev.Fingerprint]
		portable := i >= installedCount
		if !known && portable && portableClassified >= maxPortableClassificationsPerTick {
			portableDeferred++
			continue
		}
		if !known {
			if portable {
				portableClassified++
			}
			classification, err := discovery.Classify(ev, gen)
			if err != nil {
				log.Printf("classifying %q: %v", ev.Name, err)
				continue // not cached — retried on the next tick
			}
			classification.ProductNameGuess = discovery.ProductName(ev, classification)
			cache[ev.Fingerprint] = discovery.CacheEntry{
				IsAIProduct:      classification.IsAIProduct,
				Category:         classification.Category,
				ProductNameGuess: classification.ProductNameGuess,
				Confidence:       classification.Confidence,
			}
			postCatalogClassify(client, q, ev, classification)
			classifiedNow++
		}
		items = append(items, map[string]string{"fingerprint": ev.Fingerprint, "detection_source": "local_agent"})
	}

	postInventorySync(client, q, items)
	log.Printf("discovery tick: %d app(s) with evidence, %d newly classified", len(seenFingerprints), classifiedNow)
	if portableDeferred > 0 {
		log.Printf("discovery tick: %d running executable(s) left for later ticks", portableDeferred)
	}
	return cache
}

// heartbeatPayload mirrors the backend's HeartbeatRequest.
type heartbeatPayload struct {
	AgentVersion   string `json:"agent_version"`
	LoggedInUser   string `json:"logged_in_user,omitempty"`
	LlmStatus      string `json:"llm_status,omitempty"`
	LlmError       string `json:"llm_error,omitempty"`
	Stage2Failures int64  `json:"stage2_failures"`
}

// postHeartbeat is best-effort and not queued: a missed heartbeat is
// harmless staleness that the next tick naturally supersedes, unlike a
// discovery/classification/PII payload, which represents state that must
// not be silently dropped. The error is returned so the caller can spot a
// 401 and re-enroll.
func postHeartbeat(client *transport.Client, payload heartbeatPayload) error {
	err := client.Post("/api/v1/heartbeat", payload)
	if err != nil {
		log.Printf("sending heartbeat: %v", err)
	}
	return err
}

// postCatalogClassify persists this endpoint's classification verdict for
// one fingerprint to the fleet-wide catalog (backend/routers/discovery.py's
// self-building catalog — the first endpoint to see a given fingerprint
// classifies it, every later one just reuses that entry).
func postCatalogClassify(client *transport.Client, q *queue.Queue, ev discovery.Evidence, c discovery.Classification) {
	body, err := json.Marshal(map[string]any{
		"fingerprint":        ev.Fingerprint,
		"fingerprint_type":   "binary_hash",
		"product_name_guess": c.ProductNameGuess,
		"category":           c.Category,
		"is_ai_product":      c.IsAIProduct,
		"confidence":         c.Confidence,
	})
	if err != nil {
		log.Printf("encoding catalog classify request: %v", err)
		return
	}

	if err := client.PostRaw("/api/v1/catalog/classify", body); err != nil {
		log.Printf("sending catalog classification, queuing for retry: %v", err)
		if _, qerr := q.Enqueue("/api/v1/catalog/classify", body); qerr != nil {
			log.Printf("queuing catalog classification: %v", qerr)
		}
	}
}

// postInventorySync reports every fingerprint currently known on this
// endpoint (from the classification cache, whether AI-positive or not —
// the dashboard filters by the catalog's is_ai_product when rendering
// discovered AI tools). Fingerprints the backend hasn't classified yet
// (e.g. this endpoint's classify call above is still queued) are silently
// skipped server-side per backend/routers/discovery.py, so it's safe to
// always send the full current set.
func postInventorySync(client *transport.Client, q *queue.Queue, items []map[string]string) {
	if len(items) == 0 {
		return
	}

	body, err := json.Marshal(map[string]any{"agent_version": agentVersion, "items": items})
	if err != nil {
		log.Printf("encoding inventory sync request: %v", err)
		return
	}

	if err := client.PostRaw("/api/v1/inventory/sync", body); err != nil {
		log.Printf("sending inventory sync, queuing for retry: %v", err)
		if _, qerr := q.Enqueue("/api/v1/inventory/sync", body); qerr != nil {
			log.Printf("queuing inventory sync: %v", qerr)
		}
	}
}

// PiiEventPayload mirrors the backend's PiiEventRequest schema
// (backend/models.py). AiTool is the tool name the capture source reported
// (e.g. "ChatGPT"); browser events have no Fingerprint, so it is the only
// way the dashboard can show which tool the text was typed into.
type PiiEventPayload struct {
	Source         string `json:"source"`
	Fingerprint    string `json:"fingerprint,omitempty"`
	Category       string `json:"category"`
	FlaggedSnippet string `json:"flagged_snippet"`
	Severity       string `json:"severity"`
	DetectionStage string `json:"detection_stage"`
	AiTool         string `json:"ai_tool,omitempty"`
}

// sendPiiEvent sends one flagged event, queuing it for retry (via the same
// offline outbox used by discovery snapshots) if the server is unreachable.
func sendPiiEvent(client *transport.Client, q *queue.Queue, event PiiEventPayload) {
	body, err := json.Marshal(event)
	if err != nil {
		log.Printf("encoding PII event: %v", err)
		return
	}

	if err := client.PostRaw("/api/v1/events/pii", body); err != nil {
		log.Printf("sending PII event, queuing for retry: %v", err)
		if _, qerr := q.Enqueue("/api/v1/events/pii", body); qerr != nil {
			log.Printf("queuing PII event: %v", qerr)
		}
		return
	}

	log.Printf("PII event sent: tool=%s category=%s severity=%s", event.AiTool, event.Category, event.Severity)
}

func classificationCachePath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "classification_cache.json")
}

// drainQueue retries previously queued payloads in FIFO order, stopping at
// the first failure so a still-down server doesn't get hammered and item
// order is preserved for the next attempt. An item the server rejects as
// invalid (a 4xx other than 401/408/429) will never succeed, so it is
// dropped and logged instead; otherwise it would block every item behind it
// forever.
func drainQueue(client *transport.Client, q *queue.Queue) {
	items, err := q.Pending()
	if err != nil {
		log.Printf("reading offline queue: %v", err)
		return
	}

	for _, item := range items {
		if err := client.PostRaw(item.Path, item.Payload); err != nil {
			if !transport.IsPermanentRejection(err) {
				log.Printf("retrying queued item %d failed, will retry next tick: %v", item.ID, err)
				return
			}
			log.Printf("dropping queued item %d for %s, the server rejected it: %v", item.ID, item.Path, err)
		}
		if err := q.Delete(item.ID); err != nil {
			log.Printf("deleting sent queue item %d: %v", item.ID, err)
		}
	}
}

func requireEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		log.Fatalf("missing required environment variable %s for first-run enrollment", key)
	}
	return v
}

func runtimeOS() string {
	return goosToAgentOS(runtime.GOOS)
}

func goosToAgentOS(goos string) string {
	switch goos {
	case "darwin":
		return "macos"
	default:
		return goos // "windows", "linux"
	}
}

func defaultConfigPath() string {
	// A Windows service typically runs as LocalSystem, which has no
	// meaningful roaming profile — os.UserConfigDir() would resolve
	// somewhere service accounts can't reliably use. %ProgramData% is the
	// standard, service-appropriate location on Windows; other platforms
	// keep the per-user config dir.
	if dir := os.Getenv("ProgramData"); runtime.GOOS == "windows" && dir != "" {
		return filepath.Join(dir, "AIUsageMonitor", "agent.json")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "AIUsageMonitor", "agent.json")
}

func queuePath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "outbox.db")
}

// ollamaModelsPath is where a supervised Ollama keeps its models: beside
// agent.json, so it inherits that folder's SYSTEM/Administrators-only ACL.
func ollamaModelsPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "models")
}

func gazetteerCachePath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), "gazetteer_cache.json")
}
