package slackbridge

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/slack-go/slack"
)

const errorNotificationTimeout = 2 * time.Second

var (
	errUnauthorized   = errors.New("unauthorized Slack context")
	errInvalidRequest = errors.New("invalid Slack request")
	errOlderSnapshot  = errors.New("ledger snapshot is older than the card")
)

type Bridge struct {
	config Config
	ledger *LedgerClient
	chat   Chat
	now    func() time.Time
}

func NewBridge(config Config, ledger *LedgerClient, chat Chat, now func() time.Time) *Bridge {
	return &Bridge{config: config, ledger: ledger, chat: chat, now: now}
}

func (b *Bridge) HandleCommand(ctx context.Context, cmd slack.SlashCommand) error {
	if !b.config.Allows(cmd.TeamID, cmd.ChannelID, cmd.UserID) {
		return b.fail(ctx, cmd.TeamID, cmd.ChannelID, cmd.UserID,
			"Repair Ledger is not available to this user.", errUnauthorized)
	}
	if cmd.Command != "/repair-ledger" {
		return b.fail(ctx, cmd.TeamID, cmd.ChannelID, cmd.UserID,
			"Usage: /repair-ledger <case-uuid>", errInvalidRequest)
	}
	id, err := ParseCaseID(cmd.Text)
	if err != nil {
		return b.fail(ctx, cmd.TeamID, cmd.ChannelID, cmd.UserID,
			"Usage: /repair-ledger <case-uuid>", err)
	}
	item, err := b.ledger.Case(ctx, id)
	if err != nil {
		return b.handleLedgerError(ctx, cmd.TeamID, cmd.ChannelID, cmd.UserID, err)
	}
	fallback, blocks := RenderCard(item, b.now())
	if err := b.chat.PostCard(ctx, b.config.ChannelID, fallback, blocks); err != nil {
		return b.fail(ctx, cmd.TeamID, cmd.ChannelID, cmd.UserID,
			"Slack could not confirm the card post; outcome unknown. Check before retrying.", err)
	}
	return nil
}

func (b *Bridge) HandleRefresh(ctx context.Context, callback slack.InteractionCallback) error {
	teamID := callback.Team.ID
	channelID := callback.Channel.ID
	userID := callback.User.ID
	if !b.config.Allows(teamID, channelID, userID) {
		return b.fail(ctx, teamID, channelID, userID,
			"Repair Ledger is not available to this user.", errUnauthorized)
	}
	id, displayedRevision, messageTS, err := parseRefresh(callback)
	if err != nil {
		return b.fail(ctx, teamID, channelID, userID,
			"This Refresh control is invalid or out of date. Post the case again.", err)
	}
	item, err := b.ledger.Case(ctx, id)
	if err != nil {
		return b.handleLedgerError(ctx, teamID, channelID, userID, err)
	}
	if item.Revision < displayedRevision {
		return b.fail(ctx, teamID, channelID, userID,
			"The ledger returned an older revision; the card was not updated.", errOlderSnapshot)
	}
	fallback, blocks := RenderCard(item, b.now())
	if err := b.chat.UpdateCard(ctx, b.config.ChannelID, messageTS, fallback, blocks); err != nil {
		return b.fail(ctx, teamID, channelID, userID,
			"Slack could not confirm the Refresh; outcome unknown. Check the card before retrying.", err)
	}
	return nil
}

func (b *Bridge) NotifyBusy(ctx context.Context, teamID, channelID, userID string) error {
	if !b.config.Allows(teamID, channelID, userID) {
		return b.fail(ctx, teamID, channelID, userID,
			"Repair Ledger is not available to this user.", errUnauthorized)
	}
	return b.chat.PostEphemeral(ctx, b.config.ChannelID, userID,
		"Repair Ledger is busy; try again shortly.")
}

func (b *Bridge) handleLedgerError(
	ctx context.Context,
	teamID string,
	channelID string,
	userID string,
	err error,
) error {
	if errors.Is(err, ErrCaseNotFound) {
		return b.fail(ctx, teamID, channelID, userID, "Repair case not found.", err)
	}
	return b.fail(ctx, teamID, channelID, userID,
		"Repair Ledger could not read the case; try again.", err)
}

func (b *Bridge) fail(
	ctx context.Context,
	teamID string,
	channelID string,
	userID string,
	message string,
	cause error,
) error {
	if teamID != b.config.TeamID || channelID != b.config.ChannelID {
		return cause
	}
	errorContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), errorNotificationTimeout)
	defer cancel()
	if err := b.chat.PostEphemeral(errorContext, b.config.ChannelID, userID, message); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}

func parseRefresh(callback slack.InteractionCallback) (string, int64, string, error) {
	if callback.Type != slack.InteractionTypeBlockActions ||
		len(callback.ActionCallback.AttachmentActions) != 0 ||
		len(callback.ActionCallback.BlockActions) != 1 {
		return "", 0, "", errInvalidRequest
	}
	action := callback.ActionCallback.BlockActions[0]
	if action == nil || action.ActionID != refreshActionID || action.BlockID != refreshBlockID ||
		action.Type != "button" {
		return "", 0, "", errInvalidRequest
	}
	messageTS := strings.TrimSpace(callback.Message.Timestamp)
	if messageTS == "" {
		return "", 0, "", errInvalidRequest
	}
	decoder := json.NewDecoder(strings.NewReader(action.Value))
	decoder.DisallowUnknownFields()
	var value refreshValue
	if err := decoder.Decode(&value); err != nil {
		return "", 0, "", errInvalidRequest
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return "", 0, "", errInvalidRequest
	}
	id, err := ParseCaseID(value.CaseID)
	if err != nil || value.Revision <= 0 {
		return "", 0, "", errInvalidRequest
	}
	return id, value.Revision, messageTS, nil
}
