// Package transport is the agent's HTTP client for talking to the central
// server: first-run enrollment, then bearer-token-authenticated POSTs for
// discovery snapshots and (later) flagged PII events.
package transport

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

// StatusError is returned when the server answered with a non-2xx status,
// as opposed to a transport failure (unreachable, timeout) where no status
// exists. Callers use it to tell a rejection that retrying won't fix apart
// from an outage that it will.
type StatusError struct {
	Path       string
	StatusCode int
	Body       []byte
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("request to %s failed with status %d: %s", e.Path, e.StatusCode, e.Body)
}

// IsUnauthorized reports whether err is the server rejecting this agent's
// bearer token (HTTP 401) — the endpoint is unknown to the server, e.g.
// after a database reset or a config copied from another machine.
func IsUnauthorized(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.StatusCode == http.StatusUnauthorized
}

// IsConflict reports whether err is the server refusing to enroll a PC name
// that is already enrolled (HTTP 409) until an admin resets it.
func IsConflict(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.StatusCode == http.StatusConflict
}

// IsPermanentRejection reports whether err is a 4xx rejection that resending
// the same request byte-for-byte will never fix (a malformed or invalid
// payload). 401 (fixed by re-enrolling), 408 and 429 (transient) are not
// permanent; neither is any 5xx or transport failure.
func IsPermanentRejection(err error) bool {
	var se *StatusError
	if !errors.As(err, &se) {
		return false
	}
	switch se.StatusCode {
	case http.StatusUnauthorized, http.StatusRequestTimeout, http.StatusTooManyRequests:
		return false
	}
	return se.StatusCode >= 400 && se.StatusCode < 500
}

type Client struct {
	baseURL    string
	httpClient *http.Client

	mu    sync.RWMutex
	token string
}

type Option func(*http.Transport)

// WithInsecureSkipVerify disables TLS certificate verification. This
// exists for a pilot admin server using Caddy's self-signed internal CA
// (see Caddyfile) before that root CA has been distributed to endpoints —
// it is a documented, explicit gap, not a silent one; production
// deployments should distribute the internal root CA (or use a real
// ACME-issued cert) and drop this flag.
func WithInsecureSkipVerify() Option {
	return func(t *http.Transport) {
		if t.TLSClientConfig == nil {
			t.TLSClientConfig = &tls.Config{}
		}
		t.TLSClientConfig.InsecureSkipVerify = true
	}
}

func New(baseURL, token string, opts ...Option) *Client {
	transport := &http.Transport{}
	for _, opt := range opts {
		opt(transport)
	}
	return &Client{
		baseURL:    baseURL,
		token:      token,
		httpClient: &http.Client{Timeout: 15 * time.Second, Transport: transport},
	}
}

// SetToken replaces the bearer token used for subsequent requests — the
// agent-side half of token rotation (POST /agent/rotate-token): once the
// server issues a new token, every in-flight and future request (discovery
// ticks, capture-triggered PII event submissions) must use it, since the
// old one stops working the moment the server commits the rotation.
func (c *Client) SetToken(token string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.token = token
}

func (c *Client) getToken() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token
}

type RegisterResult struct {
	EndpointID       string `json:"endpoint_id"`
	AgentToken       string `json:"agent_token"`
	SigningPublicKey string `json:"signing_public_key"`
}

// Register enrolls this endpoint with the central server. departmentID and
// loggedInUser are optional (backend/models.go's AgentRegisterRequest
// allows both to be absent) — an endpoint without a known department at
// enrollment time can be assigned one later from the dashboard.
func (c *Client) Register(enrollmentKey, pcName, osName, departmentID, loggedInUser string) (RegisterResult, error) {
	payload := map[string]string{
		"enrollment_key": enrollmentKey,
		"pc_name":        pcName,
		"os":             osName,
	}
	if departmentID != "" {
		payload["department_id"] = departmentID
	}
	if loggedInUser != "" {
		payload["logged_in_user"] = loggedInUser
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return RegisterResult{}, fmt.Errorf("encoding register request: %w", err)
	}

	respBody, err := c.send(http.MethodPost, "/api/v1/agent/register", body)
	if err != nil {
		return RegisterResult{}, err
	}

	var result RegisterResult
	if err := json.Unmarshal(respBody, &result); err != nil {
		return RegisterResult{}, fmt.Errorf("decoding register response: %w", err)
	}
	return result, nil
}

// RotateToken asks the server to issue a fresh bearer token for this
// endpoint, invalidating the current one, and immediately starts using the
// new one for subsequent requests. The caller is responsible for
// persisting the returned token (main.go writes it to agent.json) — if
// that write fails after this call already succeeded, the in-memory
// client still has the working token, but a restart before the next
// rotation would fall back to the stale on-disk one and get a 401 on its
// first request, forcing re-enrollment. That's an acceptable failure mode
// for a local disk write that essentially never fails in practice.
func (c *Client) RotateToken() (string, error) {
	respBody, err := c.send(http.MethodPost, "/api/v1/agent/rotate-token", nil)
	if err != nil {
		return "", err
	}

	var result struct {
		AgentToken string `json:"agent_token"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return "", fmt.Errorf("decoding rotate-token response: %w", err)
	}

	c.SetToken(result.AgentToken)
	return result.AgentToken, nil
}

// Post JSON-encodes payload and sends it.
func (c *Client) Post(path string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encoding request body: %w", err)
	}
	_, err = c.send(http.MethodPost, path, body)
	return err
}

// PostRaw sends pre-encoded JSON bytes verbatim, without re-marshaling.
// It exists for retrying payloads pulled back out of the offline queue
// (see the queue package) byte-for-byte, rather than round-tripping them
// through Go values again.
func (c *Client) PostRaw(path string, body []byte) error {
	_, err := c.send(http.MethodPost, path, body)
	return err
}

// Get sends a bearer-token-authenticated GET and decodes the JSON response
// into out.
func (c *Client) Get(path string, out any) error {
	respBody, _, err := c.doRequest(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("decoding response from %s: %w", path, err)
	}
	return nil
}

// GetSigned is Get plus Ed25519 verification of the response body against
// the server's X-Signature header (Security Gate Checklist: "signed/
// verified gazetteer/catalog updates" — see backend/signing.py). It
// verifies the exact bytes received, never a re-serialized reconstruction,
// so there's no Python/Go JSON-canonicalization mismatch to produce false
// rejections on legitimate data. publicKeyB64 is what this endpoint pinned
// at enrollment (config.Config.SigningPublicKey); an unset or mismatched
// key is a hard failure, not a fall-through to trusting unverified data —
// the caller (gazetteer.SyncWithCache) falls back to the last-known-good
// local cache instead, same as any other fetch failure.
func (c *Client) GetSigned(path string, out any, publicKeyB64 string) error {
	respBody, headers, err := c.doRequest(http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if err := verifySignature(respBody, headers.Get("X-Signature"), publicKeyB64); err != nil {
		return fmt.Errorf("verifying signature for %s: %w", path, err)
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("decoding response from %s: %w", path, err)
	}
	return nil
}

func (c *Client) send(method, path string, body []byte) ([]byte, error) {
	respBody, _, err := c.doRequest(method, path, body)
	return respBody, err
}

func (c *Client) doRequest(method, path string, body []byte) ([]byte, http.Header, error) {
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}

	req, err := http.NewRequest(method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, nil, fmt.Errorf("building request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token := c.getToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("sending request to %s: %w", path, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("reading response from %s: %w", path, err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, &StatusError{Path: path, StatusCode: resp.StatusCode, Body: respBody}
	}
	return respBody, resp.Header, nil
}
