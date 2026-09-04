package gazetteer

import (
	"errors"
	"path/filepath"
	"testing"
)

type fakeFetcher struct {
	resp         pullResponse
	err          error
	gotPublicKey string
}

func (f *fakeFetcher) GetSigned(path string, out any, publicKeyB64 string) error {
	f.gotPublicKey = publicKeyB64
	if f.err != nil {
		return f.err
	}
	*(out.(*pullResponse)) = f.resp
	return nil
}

func TestSyncWithCacheFetchesFromServerAndCachesLocally(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "gazetteer.json")
	fetcher := &fakeFetcher{resp: pullResponse{
		Personnel: []struct {
			FullName string `json:"full_name"`
		}{{FullName: "Jane Doe"}},
	}}

	snap, err := SyncWithCache(fetcher, cachePath, "test-public-key")
	if err != nil {
		t.Fatalf("SyncWithCache failed: %v", err)
	}
	if len(snap.Entries) != 1 || snap.Entries[0].Value != "Jane Doe" {
		t.Fatalf("unexpected entries: %+v", snap.Entries)
	}

	cached, err := LoadCache(cachePath)
	if err != nil {
		t.Fatalf("expected cache file to be written: %v", err)
	}
	if len(cached.Entries) != 1 || cached.Entries[0].Value != "Jane Doe" {
		t.Fatalf("unexpected cached entries: %+v", cached.Entries)
	}
}

func TestSyncWithCacheIncludesStructuredIDPatterns(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "gazetteer.json")
	fetcher := &fakeFetcher{resp: pullResponse{
		StructuredIDPatterns: []StructuredIDPattern{{Label: "CNIC", Pattern: `\d{5}-\d{7}-\d`}},
	}}

	snap, err := SyncWithCache(fetcher, cachePath, "test-public-key")
	if err != nil {
		t.Fatalf("SyncWithCache failed: %v", err)
	}
	if len(snap.StructuredIDPatterns) != 1 || snap.StructuredIDPatterns[0].Label != "CNIC" {
		t.Fatalf("unexpected structured ID patterns: %+v", snap.StructuredIDPatterns)
	}

	cached, err := LoadCache(cachePath)
	if err != nil {
		t.Fatalf("expected cache file to be written: %v", err)
	}
	if len(cached.StructuredIDPatterns) != 1 || cached.StructuredIDPatterns[0].Pattern != `\d{5}-\d{7}-\d` {
		t.Fatalf("unexpected cached structured ID patterns: %+v", cached.StructuredIDPatterns)
	}
}

func TestFetchFlattensProjectCodenamesAsSeparateEntries(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "gazetteer.json")
	fetcher := &fakeFetcher{resp: pullResponse{
		Projects: []struct {
			ProjectName string   `json:"project_name"`
			Codenames   []string `json:"codenames"`
		}{{ProjectName: "Project Nightingale", Codenames: []string{"Songbird", "PN"}}},
	}}

	snap, err := SyncWithCache(fetcher, cachePath, "test-public-key")
	if err != nil {
		t.Fatalf("SyncWithCache failed: %v", err)
	}
	if len(snap.Entries) != 3 {
		t.Fatalf("expected the project plus 2 codenames as separate entries, got %+v", snap.Entries)
	}
	for _, e := range snap.Entries {
		if e.ListType != "project" {
			t.Errorf("expected all flattened entries to be list_type=project, got %+v", e)
		}
	}
}

func TestFetchFlattensDepartmentsWithDescription(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "gazetteer.json")
	fetcher := &fakeFetcher{resp: pullResponse{
		Departments: []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		}{{Name: "Engineering", Description: "Builds the core product"}},
	}}

	snap, err := SyncWithCache(fetcher, cachePath, "test-public-key")
	if err != nil {
		t.Fatalf("SyncWithCache failed: %v", err)
	}
	if len(snap.Entries) != 1 || snap.Entries[0].ListType != "department" || snap.Entries[0].Description != "Builds the core product" {
		t.Fatalf("unexpected entries: %+v", snap.Entries)
	}
}

func TestSyncWithCacheFallsBackToCacheWhenServerUnreachable(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "gazetteer.json")

	seed := Snapshot{Entries: []Entry{{ListType: "project", Value: "Project Nightingale"}}}
	if err := SaveCache(cachePath, seed); err != nil {
		t.Fatalf("seeding cache: %v", err)
	}

	fetcher := &fakeFetcher{err: errors.New("connection refused")}
	snap, err := SyncWithCache(fetcher, cachePath, "test-public-key")
	if err != nil {
		t.Fatalf("expected fallback to cache to succeed, got error: %v", err)
	}
	if len(snap.Entries) != 1 || snap.Entries[0].Value != "Project Nightingale" {
		t.Fatalf("expected cached entries as fallback, got: %+v", snap.Entries)
	}
}

func TestSyncWithCacheReturnsErrorWhenServerFailsAndNoCacheExists(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "gazetteer.json")
	fetcher := &fakeFetcher{err: errors.New("connection refused")}

	_, err := SyncWithCache(fetcher, cachePath, "test-public-key")
	if err == nil {
		t.Fatal("expected an error when both fetch and cache fail, got nil")
	}
}

func TestSyncWithCachePassesThePublicKeyToGetSigned(t *testing.T) {
	cachePath := filepath.Join(t.TempDir(), "gazetteer.json")
	fetcher := &fakeFetcher{}

	if _, err := SyncWithCache(fetcher, cachePath, "the-configured-public-key"); err != nil {
		t.Fatalf("SyncWithCache failed: %v", err)
	}
	if fetcher.gotPublicKey != "the-configured-public-key" {
		t.Errorf("expected GetSigned to receive the configured public key, got %q", fetcher.gotPublicKey)
	}
}

func TestFilterByListType(t *testing.T) {
	entries := []Entry{
		{ListType: "personnel", Value: "Jane Doe"},
		{ListType: "project", Value: "Project Nightingale"},
		{ListType: "personnel", Value: "John Smith"},
	}

	personnel := FilterByListType(entries, "personnel")
	if len(personnel) != 2 {
		t.Fatalf("expected 2 personnel entries, got %d", len(personnel))
	}
	for _, e := range personnel {
		if e.ListType != "personnel" {
			t.Errorf("FilterByListType leaked a non-matching entry: %+v", e)
		}
	}
}
