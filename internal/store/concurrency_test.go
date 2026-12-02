package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"repair-ledger/internal/domain"
	"repair-ledger/internal/store"
)

func TestConcurrentRevisionWritersOnlyOneSucceeds(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	created, err := db.Create(ctx, "actor", "create", validStoreEditable())
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			next := created.Editable
			next.Summary = fmt.Sprintf("Writer %d", i)
			_, err := db.Update(ctx, fmt.Sprintf("actor-%d", i), created.ID, 1, next)
			results <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	var success, conflicts int
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, store.ErrRevisionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected writer error: %v", err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("success=%d conflicts=%d, want one each", success, conflicts)
	}
	got, err := db.Get(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != 2 || len(got.Events) != 2 {
		t.Fatalf("revision=%d events=%d, want 2/2", got.Revision, len(got.Events))
	}
}

func TestConcurrentIdenticalCreatesReturnOneCase(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	const writers = 10
	start := make(chan struct{})
	ids := make(chan string, writers)
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			item, err := db.Create(ctx, "actor", "shared-create", validStoreEditable())
			if err != nil {
				errs <- err
				return
			}
			ids <- item.ID
		}()
	}
	close(start)
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Errorf("concurrent create: %v", err)
	}
	unique := map[string]struct{}{}
	for id := range ids {
		unique[id] = struct{}{}
	}
	if len(unique) != 1 {
		t.Fatalf("created IDs = %#v, want one", unique)
	}
	cases, _, err := db.List(ctx, domain.ListOptions{View: domain.ViewAll}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 1 || len(cases[0].Events) != 1 {
		t.Fatalf("cases=%d, want one case with one event", len(cases))
	}
}
