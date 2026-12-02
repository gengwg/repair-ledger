package domain_test

import (
	"reflect"
	"testing"
	"time"

	"repair-ledger/internal/domain"
)

func listedCase(id string, created time.Time, phase domain.Phase) domain.Case {
	item := validCase(phase)
	item.ID = id
	item.CreatedAt = created
	return item
}

func TestFilterCasesOverdueUsesStrictServerBoundary(t *testing.T) {
	asOf := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	equal := listedCase("equal", asOf.Add(-time.Hour), domain.PhaseTriage)
	before := listedCase("before", asOf.Add(-2*time.Hour), domain.PhaseTriage)
	closed := listedCase("closed", asOf.Add(-3*time.Hour), domain.PhaseClosed)
	noDue := listedCase("no-due", asOf.Add(-4*time.Hour), domain.PhaseTriage)
	justBefore := asOf.Add(-time.Microsecond)
	*equal.NextActionDueAt = asOf
	*before.NextActionDueAt = justBefore
	*closed.NextActionDueAt = justBefore
	noDue.NextActionDueAt = nil

	got := domain.FilterCases([]domain.Case{noDue, equal, closed, before}, domain.ListOptions{View: domain.ViewOverdue}, asOf)
	if len(got) != 1 || got[0].ID != "before" {
		t.Fatalf("overdue IDs = %#v, want only before", caseIDs(got))
	}
}

func TestFilterCasesSupportsCombinedFiltersAndStableOrder(t *testing.T) {
	asOf := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	one := listedCase("b", asOf.Add(-time.Hour), domain.PhaseTriage)
	two := listedCase("a", asOf.Add(-time.Hour), domain.PhaseProviderEngaged)
	three := listedCase("c", asOf.Add(-2*time.Hour), domain.PhaseProviderEngaged)
	other := listedCase("d", asOf.Add(-3*time.Hour), domain.PhaseProviderEngaged)
	other.Owner = "someone-else"

	got := domain.FilterCases([]domain.Case{one, other, two, three}, domain.ListOptions{
		View: domain.ViewAll, Phase: domain.PhaseProviderEngaged, Site: "example-site-a",
		Provider: "example-vendor", Owner: "example-owner", BlockedOn: domain.BlockedNone,
	}, asOf)
	if want := []string{"c", "a"}; !reflect.DeepEqual(caseIDs(got), want) {
		t.Fatalf("IDs = %#v, want %#v", caseIDs(got), want)
	}
}

func TestFilterCasesDefaultsToActive(t *testing.T) {
	asOf := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	active := listedCase("active", asOf, domain.PhaseVerification)
	closed := listedCase("closed", asOf.Add(-time.Hour), domain.PhaseClosed)
	got := domain.FilterCases([]domain.Case{closed, active}, domain.ListOptions{}, asOf)
	if want := []string{"active"}; !reflect.DeepEqual(caseIDs(got), want) {
		t.Fatalf("IDs = %#v, want %#v", caseIDs(got), want)
	}
}

func TestFindDuplicatesOnlyGroupsDistinctActiveCases(t *testing.T) {
	asOf := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	one := listedCase("case-b", asOf, domain.PhaseTriage)
	two := listedCase("case-a", asOf, domain.PhaseProviderEngaged)
	two.ExternalRefs[0].System = " support-portal "
	closed := listedCase("case-closed", asOf, domain.PhaseClosed)
	different := listedCase("case-other", asOf, domain.PhaseTriage)
	different.ExternalRefs[0].TicketID = "ticket-2002"

	got := domain.FindDuplicates([]domain.Case{different, one, closed, two, one})
	want := []domain.DuplicateWarning{{
		System: "support-portal", Provider: "example-vendor", TicketID: "ticket-1001", CaseIDs: []string{"case-a", "case-b"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("warnings = %#v, want %#v", got, want)
	}
}

func caseIDs(cases []domain.Case) []string {
	ids := make([]string, len(cases))
	for i := range cases {
		ids[i] = cases[i].ID
	}
	return ids
}
