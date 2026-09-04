package queue

import (
	"path/filepath"
	"testing"
)

func openTestQueue(t *testing.T) *Queue {
	t.Helper()
	path := filepath.Join(t.TempDir(), "outbox.db")
	q, err := Open(path)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	t.Cleanup(func() { _ = q.Close() })
	return q
}

func TestPendingIsEmptyOnFreshQueue(t *testing.T) {
	q := openTestQueue(t)

	items, err := q.Pending()
	if err != nil {
		t.Fatalf("Pending failed: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected 0 pending items on a fresh queue, got %d", len(items))
	}
}

func TestEnqueueThenPendingReturnsItem(t *testing.T) {
	q := openTestQueue(t)

	id, err := q.Enqueue("/api/discovery", []byte(`{"agent_version":"0.1.0"}`))
	if err != nil {
		t.Fatalf("Enqueue failed: %v", err)
	}
	if id == 0 {
		t.Fatal("expected a non-zero id from Enqueue")
	}

	items, err := q.Pending()
	if err != nil {
		t.Fatalf("Pending failed: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 pending item, got %d", len(items))
	}
	if items[0].Path != "/api/discovery" {
		t.Errorf("expected path /api/discovery, got %s", items[0].Path)
	}
	if string(items[0].Payload) != `{"agent_version":"0.1.0"}` {
		t.Errorf("unexpected payload: %s", items[0].Payload)
	}
}

func TestPendingReturnsItemsInFIFOOrder(t *testing.T) {
	q := openTestQueue(t)

	_, _ = q.Enqueue("/api/discovery", []byte("first"))
	_, _ = q.Enqueue("/api/events", []byte("second"))
	_, _ = q.Enqueue("/api/discovery", []byte("third"))

	items, err := q.Pending()
	if err != nil {
		t.Fatalf("Pending failed: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 pending items, got %d", len(items))
	}
	want := []string{"first", "second", "third"}
	for i, w := range want {
		if string(items[i].Payload) != w {
			t.Errorf("item %d: expected payload %q, got %q", i, w, items[i].Payload)
		}
	}
}

func TestDeleteRemovesItemFromPending(t *testing.T) {
	q := openTestQueue(t)

	id, _ := q.Enqueue("/api/discovery", []byte("payload"))

	if err := q.Delete(id); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}

	items, err := q.Pending()
	if err != nil {
		t.Fatalf("Pending failed: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected 0 pending items after Delete, got %d", len(items))
	}
}

func TestQueuePersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outbox.db")

	q1, err := Open(path)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	_, _ = q1.Enqueue("/api/discovery", []byte("persisted"))
	_ = q1.Close()

	q2, err := Open(path)
	if err != nil {
		t.Fatalf("re-Open failed: %v", err)
	}
	defer q2.Close()

	items, err := q2.Pending()
	if err != nil {
		t.Fatalf("Pending failed: %v", err)
	}
	if len(items) != 1 || string(items[0].Payload) != "persisted" {
		t.Fatalf("expected the enqueued item to survive reopen, got %+v", items)
	}
}
