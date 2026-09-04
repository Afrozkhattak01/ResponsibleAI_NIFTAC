// Package queue is the agent's offline outbox: any payload that fails to
// send to the central server is persisted here and retried on the next
// tick, so a temporary network/server outage never loses a discovery
// snapshot or a flagged PII event.
package queue

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type Item struct {
	ID        int64
	Path      string
	Payload   []byte
	CreatedAt time.Time
}

type Queue struct {
	db *sql.DB
}

func Open(path string) (*Queue, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("opening queue db %s: %w", path, err)
	}

	const schema = `
		CREATE TABLE IF NOT EXISTS outbox (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			path TEXT NOT NULL,
			payload BLOB NOT NULL,
			created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("creating outbox table: %w", err)
	}

	return &Queue{db: db}, nil
}

func (q *Queue) Enqueue(path string, payload []byte) (int64, error) {
	result, err := q.db.Exec("INSERT INTO outbox (path, payload) VALUES (?, ?)", path, payload)
	if err != nil {
		return 0, fmt.Errorf("enqueueing item for %s: %w", path, err)
	}
	return result.LastInsertId()
}

func (q *Queue) Pending() ([]Item, error) {
	rows, err := q.db.Query("SELECT id, path, payload, created_at FROM outbox ORDER BY id ASC")
	if err != nil {
		return nil, fmt.Errorf("querying pending items: %w", err)
	}
	defer rows.Close()

	var items []Item
	for rows.Next() {
		var item Item
		if err := rows.Scan(&item.ID, &item.Path, &item.Payload, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scanning pending item: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (q *Queue) Delete(id int64) error {
	if _, err := q.db.Exec("DELETE FROM outbox WHERE id = ?", id); err != nil {
		return fmt.Errorf("deleting item %d: %w", id, err)
	}
	return nil
}

func (q *Queue) Close() error {
	return q.db.Close()
}
