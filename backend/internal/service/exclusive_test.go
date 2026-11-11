package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/testdb"
)

// Several copies start at once: the start-up work never overlaps, and every copy gets its turn.
func TestRunExclusiveNeverOverlaps(t *testing.T) {
	locks := repository.NewLockRepository(testdb.New(t))
	var inside, maxInside, done atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := RunExclusive(context.Background(), locks, "startup", time.Minute, 10*time.Second, 5*time.Millisecond, func(context.Context) error {
				n := inside.Add(1)
				for {
					m := maxInside.Load()
					if n <= m || maxInside.CompareAndSwap(m, n) {
						break
					}
				}
				time.Sleep(15 * time.Millisecond)
				inside.Add(-1)
				done.Add(1)
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if maxInside.Load() != 1 || done.Load() != 6 {
		t.Errorf("max concurrent %d, finished %d of 6", maxInside.Load(), done.Load())
	}
}

func TestRunExclusiveLeaseAndRelease(t *testing.T) {
	ctx := context.Background()
	locks := repository.NewLockRepository(testdb.New(t))
	now := time.Now()
	if ok, _ := locks.TryAcquire(ctx, "x", "a", time.Minute, now); !ok {
		t.Fatal("a free lock was not taken")
	}
	if ok, _ := locks.TryAcquire(ctx, "x", "b", time.Minute, now); ok {
		t.Fatal("a held lock was taken")
	}
	_ = locks.Release(ctx, "x", "b") // not the owner: leaves it alone
	if ok, _ := locks.TryAcquire(ctx, "x", "b", time.Minute, now); ok {
		t.Fatal("a stranger's release freed the lock")
	}
	if ok, _ := locks.TryAcquire(ctx, "x", "b", time.Minute, now.Add(2*time.Minute)); !ok {
		t.Fatal("a crashed holder's lease did not run out")
	}
	// a waiter gives up after maxWait, and a failing fn still releases the lock
	short := RunExclusive(ctx, locks, "x", time.Minute, 30*time.Millisecond, 5*time.Millisecond, func(context.Context) error { return nil })
	if !errors.Is(short, ErrLockWait) {
		t.Errorf("waiting for a held lock: %v", short)
	}
	boom := errors.New("boom")
	if err := RunExclusive(ctx, locks, "y", time.Minute, time.Second, 5*time.Millisecond, func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("fn error: %v", err)
	}
	if ok, _ := locks.TryAcquire(ctx, "y", "c", time.Minute, time.Now()); !ok {
		t.Error("the lock was not released after fn failed")
	}
}
