// Package gazetteer fetches and locally caches the personnel/project/
// department lists and structured ID patterns used by Stage 1 detection
// (SRS §2.3c, TRD §3.1). Caching means detection keeps working off the
// last-known lists if the server is briefly unreachable (NFR "Reliability").
package gazetteer

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type Entry struct {
	ListType    string `json:"list_type"`
	Value       string `json:"value"`
	Description string `json:"description"`
}

// StructuredIDPattern is one org-specific structured ID format (e.g. a
// CNIC-style regex), configured by an admin (backend/routers/
// structured_id_patterns.py) rather than hardcoded.
type StructuredIDPattern struct {
	Label   string `json:"label"`
	Pattern string `json:"pattern"`
}

// Snapshot is everything one gazetteer sync returns.
type Snapshot struct {
	Entries              []Entry
	StructuredIDPatterns []StructuredIDPattern
}

// Fetcher is the seam to transport.Client, so this package's logic is
// testable without a real HTTP round trip. GetSigned verifies the
// response's Ed25519 signature (Security Gate Checklist: "signed/verified
// gazetteer/catalog updates") against publicKeyB64 before decoding it.
type Fetcher interface {
	GetSigned(path string, out any, publicKeyB64 string) error
}

// SyncWithCache fetches the current gazetteer from the server and refreshes
// the local cache. If the fetch fails — including a signature that doesn't
// verify against publicKeyB64, which is treated exactly like any other
// fetch failure, never as "close enough to trust" — it falls back to
// whatever was last cached, so a temporary outage or a tampered response
// doesn't blind Stage 1 detection with bad data.
func SyncWithCache(f Fetcher, cachePath string, publicKeyB64 string) (Snapshot, error) {
	snap, err := fetch(f, publicKeyB64)
	if err == nil {
		_ = SaveCache(cachePath, snap) // best-effort; a failed cache write shouldn't fail a successful sync
		return snap, nil
	}

	cached, cacheErr := LoadCache(cachePath)
	if cacheErr != nil {
		return Snapshot{}, fmt.Errorf("fetching gazetteer failed (%v) and no local cache is available (%v)", err, cacheErr)
	}
	return cached, nil
}

// pullResponse mirrors the backend's GET /gazetteer/pull shape
// (backend/routers/agent.py, mounted under the /api/v1 prefix in main.py —
// the "agent" in the router's file/module name isn't part of the URL):
// personnel/project/department lists grouped by type, rather than the flat
// list this package works with internally.
type pullResponse struct {
	Personnel []struct {
		FullName string `json:"full_name"`
	} `json:"personnel"`
	Projects []struct {
		ProjectName string   `json:"project_name"`
		Codenames   []string `json:"codenames"`
	} `json:"projects"`
	Departments []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"departments"`
	StructuredIDPatterns []StructuredIDPattern `json:"structured_id_patterns"`
}

func fetch(f Fetcher, publicKeyB64 string) (Snapshot, error) {
	var resp pullResponse
	if err := f.GetSigned("/api/v1/gazetteer/pull", &resp, publicKeyB64); err != nil {
		return Snapshot{}, fmt.Errorf("fetching gazetteer: %w", err)
	}
	return Snapshot{Entries: flatten(resp), StructuredIDPatterns: resp.StructuredIDPatterns}, nil
}

// flatten turns the grouped pull response into the flat entry list Stage
// 1/2 match against. A project's codenames become their own "project"
// entries alongside its proper name, so a codename mention is caught the
// same way the project's real name would be.
func flatten(resp pullResponse) []Entry {
	var entries []Entry
	for _, p := range resp.Personnel {
		entries = append(entries, Entry{ListType: "personnel", Value: p.FullName})
	}
	for _, p := range resp.Projects {
		entries = append(entries, Entry{ListType: "project", Value: p.ProjectName})
		for _, codename := range p.Codenames {
			entries = append(entries, Entry{ListType: "project", Value: codename})
		}
	}
	for _, d := range resp.Departments {
		entries = append(entries, Entry{ListType: "department", Value: d.Name, Description: d.Description})
	}
	return entries
}

func LoadCache(path string) (Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Snapshot{}, fmt.Errorf("reading gazetteer cache %s: %w", path, err)
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return Snapshot{}, fmt.Errorf("parsing gazetteer cache %s: %w", path, err)
	}
	return snap, nil
}

func SaveCache(path string, snap Snapshot) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating gazetteer cache directory: %w", err)
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding gazetteer cache: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("writing gazetteer cache %s: %w", path, err)
	}
	return nil
}

func FilterByListType(entries []Entry, listType string) []Entry {
	var out []Entry
	for _, e := range entries {
		if e.ListType == listType {
			out = append(out, e)
		}
	}
	return out
}
