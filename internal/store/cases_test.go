package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"repair-ledger/internal/domain"
	"repair-ledger/internal/store"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "cases.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	return db
}

func validStoreEditable() domain.Editable {
	due := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	return domain.Editable{
		Summary:             "Replace synthetic accelerator",
		Description:         "Synthetic test case",
		Site:                "example-site-a",
		ContractingProvider: "example-vendor",
		SiteOperator:        "example-operator",
		Assets: []domain.Asset{{
			Facility: "example-facility", MachineHint: "example-node-001", ChassisSerial: "CHASSIS-EXAMPLE-001",
			Components: []domain.Component{{
				Kind: "accelerator", Slot: "0", Serial: "GPU-EXAMPLE-001", UUID: "10000000-0000-4000-8000-000000000001",
				ReplacementSerial: "GPU-EXAMPLE-901", ReplacementUUID: "10000000-0000-4000-8000-000000000901",
			}},
		}},
		ExternalRefs: []domain.ExternalRef{{
			System: "support-portal", Provider: "example-vendor", TicketID: "ticket-1001",
			URL: "https://tickets.example/cases/1001", Role: "support", RawStatus: "awaiting part",
		}},
		Owner: "example-owner", NextAction: "Arrange repair", NextActionOwner: "example-owner", NextActionDueAt: &due,
		Phase: domain.PhaseTriage, BlockedOn: domain.BlockedNone,
		VerificationStatus: domain.VerificationPending, ReturnToServiceStatus: domain.ReturnPending,
	}
}

func TestCreateGetRoundTripAndIdempotentReplay(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	input := validStoreEditable()
	first, err := db.Create(ctx, "test-actor", "create-1", input)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == "" || first.Revision != 1 || len(first.Events) != 1 || first.Events[0].Actor != "test-actor" {
		t.Fatalf("unexpected created case: %#v", first)
	}
	if !first.CreatedAt.Equal(first.UpdatedAt) || first.CreatedAt.Location() != time.UTC {
		t.Fatalf("timestamps not initialized in UTC: %s %s", first.CreatedAt, first.UpdatedAt)
	}
	got, err := db.Get(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, first) {
		t.Fatalf("round trip mismatch:\n got %#v\nwant %#v", got, first)
	}
	replay, err := db.Create(ctx, "test-actor", "create-1", input)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(replay, first) {
		t.Fatalf("replay changed result:\n got %#v\nwant %#v", replay, first)
	}
}

func TestCreateRejectsSameKeyWithDifferentRequest(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	input := validStoreEditable()
	if _, err := db.Create(ctx, "test-actor", "create-1", input); err != nil {
		t.Fatal(err)
	}
	input.Summary = "A different repair"
	if _, err := db.Create(ctx, "test-actor", "create-1", input); !errors.Is(err, store.ErrIdempotencyConflict) {
		t.Fatalf("got %v, want ErrIdempotencyConflict", err)
	}
}

func TestUpdateRevisionConflictAndNormalizedNoOp(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	created, err := db.Create(ctx, "test-actor", "create-1", validStoreEditable())
	if err != nil {
		t.Fatal(err)
	}
	next := created.Editable
	next.Summary = "Updated repair summary"
	updated, err := db.Update(ctx, "test-actor", created.ID, 1, next)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 || len(updated.Events) != 2 || updated.Summary != next.Summary {
		t.Fatalf("unexpected update: %#v", updated)
	}
	stale := updated.Editable
	stale.Summary = "Stale overwrite"
	if _, err := db.Update(ctx, "stale-actor", created.ID, 1, stale); !errors.Is(err, store.ErrRevisionConflict) {
		t.Fatalf("got %v, want ErrRevisionConflict", err)
	}
	noop := updated.Editable
	noop.Summary = "  " + updated.Summary + "  "
	replayed, err := db.Update(ctx, "test-actor", created.ID, 2, noop)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Revision != 2 || len(replayed.Events) != 2 || !replayed.UpdatedAt.Equal(updated.UpdatedAt) {
		t.Fatalf("no-op wrote changes: %#v", replayed)
	}
}

func TestClosedCaseRejectsChangeButAllowsNoOp(t *testing.T) {
	db := openStore(t)
	closed := closeCase(t, db)
	changed := closed.Editable
	changed.Summary = "Rewrite history"
	if _, err := db.Update(context.Background(), "test-actor", closed.ID, closed.Revision, changed); !errors.Is(err, domain.ErrClosed) {
		t.Fatalf("got %v, want ErrClosed", err)
	}
	got, err := db.Update(context.Background(), "test-actor", closed.ID, closed.Revision, closed.Editable)
	if err != nil {
		t.Fatalf("closed no-op rejected: %v", err)
	}
	if !reflect.DeepEqual(got, closed) {
		t.Fatal("closed no-op changed the case")
	}
}

func TestRelatedCaseResetsWorkAndLinksRecurrenceGroup(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	source := closeCase(t, db)
	related, err := db.CreateRelated(ctx, "test-actor", "related-1", source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if related.Phase != domain.PhaseTriage || related.Revision != 1 || len(related.Events) != 1 {
		t.Fatalf("unexpected related case: %#v", related)
	}
	if related.Assets[0].Components[0].ReplacementSerial != "" || related.Assets[0].Components[0].ReplacementUUID != "" {
		t.Fatal("related case retained replacement identities")
	}
	if !reflect.DeepEqual(related.RelatedCaseIDs, []string{source.ID}) {
		t.Fatalf("related IDs = %#v, want source", related.RelatedCaseIDs)
	}
	old, err := db.Get(ctx, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if old.Revision != source.Revision || !reflect.DeepEqual(old.RelatedCaseIDs, []string{related.ID}) {
		t.Fatalf("source was rewritten or relation missing: %#v", old)
	}
	third, err := db.CreateRelated(ctx, "test-actor", "related-2", related.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantThirdLinks := []string{source.ID, related.ID}
	sort.Strings(wantThirdLinks)
	if !reflect.DeepEqual(third.RelatedCaseIDs, wantThirdLinks) {
		t.Fatalf("recurrence group links = %#v, want %#v", third.RelatedCaseIDs, wantThirdLinks)
	}
}

func TestEventHistoryRetainsLatestHundredNewestFirst(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	current, err := db.Create(ctx, "creator", "events", validStoreEditable())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 105; i++ {
		next := current.Editable
		next.Description = fmt.Sprintf("Synthetic update %d", i)
		current, err = db.Update(ctx, fmt.Sprintf("actor-%d", i), current.ID, current.Revision, next)
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(current.Events) != 100 {
		t.Fatalf("events=%d, want 100", len(current.Events))
	}
	if current.Events[0].Actor != "actor-104" || current.Events[99].Actor != "actor-5" {
		t.Fatalf("unexpected retained range: newest=%q oldest=%q", current.Events[0].Actor, current.Events[99].Actor)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var stored int
	if err := raw.QueryRow("SELECT count(*) FROM events").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 100 {
		t.Fatalf("stored events=%d, want retention at 100", stored)
	}
}

func TestListUsesPinnedTimeAndReturnsHydratedWarnings(t *testing.T) {
	db := openStore(t)
	ctx := context.Background()
	input := validStoreEditable()
	first, err := db.Create(ctx, "actor", "one", input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.Create(ctx, "actor", "two", input)
	if err != nil {
		t.Fatal(err)
	}
	asOf := first.NextActionDueAt.Add(time.Microsecond)
	cases, warnings, err := db.List(ctx, domain.ListOptions{View: domain.ViewOverdue}, asOf)
	if err != nil {
		t.Fatal(err)
	}
	wantWarningCases := []string{first.ID, second.ID}
	sort.Strings(wantWarningCases)
	if len(cases) != 2 || len(warnings) != 1 || !reflect.DeepEqual(warnings[0].CaseIDs, wantWarningCases) {
		t.Fatalf("cases=%d warnings=%#v", len(cases), warnings)
	}
	for _, item := range cases {
		if len(item.Events) != 1 {
			t.Fatalf("list did not hydrate events: %#v", item)
		}
	}
}

func closeCase(t *testing.T, db *store.Store) domain.Case {
	t.Helper()
	ctx := context.Background()
	current, err := db.Create(ctx, "test-actor", "close-"+t.Name(), validStoreEditable())
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []domain.Phase{
		domain.PhaseProviderEngaged, domain.PhaseMaintenanceScheduled, domain.PhaseRepairComplete,
		domain.PhaseVerification, domain.PhaseClosed,
	} {
		next := current.Editable
		next.Phase = phase
		if phase == domain.PhaseClosed {
			next.VerificationStatus = domain.VerificationPassed
			next.VerificationSummary = "Synthetic verification passed"
			next.ReturnToServiceStatus = domain.ReturnApproved
			next.CompletedAction = "Replaced synthetic accelerator"
		}
		current, err = db.Update(ctx, "test-actor", current.ID, current.Revision, next)
		if err != nil {
			t.Fatalf("advance to %s: %v", phase, err)
		}
	}
	return current
}
