package slackbridge

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/slack-go/slack"
)

func TestLogCategory(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "unauthorized", err: errUnauthorized, want: "unauthorized"},
		{name: "wrapped unauthorized", err: fmt.Errorf("wrapped: %w", errUnauthorized), want: "unauthorized"},
		{name: "invalid request", err: errInvalidRequest, want: "invalid_request"},
		{name: "older revision", err: errOlderSnapshot, want: "older_revision"},
		{name: "case not found", err: ErrCaseNotFound, want: "case_not_found"},
		{name: "invalid ledger response", err: ErrInvalidLedgerResponse, want: "ledger_invalid_response"},
		{name: "queue full", err: errQueueFull, want: "queue_full"},
		{name: "deadline", err: context.DeadlineExceeded, want: "deadline_exceeded"},
		{name: "Slack rate limit", err: &slack.RateLimitedError{}, want: "slack_rate_limited"},
		{name: "other", err: errors.New("private details"), want: "error"},
		{name: "nil", err: nil, want: "error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := LogCategory(tt.err); got != tt.want {
				t.Fatalf("LogCategory() = %q, want %q", got, tt.want)
			}
		})
	}
}
