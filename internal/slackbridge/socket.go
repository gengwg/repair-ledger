package slackbridge

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
)

var errQueueFull = errors.New("Slack work queue is full")

type SocketAcker interface {
	AckCtx(ctx context.Context, envelopeID string, payload any) error
}

type workKind uint8

const (
	workInvalid workKind = iota
	workCommand
	workRefresh
)

type Work struct {
	kind     workKind
	command  slack.SlashCommand
	callback slack.InteractionCallback
}

func (w Work) Handle(ctx context.Context, bridge *Bridge) error {
	switch w.kind {
	case workCommand:
		return bridge.HandleCommand(ctx, w.command)
	case workRefresh:
		return bridge.HandleRefresh(ctx, w.callback)
	default:
		return fmt.Errorf("unknown Slack work kind %d", w.kind)
	}
}

type SocketHandler struct {
	config Config
	bridge *Bridge
	seen   *EnvelopeCache
	queue  chan<- Work
}

func NewSocketHandler(config Config, bridge *Bridge, seen *EnvelopeCache, queue chan<- Work) *SocketHandler {
	return &SocketHandler{config: config, bridge: bridge, seen: seen, queue: queue}
}

func (h *SocketHandler) Handle(ctx context.Context, acker SocketAcker, evt socketmode.Event) error {
	work, actionable, err := decodeWork(evt)
	if !actionable {
		return nil
	}
	if err != nil || evt.Request == nil || evt.Request.EnvelopeID == "" {
		return errInvalidRequest
	}
	if err := acker.AckCtx(ctx, evt.Request.EnvelopeID, nil); err != nil {
		return err
	}
	if !h.config.Allows(work.teamID(), work.channelID(), work.userID()) {
		return errUnauthorized
	}
	if h.seen.SeenOrAdd(evt.Request.EnvelopeID) {
		return nil
	}
	select {
	case h.queue <- work:
		return nil
	default:
	}
	busyContext, cancel := context.WithTimeout(ctx, busyNotificationTimeout)
	defer cancel()
	if err := h.bridge.NotifyBusy(busyContext, work.teamID(), work.channelID(), work.userID()); err != nil {
		return errors.Join(errQueueFull, err)
	}
	return errQueueFull
}

const busyNotificationTimeout = 2 * time.Second

func decodeWork(evt socketmode.Event) (Work, bool, error) {
	switch evt.Type {
	case socketmode.EventTypeSlashCommand:
		cmd, ok := evt.Data.(slack.SlashCommand)
		if !ok {
			return Work{}, true, errInvalidRequest
		}
		return Work{kind: workCommand, command: cmd}, true, nil
	case socketmode.EventTypeInteractive:
		callback, ok := evt.Data.(slack.InteractionCallback)
		if !ok {
			return Work{}, true, errInvalidRequest
		}
		return Work{kind: workRefresh, callback: callback}, true, nil
	default:
		return Work{}, false, nil
	}
}

func (w Work) teamID() string {
	if w.kind == workCommand {
		return w.command.TeamID
	}
	return w.callback.Team.ID
}

func (w Work) channelID() string {
	if w.kind == workCommand {
		return w.command.ChannelID
	}
	return w.callback.Channel.ID
}

func (w Work) userID() string {
	if w.kind == workCommand {
		return w.command.UserID
	}
	return w.callback.User.ID
}
