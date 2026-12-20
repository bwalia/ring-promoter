package store

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// TestLockDoesNotStarveQueries reproduces the start-up deadlock of 2026-12-19:
// a restart resumed 22 pending operations on 9 apps at once. Each took its
// app's advisory lock and then needed a connection to run a query. When locks
// shared the 10-connection query pool, holders and waiters filled it and no
// holder could ever run its query. Locks now have their own pool.
//
// Needs a disposable database: RP_TEST_POSTGRES_DSN=postgres://...
func TestLockDoesNotStarveQueries(t *testing.T) {
	dsn := os.Getenv("RP_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("RP_TEST_POSTGRES_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p, err := NewPostgres(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	const ops, apps = 25, 9
	var wg sync.WaitGroup
	errs := make(chan error, ops)
	for i := 0; i < ops; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			unlock, err := p.Lock(ctx, fmt.Sprintf("app:test-%d", i%apps))
			if err != nil {
				errs <- err
				return
			}
			defer unlock()
			// The work an operation does while it holds the lock.
			var one int
			if err := p.db.QueryRowContext(ctx, "SELECT 1 FROM pg_sleep(0.05)").Scan(&one); err != nil {
				errs <- fmt.Errorf("query while holding lock %d: %w", i, err)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
