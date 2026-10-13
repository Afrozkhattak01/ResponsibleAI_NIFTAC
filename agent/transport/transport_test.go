package transport

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRegisterSendsEnrollmentKeyAndReturnsToken(t *testing.T) {
	var gotPath, gotMethod string
	var gotBody map[string]string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotMethod = r.Method
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"endpoint_id":        "11111111-1111-1111-1111-111111111111",
			"agent_token":        "issued-token",
			"signing_public_key": "dGVzdC1wdWJsaWMta2V5",
		})
	}))
	defer server.Close()

	c := New(server.URL, "")
	result, err := c.Register("dev-enrollment-key", "PC-ENG-014", "windows", "22222222-2222-2222-2222-222222222222", "jane.doe")
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Errorf("expected POST, got %s", gotMethod)
	}
	if gotPath != "/api/v1/agent/register" {
		t.Errorf("expected path /api/v1/agent/register, got %s", gotPath)
	}
	if gotBody["enrollment_key"] != "dev-enrollment-key" || gotBody["pc_name"] != "PC-ENG-014" || gotBody["os"] != "windows" {
		t.Errorf("unexpected request body: %+v", gotBody)
	}
	if gotBody["department_id"] != "22222222-2222-2222-2222-222222222222" || gotBody["logged_in_user"] != "jane.doe" {
		t.Errorf("expected department_id and logged_in_user in request body: %+v", gotBody)
	}
	if result.EndpointID != "11111111-1111-1111-1111-111111111111" || result.AgentToken != "issued-token" {
		t.Errorf("unexpected register result: %+v", result)
	}
	if result.SigningPublicKey != "dGVzdC1wdWJsaWMta2V5" {
		t.Errorf("expected signing_public_key to be decoded, got %q", result.SigningPublicKey)
	}
}

func TestRegisterReturnsErrorOnUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"detail": "Invalid enrollment key"})
	}))
	defer server.Close()

	c := New(server.URL, "")
	_, err := c.Register("wrong-key", "PC-ENG-014", "windows", "", "")
	if err == nil {
		t.Fatal("expected an error for a 401 response, got nil")
	}
}

func TestRegisterOmitsDepartmentAndUserWhenEmpty(t *testing.T) {
	var gotBody map[string]string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"endpoint_id": "e", "agent_token": "t"})
	}))
	defer server.Close()

	c := New(server.URL, "")
	if _, err := c.Register("dev-key", "PC-ENG-014", "windows", "", ""); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	if _, ok := gotBody["department_id"]; ok {
		t.Errorf("expected department_id to be omitted when empty, got %+v", gotBody)
	}
	if _, ok := gotBody["logged_in_user"]; ok {
		t.Errorf("expected logged_in_user to be omitted when empty, got %+v", gotBody)
	}
}

func TestGetSignedVerifiesAndDecodesAValidResponse(t *testing.T) {
	publicKeyB64, sign := generateTestKeypair(t)
	body := []byte(`{"list_type":"personnel","value":"Jane Doe"}`)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Signature", sign(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	var out struct {
		ListType string `json:"list_type"`
		Value    string `json:"value"`
	}
	if err := c.GetSigned("/api/v1/gazetteer/pull", &out, publicKeyB64); err != nil {
		t.Fatalf("GetSigned failed: %v", err)
	}
	if out.Value != "Jane Doe" {
		t.Errorf("unexpected decoded value: %+v", out)
	}
}

func TestGetSignedRejectsATamperedResponse(t *testing.T) {
	publicKeyB64, sign := generateTestKeypair(t)
	body := []byte(`{"value":"Jane Doe"}`)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Signature", sign(body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(append(body, ' ')) // tampered after signing
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	var out map[string]string
	if err := c.GetSigned("/api/v1/gazetteer/pull", &out, publicKeyB64); err == nil {
		t.Fatal("expected GetSigned to reject a tampered response body")
	}
}

func TestGetSignedRejectsAResponseWithNoSignatureHeader(t *testing.T) {
	publicKeyB64, _ := generateTestKeypair(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"Jane Doe"}`))
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	var out map[string]string
	if err := c.GetSigned("/api/v1/gazetteer/pull", &out, publicKeyB64); err == nil {
		t.Fatal("expected GetSigned to reject a response with no X-Signature header")
	}
}

func TestRotateTokenSendsCurrentTokenAndReturnsNewOne(t *testing.T) {
	var gotAuth, gotMethod, gotPath string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotMethod = r.Method
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"agent_token": "rotated-token"})
	}))
	defer server.Close()

	c := New(server.URL, "original-token")
	newToken, err := c.RotateToken()
	if err != nil {
		t.Fatalf("RotateToken failed: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Errorf("expected POST, got %s", gotMethod)
	}
	if gotPath != "/api/v1/agent/rotate-token" {
		t.Errorf("expected path /api/v1/agent/rotate-token, got %s", gotPath)
	}
	if gotAuth != "Bearer original-token" {
		t.Errorf("expected the rotate request itself to use the original token, got %q", gotAuth)
	}
	if newToken != "rotated-token" {
		t.Errorf("expected the new token to be returned, got %q", newToken)
	}
}

func TestRotateTokenSwitchesClientToTheNewTokenForSubsequentRequests(t *testing.T) {
	var authHeaders []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		if r.URL.Path == "/api/v1/agent/rotate-token" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"agent_token": "rotated-token"})
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(server.URL, "original-token")
	if _, err := c.RotateToken(); err != nil {
		t.Fatalf("RotateToken failed: %v", err)
	}
	if err := c.Post("/api/v1/heartbeat", map[string]string{}); err != nil {
		t.Fatalf("Post after rotation failed: %v", err)
	}

	if len(authHeaders) != 2 || authHeaders[1] != "Bearer rotated-token" {
		t.Errorf("expected the follow-up request to use the rotated token, got %v", authHeaders)
	}
}

func TestSetTokenIsSafeForConcurrentUseWithSend(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(server.URL, "initial-token")
	done := make(chan struct{})
	go func() {
		for i := 0; i < 100; i++ {
			c.SetToken("token")
		}
		close(done)
	}()
	for i := 0; i < 100; i++ {
		_ = c.Post("/api/v1/heartbeat", map[string]string{})
	}
	<-done
}

func TestPostJSONSendsBearerTokenAndBody(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	err := c.Post("/api/discovery", map[string]any{"agent_version": "0.1.0", "tools": []string{}})
	if err != nil {
		t.Fatalf("Post failed: %v", err)
	}

	if gotAuth != "Bearer issued-token" {
		t.Errorf("expected Authorization header 'Bearer issued-token', got %q", gotAuth)
	}
	if gotPath != "/api/discovery" {
		t.Errorf("expected path /api/discovery, got %s", gotPath)
	}
	if gotBody["agent_version"] != "0.1.0" {
		t.Errorf("unexpected request body: %+v", gotBody)
	}
}

func TestPostJSONReturnsErrorOnServerFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	err := c.Post("/api/discovery", map[string]any{})
	if err == nil {
		t.Fatal("expected an error for a 500 response, got nil")
	}
}

func TestPostJSONReturnsErrorWhenServerUnreachable(t *testing.T) {
	c := New("http://127.0.0.1:1", "issued-token") // nothing listens here
	err := c.Post("/api/discovery", map[string]any{})
	if err == nil {
		t.Fatal("expected an error when the server is unreachable, got nil")
	}
}

func TestPostRawSendsBytesVerbatim(t *testing.T) {
	var gotAuth, gotPath string
	var gotBody []byte

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	raw := []byte(`{"agent_version":"0.1.0","tools":[]}`)
	if err := c.PostRaw("/api/discovery", raw); err != nil {
		t.Fatalf("PostRaw failed: %v", err)
	}

	if gotAuth != "Bearer issued-token" {
		t.Errorf("expected Authorization header 'Bearer issued-token', got %q", gotAuth)
	}
	if gotPath != "/api/discovery" {
		t.Errorf("expected path /api/discovery, got %s", gotPath)
	}
	if string(gotBody) != string(raw) {
		t.Errorf("expected body sent verbatim: got %s, want %s", gotBody, raw)
	}
}

func TestPostRawReturnsErrorOnServerFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	err := c.PostRaw("/api/discovery", []byte(`{}`))
	if err == nil {
		t.Fatal("expected an error for a 500 response, got nil")
	}
}

func TestGetSendsBearerTokenAndDecodesResponse(t *testing.T) {
	var gotAuth, gotMethod, gotPath string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotMethod = r.Method
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]string{{"list_type": "personnel", "value": "Jane Doe"}})
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	var out []map[string]string
	if err := c.Get("/api/agent/gazetteer", &out); err != nil {
		t.Fatalf("Get failed: %v", err)
	}

	if gotMethod != http.MethodGet {
		t.Errorf("expected GET, got %s", gotMethod)
	}
	if gotPath != "/api/agent/gazetteer" {
		t.Errorf("expected path /api/agent/gazetteer, got %s", gotPath)
	}
	if gotAuth != "Bearer issued-token" {
		t.Errorf("expected Authorization header 'Bearer issued-token', got %q", gotAuth)
	}
	if len(out) != 1 || out[0]["value"] != "Jane Doe" {
		t.Errorf("unexpected decoded response: %+v", out)
	}
}

func TestGetReturnsErrorOnServerFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	c := New(server.URL, "bad-token")
	var out []map[string]string
	if err := c.Get("/api/agent/gazetteer", &out); err == nil {
		t.Fatal("expected an error for a 401 response, got nil")
	}
}

func TestDefaultClientRejectsSelfSignedCert(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(server.URL, "issued-token")
	err := c.Post("/api/discovery", map[string]any{})
	if err == nil {
		t.Fatal("expected the default client to reject an unverifiable self-signed cert, got nil error")
	}
}

func TestWithInsecureSkipVerifyAcceptsSelfSignedCert(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	c := New(server.URL, "issued-token", WithInsecureSkipVerify())
	err := c.Post("/api/discovery", map[string]any{})
	if err != nil {
		t.Fatalf("expected WithInsecureSkipVerify to accept the self-signed cert, got: %v", err)
	}
}

func TestStatusErrorClassification(t *testing.T) {
	codes := map[int]struct{ unauthorized, permanent bool }{
		http.StatusUnauthorized:        {true, false},
		http.StatusUnprocessableEntity: {false, true},
		http.StatusBadRequest:          {false, true},
		http.StatusTooManyRequests:     {false, false},
		http.StatusInternalServerError: {false, false},
	}
	for code, want := range codes {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
		}))
		err := New(server.URL, "token").Post("/x", map[string]string{})
		server.Close()

		if IsUnauthorized(err) != want.unauthorized || IsPermanentRejection(err) != want.permanent {
			t.Errorf("status %d: unauthorized=%v permanent=%v, want %+v", code, IsUnauthorized(err), IsPermanentRejection(err), want)
		}
	}
}

func TestUnreachableServerIsNotAPermanentRejection(t *testing.T) {
	err := New("http://127.0.0.1:1", "token").Post("/x", map[string]string{})
	if err == nil || IsPermanentRejection(err) || IsUnauthorized(err) {
		t.Fatalf("expected a transient transport error, got %v", err)
	}
}

func TestIsConflictRecognizesHTTP409(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
	}))
	defer server.Close()

	err := New(server.URL, "").Post("/x", map[string]string{})
	if !IsConflict(err) || IsUnauthorized(err) {
		t.Fatalf("expected a conflict error, got %v", err)
	}
}
