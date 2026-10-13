package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Health statuses, matching the backend's LlmStatus.
const (
	StatusOK           = "ok"
	StatusUnreachable  = "unreachable"
	StatusModelMissing = "model_missing"
)

// Health is what the agent reports about its local LLM on each heartbeat.
// Stage 2 detection and discovery classification both depend on it, and
// both fail open, so without this report an endpoint whose Ollama is down
// silently stops flagging anything the deterministic stage misses.
type Health struct {
	Status string
	Error  string
}

func (c *Client) Model() string { return c.model }

// Health checks that the server answers and that the configured model is
// pulled.
func (c *Client) Health() Health {
	probe := &http.Client{Timeout: 5 * time.Second}
	resp, err := probe.Get(c.baseURL + "/api/tags")
	if err != nil {
		return Health{Status: StatusUnreachable, Error: truncate(err.Error())}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Health{Status: StatusUnreachable, Error: fmt.Sprintf("Ollama answered %d", resp.StatusCode)}
	}

	var tags struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tags); err != nil {
		return Health{Status: StatusUnreachable, Error: truncate("decoding /api/tags: " + err.Error())}
	}
	want := normalizeModel(c.model)
	for _, m := range tags.Models {
		if normalizeModel(m.Name) == want || normalizeModel(m.Model) == want {
			return Health{Status: StatusOK}
		}
	}
	return Health{Status: StatusModelMissing, Error: fmt.Sprintf("model %s is not pulled", c.model)}
}

// Pull downloads the configured model through the Ollama server. It can
// take many minutes (a 3B model is ~2 GB), so it has no timeout of its own;
// cancel ctx to abandon it.
func (c *Client) Pull(ctx context.Context) error {
	body, err := json.Marshal(map[string]any{"model": c.model, "stream": false})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/pull", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("pulling %s: %w", c.model, err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("pulling %s: Ollama answered %d: %s", c.model, resp.StatusCode, truncate(string(respBody)))
	}
	var result struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(respBody, &result); err == nil && result.Error != "" {
		return fmt.Errorf("pulling %s: %s", c.model, result.Error)
	}
	return nil
}

// Supervise keeps an Ollama server available at baseURL for as long as ctx
// lives. If a server already answers there (for example one the user runs
// themselves) it is left alone and checked again later; otherwise
// `exe serve` is started with its models stored in modelsDir, and restarted
// with backoff if it exits. The child is killed when ctx is cancelled.
//
// This exists because the Ollama Windows installer sets Ollama up for the
// user who ran it, while the agent runs as LocalSystem: on a fleet install
// nothing would otherwise start the server the agent depends on.
func Supervise(ctx context.Context, exe, baseURL, modelsDir string, logf func(string, ...any)) {
	hostPort := hostPortOf(baseURL)
	backoff := 5 * time.Second
	warnedMissing := false
	for ctx.Err() == nil {
		if reachable(baseURL) {
			sleepCtx(ctx, 30*time.Second)
			continue
		}
		if _, err := os.Stat(exe); err != nil {
			// Installed without Ollama (OllamaSetup.exe wasn't bundled).
			// Say so once, then keep checking quietly in case it's installed later.
			if !warnedMissing {
				logf("no Ollama server at %s and %s is missing; Stage 2 and discovery need it", hostPort, exe)
				warnedMissing = true
			}
			sleepCtx(ctx, 5*time.Minute)
			continue
		}

		if err := os.MkdirAll(modelsDir, 0o700); err != nil {
			logf("creating Ollama models directory %s: %v", modelsDir, err)
		}
		cmd := exec.CommandContext(ctx, exe, "serve")
		cmd.Env = append(os.Environ(), "OLLAMA_HOST="+hostPort, "OLLAMA_MODELS="+modelsDir)
		started := time.Now()
		if err := cmd.Start(); err != nil {
			logf("starting %s serve: %v", exe, err)
		} else {
			logf("started Ollama (%s serve) on %s, models in %s", filepath.Base(exe), hostPort, modelsDir)
			err := cmd.Wait()
			if ctx.Err() != nil {
				return
			}
			logf("Ollama exited, restarting in %s: %v", backoff, err)
		}
		if time.Since(started) > time.Minute {
			backoff = 5 * time.Second // it ran for a while; this is a fresh failure, not a crash loop
		}
		sleepCtx(ctx, backoff)
		backoff = min(backoff*2, 5*time.Minute)
	}
}

func reachable(baseURL string) bool {
	probe := &http.Client{Timeout: 2 * time.Second}
	resp, err := probe.Get(baseURL + "/api/version")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

// hostPortOf turns the agent's -ollama-url into the host:port form
// OLLAMA_HOST expects, defaulting to Ollama's own port.
func hostPortOf(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return "127.0.0.1:11434"
	}
	if _, _, err := net.SplitHostPort(u.Host); err == nil {
		return u.Host
	}
	return net.JoinHostPort(u.Host, "11434")
}

// normalizeModel makes "llama3.2" and "llama3.2:latest" compare equal.
func normalizeModel(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	if n != "" && !strings.Contains(n, ":") {
		n += ":latest"
	}
	return n
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func truncate(s string) string {
	if len(s) > 300 {
		return s[:300]
	}
	return s
}
