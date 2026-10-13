package captureapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"ai-usage-monitor/agent/coverage"
)

func ping(t *testing.T, h *PingHandler, auth, body string) (*httptest.ResponseRecorder, []coverage.Ping) {
	t.Helper()
	var recorded []coverage.Ping
	h.Record = func(p coverage.Ping) { recorded = append(recorded, p) }
	req := httptest.NewRequest(http.MethodPost, "/extension-ping", bytes.NewBufferString(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, recorded
}

func TestPingWithValidTokenRecordsActive(t *testing.T) {
	rec, got := ping(t, &PingHandler{Token: "secret"}, "Bearer secret",
		`{"browser":"chrome","extension_version":"0.2.0","incognito_allowed":false}`)

	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"token_ok":true`)) {
		t.Fatalf("unexpected response %d %s", rec.Code, rec.Body.String())
	}
	if len(got) != 1 || got[0].Browser != "Chrome" || got[0].State != coverage.StateActive || got[0].ExtensionVersion != "0.2.0" {
		t.Fatalf("unexpected ping: %+v", got)
	}
	if got[0].IncognitoAllowed == nil || *got[0].IncognitoAllowed {
		t.Errorf("expected incognito_allowed=false to be kept, got %+v", got[0].IncognitoAllowed)
	}
}

func TestPingWithoutTokenRecordsNoToken(t *testing.T) {
	rec, got := ping(t, &PingHandler{Token: "secret"}, "", `{"browser":"Edge"}`)
	if rec.Code != http.StatusOK || got[0].State != coverage.StateNoToken {
		t.Fatalf("expected no_token, got %d %+v", rec.Code, got)
	}
	_, got = ping(t, &PingHandler{Token: "secret"}, "Bearer ", `{"browser":"Edge"}`)
	if got[0].State != coverage.StateNoToken {
		t.Fatalf("expected an empty bearer token to count as no token, got %+v", got)
	}
}

func TestPingWithWrongTokenRecordsRejected(t *testing.T) {
	_, got := ping(t, &PingHandler{Token: "secret"}, "Bearer stale", `{"browser":"Firefox"}`)
	if got[0].State != coverage.StateTokenRejected {
		t.Fatalf("expected token_rejected, got %+v", got)
	}
}

func TestPingCannotReportActiveWhenAgentHasNoToken(t *testing.T) {
	_, got := ping(t, &PingHandler{Token: ""}, "Bearer anything", `{"browser":"Chrome"}`)
	if got[0].State == coverage.StateActive {
		t.Fatalf("an unconfigured agent must never record a browser as active, got %+v", got)
	}
}

func TestPingSanitizesBrowserAndVersion(t *testing.T) {
	_, got := ping(t, &PingHandler{Token: "secret"}, "Bearer secret", `{"browser":"<img>","extension_version":"1.0; drop"}`)
	if got[0].Browser != "Other" || got[0].ExtensionVersion != "" {
		t.Fatalf("expected unknown browser and invalid version to be neutralized, got %+v", got)
	}
}

func TestPingRejectsNonPostAndOversizedBodies(t *testing.T) {
	h := &PingHandler{Token: "secret", Record: func(coverage.Ping) { t.Fatal("nothing should be recorded") }}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/extension-ping", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("expected 405 for GET, got %d", rec.Code)
	}

	big := `{"browser":"` + string(bytes.Repeat([]byte("a"), 5000)) + `"}`
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/extension-ping", bytes.NewBufferString(big)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for an oversized body, got %d", rec.Code)
	}
}
