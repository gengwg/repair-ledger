package slackbridge

import (
	"context"
	"errors"

	"github.com/slack-go/slack"
)

func LogCategory(err error) string {
	var rateLimited *slack.RateLimitedError
	switch {
	case errors.Is(err, errUnauthorized):
		return "unauthorized"
	case errors.Is(err, errInvalidRequest):
		return "invalid_request"
	case errors.Is(err, errOlderSnapshot):
		return "older_revision"
	case errors.Is(err, ErrCaseNotFound):
		return "case_not_found"
	case errors.Is(err, ErrInvalidLedgerResponse):
		return "ledger_invalid_response"
	case errors.Is(err, errQueueFull):
		return "queue_full"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.As(err, &rateLimited):
		return "slack_rate_limited"
	default:
		return "error"
	}
}
