package captureapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"ai-usage-monitor/agent/coverage"
)

// PingHandler receives the browser extension's periodic check-in
// (POST /extension-ping). Unlike /capture it accepts requests without a
// valid token, because "the extension is installed but has no token" is
// exactly the condition admins need to see. The token only decides the
// recorded state: a ping can report a browser as healthy ("active") only
// when it carries the right token, so another local process can raise a
// false alarm but never hide a broken extension.
type PingHandler struct {
	Token  string
	Record func(coverage.Ping)
	// Now is overridable for tests.
	Now func() time.Time
}

type pingRequest struct {
	Browser          string `json:"browser"`
	ExtensionVersion string `json:"extension_version"`
	IncognitoAllowed *bool  `json:"incognito_allowed"`
}

var extensionVersionPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+){0,3}$`)

func (h *PingHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req pingRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "malformed request body", http.StatusBadRequest)
		return
	}

	state := coverage.StateActive
	presented, hasBearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	switch {
	case !hasBearer || presented == "":
		state = coverage.StateNoToken
	case !isAuthorized(r, h.Token):
		state = coverage.StateTokenRejected
	}

	version := ""
	if extensionVersionPattern.MatchString(req.ExtensionVersion) {
		version = req.ExtensionVersion
	}
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	h.Record(coverage.Ping{
		Browser:          coverage.NormalizeBrowser(req.Browser),
		ExtensionVersion: version,
		State:            state,
		IncognitoAllowed: req.IncognitoAllowed,
		At:               now(),
	})

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"token_ok": state == coverage.StateActive})
}
