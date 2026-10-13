package ollama

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain doubles as a fake `ollama serve` for TestSuperviseStartsAndStopsServer:
// when the supervisor launches this test binary with FAKE_OLLAMA_SERVE=1, it
// serves /api/version on OLLAMA_HOST and reports the OLLAMA_MODELS it got.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_OLLAMA_SERVE") == "1" {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]string{"version": "fake", "models": os.Getenv("OLLAMA_MODELS")})
		})
		_ = http.ListenAndServe(os.Getenv("OLLAMA_HOST"), mux)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func tagsServer(t *testing.T, models ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var list []map[string]string
		for _, m := range models {
			list = append(list, map[string]string{"name": m, "model": m})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": list})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHealthOKWhenModelIsPulled(t *testing.T) {
	srv := tagsServer(t, "nomic-embed-text:latest", "llama3.2:3b")
	if h := New(srv.URL, "llama3.2:3b").Health(); h.Status != StatusOK {
		t.Fatalf("expected ok, got %+v", h)
	}
}

func TestHealthMatchesImplicitLatestTag(t *testing.T) {
	srv := tagsServer(t, "hermes3:latest")
	if h := New(srv.URL, "hermes3").Health(); h.Status != StatusOK {
		t.Fatalf("expected hermes3 to match hermes3:latest, got %+v", h)
	}
}

func TestHealthReportsMissingModel(t *testing.T) {
	srv := tagsServer(t, "hermes3:latest")
	h := New(srv.URL, "llama3.2:3b").Health()
	if h.Status != StatusModelMissing || !strings.Contains(h.Error, "llama3.2:3b") {
		t.Fatalf("expected model_missing naming the model, got %+v", h)
	}
}

func TestHealthReportsUnreachable(t *testing.T) {
	if h := New("http://127.0.0.1:1", "llama3.2:3b").Health(); h.Status != StatusUnreachable || h.Error == "" {
		t.Fatalf("expected unreachable with a reason, got %+v", h)
	}
}

func TestPullRequestsConfiguredModelAndReportsErrors(t *testing.T) {
	var got map[string]any
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"status":"success"}`))
	}))
	defer ok.Close()
	if err := New(ok.URL, "llama3.2:3b").Pull(context.Background()); err != nil {
		t.Fatalf("Pull failed: %v", err)
	}
	if got["model"] != "llama3.2:3b" || got["stream"] != false {
		t.Errorf("unexpected pull request: %+v", got)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":"pull model manifest: file does not exist"}`))
	}))
	defer bad.Close()
	if err := New(bad.URL, "nope:1b").Pull(context.Background()); err == nil {
		t.Fatal("expected an error reported in the body to fail the pull")
	}
}

func TestHostPortOf(t *testing.T) {
	cases := map[string]string{
		"http://localhost:11434":  "localhost:11434",
		"http://127.0.0.1":        "127.0.0.1:11434",
		"http://127.0.0.1:12345/": "127.0.0.1:12345",
		"::not a url":             "127.0.0.1:11434",
	}
	for in, want := range cases {
		if got := hostPortOf(in); got != want {
			t.Errorf("hostPortOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func TestSuperviseStartsAndStopsServer(t *testing.T) {
	t.Setenv("FAKE_OLLAMA_SERVE", "1")
	addr := freePort(t)
	baseURL := "http://" + addr
	modelsDir := t.TempDir()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Supervise(ctx, os.Args[0], baseURL, modelsDir, t.Logf)
		close(done)
	}()

	var version map[string]string
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := http.Get(baseURL + "/api/version"); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&version)
			resp.Body.Close()
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if version["version"] != "fake" {
		t.Fatalf("expected the supervisor to start the server, got %+v", version)
	}
	if version["models"] != modelsDir {
		t.Errorf("expected OLLAMA_MODELS=%s, got %q", modelsDir, version["models"])
	}

	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Supervise did not return after cancel")
	}
	stopped := false
	for i := 0; i < 50 && !stopped; i++ {
		stopped = !reachable(baseURL)
		time.Sleep(100 * time.Millisecond)
	}
	if !stopped {
		t.Error("expected the server process to be killed on cancel")
	}
}

func TestSuperviseLeavesAnExistingServerAlone(t *testing.T) {
	existing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"version":"user's own"}`))
	}))
	defer existing.Close()

	var mu sync.Mutex
	var logs []string
	logf := func(format string, args ...any) { mu.Lock(); logs = append(logs, format); mu.Unlock() }

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	Supervise(ctx, "does-not-exist.exe", existing.URL, t.TempDir(), logf)

	mu.Lock()
	defer mu.Unlock()
	if len(logs) != 0 {
		t.Fatalf("expected no start attempt while a server answers, got logs %v", logs)
	}
}

func TestSuperviseWarnsOnceWhenOllamaIsNotInstalled(t *testing.T) {
	var mu sync.Mutex
	var logs []string
	logf := func(format string, args ...any) { mu.Lock(); logs = append(logs, format); mu.Unlock() }

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	Supervise(ctx, "C:/does/not/exist/ollama.exe", "http://"+freePort(t), t.TempDir(), logf)

	mu.Lock()
	defer mu.Unlock()
	if len(logs) != 1 || !strings.Contains(logs[0], "missing") {
		t.Fatalf("expected a single 'missing' warning, got %v", logs)
	}
}
