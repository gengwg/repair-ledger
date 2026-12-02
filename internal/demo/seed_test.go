package demo_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"repair-ledger/internal/demo"
	"repair-ledger/internal/domain"
	"repair-ledger/internal/store"
)

func TestSeedRejectsUnknownTargetPhase(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "invalid-seed.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	input := strings.NewReader(`[{"key":"invalid","case":{"summary":"Invalid synthetic seed","site":"example-site","contractingProvider":"example-vendor","owner":"example-owner","assets":[{"facility":"example-facility","chassisSerial":"CHASSIS-EXAMPLE"}],"phase":"unknown","blockedOn":"none","verificationStatus":"pending","returnToServiceStatus":"pending"}}]`)
	if err := demo.Seed(context.Background(), db, input); err == nil {
		t.Fatal("expected unknown target phase to be rejected")
	}
}

func TestSeedFailureAfterFirstRecordLeavesNoPartialData(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "atomic-seed.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	payload := `[
		{"key":"valid-first","case":{"summary":"Valid first case","site":"example-site","contractingProvider":"example-vendor","owner":"example-owner","assets":[{"facility":"example-facility","chassisSerial":"CHASSIS-EXAMPLE-ONE"}],"phase":"triage","blockedOn":"none","verificationStatus":"pending","returnToServiceStatus":"pending"}},
		{"key":"invalid-second","case":{"summary":"Invalid second case","site":"example-site","contractingProvider":"example-vendor","owner":"example-owner","assets":[{"facility":"example-facility","chassisSerial":"CHASSIS-EXAMPLE-TWO"}],"phase":"closed","blockedOn":"none","verificationStatus":"pending","returnToServiceStatus":"approved"}}
	]`
	for attempt := 0; attempt < 2; attempt++ {
		if err := demo.Seed(context.Background(), db, strings.NewReader(payload)); err == nil {
			t.Fatalf("attempt %d: expected second record to fail", attempt)
		}
		cases, _, err := db.List(context.Background(), domain.ListOptions{View: domain.ViewAll}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if len(cases) != 0 {
			t.Fatalf("attempt %d left %d partial records", attempt, len(cases))
		}
	}
}

func TestSeedScenariosAndRepeat(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "seed.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	input, err := os.Open("../../examples/seed.json")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if err := demo.Seed(context.Background(), db, input); err != nil {
		t.Fatal(err)
	}
	cases, warnings, err := db.List(context.Background(), domain.ListOptions{View: domain.ViewAll}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 4 {
		t.Fatalf("seeded cases=%d, want 4", len(cases))
	}
	var multiAsset, closed bool
	for _, item := range cases {
		if item.Summary == "Intermittent accelerator errors on two nodes" && len(item.Assets) == 2 {
			multiAsset = true
		}
		if item.Phase == domain.PhaseClosed {
			closed = item.VerificationStatus == domain.VerificationPassed && item.VerificationSummary != "" && item.ReturnToServiceStatus == domain.ReturnApproved && len(item.Events) == 6
		}
	}
	if !multiAsset || !closed {
		t.Fatalf("missing scenarios: multiAsset=%v verifiedClosed=%v", multiAsset, closed)
	}
	if len(warnings) != 1 || len(warnings[0].CaseIDs) != 2 || warnings[0].TicketID != "ticket-1001" {
		t.Fatalf("duplicate warning=%#v", warnings)
	}
	overdue, _, err := db.List(context.Background(), domain.ListOptions{View: domain.ViewOverdue}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(overdue) != 1 || overdue[0].Summary != "Overdue power shelf assessment" {
		t.Fatalf("overdue cases=%#v", overdue)
	}

	before := make(map[string]int, len(cases))
	for _, item := range cases {
		before[item.ID] = len(item.Events)
	}
	if err := demo.Seed(context.Background(), db, input); err != nil {
		t.Fatal(err)
	}
	after, _, err := db.List(context.Background(), domain.ListOptions{View: domain.ViewAll}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]int, len(after))
	for _, item := range after {
		got[item.ID] = len(item.Events)
	}
	if !reflect.DeepEqual(got, before) {
		t.Fatalf("repeat changed seed: before=%#v after=%#v", before, got)
	}
}
