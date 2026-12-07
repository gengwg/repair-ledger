package slackbridge

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/slack-go/slack"

	"repair-ledger/internal/domain"
)

const testCaseID = "00000000-0000-4000-8000-000000000001"

func TestParseCaseID(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		want  string
		error bool
	}{
		{name: "canonical ID", text: testCaseID, want: testCaseID},
		{name: "surrounding whitespace", text: "  " + testCaseID + "\n", want: testCaseID},
		{name: "empty", text: " ", error: true},
		{name: "uppercase", text: strings.ToUpper("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"), error: true},
		{name: "extra argument", text: testCaseID + " extra", error: true},
		{name: "command included", text: "/repair-ledger " + testCaseID, error: true},
		{name: "wrong hyphen placement", text: "00000000-0000-4000-8000000000000001", error: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseCaseID(tt.text)
			if tt.error {
				if err == nil {
					t.Fatal("expected input to be rejected")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseCaseID returned error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCaseSnapshotExcludesOperationalDetails(t *testing.T) {
	fields := reflect.TypeOf(CaseSnapshot{}).NumField()
	for i := range fields {
		field := reflect.TypeOf(CaseSnapshot{}).Field(i)
		switch field.Name {
		case "Assets", "Components", "ExternalRefs", "Description", "Events":
			t.Fatalf("CaseSnapshot must not contain %s", field.Name)
		}
	}
}

func TestRenderCard(t *testing.T) {
	due := time.Date(2030, 1, 2, 3, 4, 5, 0, time.FixedZone("offset", -8*60*60))
	updated := time.Date(2030, 1, 1, 10, 11, 12, 0, time.UTC)
	fetched := time.Date(2030, 1, 1, 10, 12, 0, 0, time.UTC)
	item := CaseSnapshot{
		ID:                    testCaseID,
		Summary:               "Intermittent accelerator errors",
		Site:                  "example-site-a",
		ContractingProvider:   "example-vendor",
		Owner:                 "example-owner",
		Phase:                 domain.PhaseProviderEngaged,
		BlockedOn:             domain.BlockedProvider,
		NextAction:            "Confirm replacement coverage",
		NextActionOwner:       "example-coordinator",
		NextActionDueAt:       &due,
		RequestedAction:       "Replace both accelerators",
		CompletedAction:       "Replacement installed",
		VerificationStatus:    domain.VerificationPending,
		ReturnToServiceStatus: domain.ReturnPending,
		Revision:              7,
		UpdatedAt:             updated,
	}
	fallback, blocks := RenderCard(item, fetched)
	text := collectBlockText(blocks)
	for _, want := range []string{
		"Intermittent accelerator errors",
		"example-site-a",
		"example-vendor",
		"example-owner",
		"provider engaged",
		"provider",
		"Confirm replacement coverage",
		"example-coordinator",
		"2030-01-02T11:04:05Z",
		"Replace both accelerators",
		"Replacement installed",
		"pending",
		testCaseID,
		"revision: 7",
		"2030-01-01T10:11:12Z",
		"2030-01-01T10:12:00Z",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("card text does not contain %q:\n%s", want, text)
		}
	}
	if !strings.Contains(fallback, item.Summary) || !strings.Contains(fallback, testCaseID) {
		t.Fatalf("fallback lacks summary and case ID: %q", fallback)
	}

	action := findRefreshAction(t, blocks)
	if action.BlockID != refreshBlockID {
		t.Fatalf("got block ID %q, want %q", action.BlockID, refreshBlockID)
	}
	if len(action.Elements.ElementSet) != 1 {
		t.Fatalf("got %d action elements, want 1", len(action.Elements.ElementSet))
	}
	button, ok := action.Elements.ElementSet[0].(*slack.ButtonBlockElement)
	if !ok {
		t.Fatalf("got action element %T, want button", action.Elements.ElementSet[0])
	}
	if button.ActionID != refreshActionID {
		t.Fatalf("got action ID %q, want %q", button.ActionID, refreshActionID)
	}
	var value struct {
		CaseID   string `json:"caseId"`
		Revision int64  `json:"revision"`
	}
	if err := json.Unmarshal([]byte(button.Value), &value); err != nil {
		t.Fatalf("decode refresh value: %v", err)
	}
	if value.CaseID != testCaseID || value.Revision != 7 {
		t.Fatalf("unexpected refresh value: %#v", value)
	}
}

func TestRenderCardEscapesMarkupAndTruncatesUnicode(t *testing.T) {
	longSummary := strings.Repeat("界", 600)
	longAction := strings.Repeat("a", 1200)
	item := CaseSnapshot{
		ID:                    testCaseID,
		Summary:               longSummary,
		Site:                  "example-site-a",
		ContractingProvider:   "example-vendor",
		Owner:                 "example-owner",
		Phase:                 domain.PhaseTriage,
		BlockedOn:             domain.BlockedOperator,
		NextActionOwner:       "<!channel> <@U123> &<>",
		NextAction:            longAction,
		RequestedAction:       longAction,
		CompletedAction:       longAction,
		VerificationStatus:    domain.VerificationPending,
		ReturnToServiceStatus: domain.ReturnPending,
		Revision:              1,
		UpdatedAt:             time.Now(),
	}
	_, blocks := RenderCard(item, time.Now())
	text := collectBlockText(blocks)
	for _, forbidden := range []string{"<!channel>", "<@U123>", "&<>"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("card contains unescaped Slack markup %q", forbidden)
		}
	}
	if !strings.Contains(text, "&lt;!channel&gt;") || !strings.Contains(text, "&lt;@U123&gt;") ||
		!strings.Contains(text, "&amp;&lt;&gt;") {
		t.Fatalf("card lacks escaped Slack markup:\n%s", text)
	}
	wantSummary := strings.Repeat("界", 499) + "…"
	if !strings.Contains(text, wantSummary) {
		t.Fatal("summary was not truncated to 500 Unicode code points")
	}
	if utf8.RuneCountInString(wantSummary) != 500 {
		t.Fatal("test expectation is not 500 code points")
	}
	wantAction := strings.Repeat("a", 999) + "…"
	if strings.Count(text, wantAction) != 3 {
		t.Fatalf("got %d capped action fields, want 3", strings.Count(text, wantAction))
	}
}

func TestRenderCardUsesExplicitEmptyValues(t *testing.T) {
	item := CaseSnapshot{
		ID:       testCaseID,
		Summary:  "Synthetic case",
		Site:     "example-site-a",
		Owner:    "example-owner",
		Phase:    domain.PhaseTriage,
		Revision: 1,
	}
	_, blocks := RenderCard(item, time.Now())
	text := collectBlockText(blocks)
	if strings.Count(text, "Not recorded") < 4 {
		t.Fatalf("optional values are not explicit:\n%s", text)
	}
}

func TestRenderCardUsesVerbatimForAllMarkdown(t *testing.T) {
	const untrusted = "Need help @here @channel #general"
	item := CaseSnapshot{
		ID:                    testCaseID,
		Summary:               untrusted,
		Site:                  untrusted,
		ContractingProvider:   untrusted,
		Owner:                 untrusted,
		Phase:                 domain.PhaseTriage,
		BlockedOn:             domain.BlockedOperator,
		NextAction:            untrusted,
		NextActionOwner:       untrusted,
		RequestedAction:       untrusted,
		CompletedAction:       untrusted,
		VerificationStatus:    domain.VerificationPending,
		ReturnToServiceStatus: domain.ReturnPending,
		Revision:              1,
	}
	_, blocks := RenderCard(item, time.Now())
	objects := collectTextObjects(blocks)
	if len(objects) == 0 {
		t.Fatal("renderer produced no text objects")
	}
	for _, object := range objects {
		if object.Type == slack.MarkdownType && !object.Verbatim {
			t.Errorf("mrkdwn object is not verbatim: %#v", object)
		}
	}
	if text := collectBlockText(blocks); !strings.Contains(text, untrusted) {
		t.Fatalf("test input did not reach rendered text: %q", text)
	}
}

func TestRenderCardEscapedTextStaysWithinSlackLimits(t *testing.T) {
	item := CaseSnapshot{
		ID:                    testCaseID,
		Summary:               strings.Repeat("&", 1000),
		Site:                  "example-site-a",
		ContractingProvider:   "example-vendor",
		Owner:                 "example-owner",
		Phase:                 domain.PhaseTriage,
		BlockedOn:             domain.BlockedOperator,
		NextAction:            strings.Repeat("&", 1000),
		RequestedAction:       strings.Repeat("<", 1000),
		CompletedAction:       strings.Repeat(">", 1000),
		VerificationStatus:    domain.VerificationPending,
		ReturnToServiceStatus: domain.ReturnPending,
		Revision:              1,
	}
	_, blocks := RenderCard(item, time.Now())
	for _, object := range collectTextObjects(blocks) {
		if got := utf8.RuneCountInString(object.Text); got > 3000 {
			t.Errorf("text object has %d code points, exceeding 3000", got)
		}
	}
	for _, block := range blocks {
		if section, ok := block.(*slack.SectionBlock); ok {
			for _, field := range section.Fields {
				if got := utf8.RuneCountInString(field.Text); got > 2000 {
					t.Errorf("field has %d code points, exceeding 2000", got)
				}
			}
		}
	}
	text := collectBlockText(blocks)
	if !strings.Contains(text, "&amp;…") || !strings.Contains(text, "&lt;…") ||
		!strings.Contains(text, "&gt;…") {
		t.Fatalf("escaping was split or not bounded at entity boundaries: %q", text[len(text)-100:])
	}
}

func findRefreshAction(t *testing.T, blocks []slack.Block) *slack.ActionBlock {
	t.Helper()
	for _, block := range blocks {
		if action, ok := block.(*slack.ActionBlock); ok {
			return action
		}
	}
	t.Fatal("no refresh action block")
	return nil
}

func collectTextObjects(blocks []slack.Block) []*slack.TextBlockObject {
	objects := []*slack.TextBlockObject{}
	for _, block := range blocks {
		switch typed := block.(type) {
		case *slack.SectionBlock:
			if typed.Text != nil {
				objects = append(objects, typed.Text)
			}
			objects = append(objects, typed.Fields...)
		case *slack.ContextBlock:
			for _, element := range typed.ContextElements.Elements {
				if text, ok := element.(*slack.TextBlockObject); ok {
					objects = append(objects, text)
				}
			}
		}
	}
	return objects
}

func collectBlockText(blocks []slack.Block) string {
	var values []string
	for _, block := range blocks {
		switch typed := block.(type) {
		case *slack.SectionBlock:
			if typed.Text != nil {
				values = append(values, typed.Text.Text)
			}
			for _, field := range typed.Fields {
				values = append(values, field.Text)
			}
		case *slack.ContextBlock:
			for _, element := range typed.ContextElements.Elements {
				if text, ok := element.(*slack.TextBlockObject); ok {
					values = append(values, text.Text)
				}
			}
		}
	}
	return strings.Join(values, "\n")
}
