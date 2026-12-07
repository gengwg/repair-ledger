package slackbridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slack-go/slack"
)

const (
	refreshBlockID  = "repair_ledger_refresh_block:v1"
	refreshActionID = "repair_ledger_refresh:v1"
	summaryLimit    = 500
	actionLimit     = 1000
	fieldLimit      = 200
)

var canonicalCaseID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type refreshValue struct {
	CaseID   string `json:"caseId"`
	Revision int64  `json:"revision"`
}

func ParseCaseID(text string) (string, error) {
	id := strings.TrimSpace(text)
	if !canonicalCaseID.MatchString(id) {
		return "", errors.New("expected one canonical lowercase case UUID")
	}
	return id, nil
}

func RenderCard(item CaseSnapshot, fetchedAt time.Time) (string, []slack.Block) {
	summary := escapeAndTruncate(item.Summary, summaryLimit, 3000-len("Repair case: "))
	fallback := fmt.Sprintf("Repair case: %s (%s)", summary, item.ID)
	blocks := []slack.Block{
		slack.NewSectionBlock(markdown("Repair case: "+summary), nil, nil),
		slack.NewSectionBlock(nil, []*slack.TextBlockObject{
			field("Phase", humanValue(string(item.Phase))),
			field("Blocked on", humanValue(string(item.BlockedOn))),
			field("Site", item.Site),
			field("Provider", item.ContractingProvider),
			field("Owner", item.Owner),
			field("Next action owner", item.NextActionOwner),
			field("Next action due", optionalTime(item.NextActionDueAt)),
			field("Verification", humanValue(string(item.VerificationStatus))),
			field("Return to service", humanValue(string(item.ReturnToServiceStatus))),
		}, nil),
		actionSection("Next action", item.NextAction),
		actionSection("Requested work", item.RequestedAction),
		actionSection("Completed work", item.CompletedAction),
		slack.NewContextBlock("", markdown(fmt.Sprintf(
			"Case: %s · Ledger revision: %d · ledger updated: %s · snapshot fetched: %s",
			item.ID,
			item.Revision,
			formatTime(item.UpdatedAt),
			formatTime(fetchedAt),
		))),
		slack.NewActionBlock(
			refreshBlockID,
			slack.NewButtonBlockElement(
				refreshActionID,
				encodeRefreshValue(item),
				plain("Refresh"),
			),
		),
	}
	return fallback, blocks
}

func encodeRefreshValue(item CaseSnapshot) string {
	value, _ := json.Marshal(refreshValue{CaseID: item.ID, Revision: item.Revision})
	return string(value)
}

func actionSection(label, value string) *slack.SectionBlock {
	if value == "" {
		value = "Not recorded"
	}
	prefix := "*" + label + "*\n"
	return slack.NewSectionBlock(
		markdown(prefix+escapeAndTruncate(value, actionLimit, 3000-utf8.RuneCountInString(prefix))),
		nil,
		nil,
	)
}

func field(label, value string) *slack.TextBlockObject {
	if value == "" {
		value = "Not recorded"
	}
	prefix := "*" + label + "*\n"
	return markdown(prefix + escapeAndTruncate(value, fieldLimit, 2000-utf8.RuneCountInString(prefix)))
}

func humanValue(value string) string {
	if value == "" {
		return "Not recorded"
	}
	return strings.ReplaceAll(value, "_", " ")
}

func optionalTime(value *time.Time) string {
	if value == nil {
		return "Not recorded"
	}
	return formatTime(*value)
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return "Not recorded"
	}
	return value.UTC().Format(time.RFC3339)
}

func markdown(value string) *slack.TextBlockObject {
	return &slack.TextBlockObject{Type: slack.MarkdownType, Text: value, Verbatim: true}
}

func plain(value string) *slack.TextBlockObject {
	return &slack.TextBlockObject{Type: slack.PlainTextType, Text: value}
}

func escapeAndTruncate(value string, rawLimit, escapedLimit int) string {
	runes := []rune(value)
	truncateRaw := len(runes) > rawLimit
	var output strings.Builder
	escapedRunes := 0
	truncated := false
	for index, current := range runes {
		if truncateRaw && index >= rawLimit-1 {
			truncated = true
			break
		}
		piece := escapeSlackRune(current)
		width := utf8.RuneCountInString(piece)
		if escapedRunes+width > escapedLimit-1 {
			truncated = true
			break
		}
		output.WriteString(piece)
		escapedRunes += width
	}
	if truncated {
		output.WriteString("…")
	}
	return output.String()
}

func escapeSlackRune(value rune) string {
	switch value {
	case '&':
		return "&amp;"
	case '<':
		return "&lt;"
	case '>':
		return "&gt;"
	default:
		return string(value)
	}
}
