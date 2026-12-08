package apitest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PauseStream makes every transaction that appends the next event to the
// stream wait, holding whatever it has locked so far, until resume is
// called, so a test can run another request at that exact point of a
// first one and race them deterministically. It holds an uncommitted event
// at the stream's next version, written as the owner; resume rolls it back.
// The test resumes the stream itself, at the latest when it ends.
func (a *App) PauseStream(t testing.TB, subject uuid.UUID) (resume func()) {
	t.Helper()

	ctx := context.WithoutCancel(t.Context())

	conn, err := pgx.Connect(ctx, a.ownerURL)
	if err != nil {
		t.Fatalf("connect as owner: %v", err)
	}

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}

	_, err = tx.Exec(ctx, `INSERT INTO event_store (id, source, type, subject, time, datacontenttype, streamtype,
			streamversion, data)
		VALUES (gen_random_uuid(), 'apitest', 'apitest.pause', $1, now(), 'application/json', 'apitest',
			COALESCE((SELECT max(streamversion) FROM event_store WHERE subject = $1), 0) + 1, '{}')`, subject)
	if err != nil {
		t.Fatalf("pause stream %s: %v", subject, err)
	}

	var once sync.Once

	resume = func() {
		once.Do(func() {
			_ = tx.Rollback(ctx)
			_ = conn.Close(ctx)
		})
	}
	t.Cleanup(resume)

	return resume
}

// AwaitLocked waits until at least n of the application's transactions
// wait for a lock, or until done reports true, such as when a request it
// races has finished instead of waiting.
func (a *App) AwaitLocked(t testing.TB, n int, done func() bool) {
	t.Helper()

	const timeout = 10 * time.Second

	deadline := time.Now().Add(timeout)

	for {
		if done != nil && done() {
			return
		}

		var waiting int
		if err := a.appPool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatalf("count waiting transactions: %v", err)
		}

		if waiting >= n {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf("%d transactions wait for a lock after %s, want %d", waiting, timeout, n)
		}

		time.Sleep(5 * time.Millisecond) //nolint:forbidigo // polling the database, nothing to wait on
	}
}
