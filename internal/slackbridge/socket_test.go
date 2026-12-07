package slackbridge

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
)

type fakeAcker struct {
	calls int
	err   error
}

func (f *fakeAcker) AckCtx(_ context.Context, _ string, _ any) error {
	f.calls++
	return f.err
}

func TestSocketHandlerDispatchAndDuplicate(t *testing.T) {
	fixture, handler, queue, acker := newSocketFixture(t, 2)
	event := slashSocketEvent(fixture.command(), "envelope-1")
	if err := handler.Handle(t.Context(), acker, event); err != nil {
		t.Fatalf("Handle slash command: %v", err)
	}
	if err := handler.Handle(t.Context(), acker, event); err != nil {
		t.Fatalf("Handle duplicate: %v", err)
	}
	if acker.calls != 2 {
		t.Fatalf("acknowledgements=%d, want 2", acker.calls)
	}
	if len(queue) != 1 {
		t.Fatalf("duplicate envelope left %d queued items, want 1", len(queue))
	}
	work := <-queue
	if err := work.Handle(t.Context(), fixture.bridge); err != nil {
		t.Fatalf("Work.Handle command: %v", err)
	}
	if got := fixture.chat.count("post"); got != 1 {
		t.Fatalf("command produced %d posts, want 1", got)
	}

	refresh := interactiveSocketEvent(fixture.callback(fixture.created.ID, 1), "envelope-2")
	if err := handler.Handle(t.Context(), acker, refresh); err != nil {
		t.Fatalf("Handle refresh: %v", err)
	}
	work = <-queue
	if err := work.Handle(t.Context(), fixture.bridge); err != nil {
		t.Fatalf("Work.Handle refresh: %v", err)
	}
	if got := fixture.chat.count("update"); got != 1 {
		t.Fatalf("refresh produced %d updates, want 1", got)
	}
}

func TestSocketHandlerAcknowledgementFailureStopsHandling(t *testing.T) {
	fixture, handler, queue, acker := newSocketFixture(t, 1)
	acker.err = errors.New("ack failed")
	seen := handler.seen
	if err := handler.Handle(t.Context(), acker, slashSocketEvent(fixture.command(), "envelope-1")); err == nil {
		t.Fatal("expected acknowledgement error")
	}
	if len(queue) != 0 || len(seen.entries) != 0 {
		t.Fatalf("failed acknowledgement queued work or cache: queue=%d cache=%d", len(queue), len(seen.entries))
	}
	if got := fixture.requests.Load(); got != 0 {
		t.Fatalf("failed acknowledgement caused %d ledger reads", got)
	}
}

func TestSocketHandlerRejectsMissingRequestAndWrongData(t *testing.T) {
	fixture, handler, queue, acker := newSocketFixture(t, 1)
	event := slashSocketEvent(fixture.command(), "envelope-1")
	event.Request = nil
	if err := handler.Handle(t.Context(), acker, event); err == nil {
		t.Fatal("expected missing request to be rejected")
	}
	event = slashSocketEvent(fixture.command(), "envelope-1")
	event.Data = "not a command"
	if err := handler.Handle(t.Context(), acker, event); err == nil {
		t.Fatal("expected wrong event data to be rejected")
	}
	if acker.calls != 0 || len(queue) != 0 {
		t.Fatalf("invalid events caused ack=%d queue=%d", acker.calls, len(queue))
	}
}

func TestSocketHandlerWrongContextConsumesNoCapacity(t *testing.T) {
	for _, entryPoint := range []string{"command", "refresh"} {
		for _, wrong := range []string{"team", "channel", "user"} {
			t.Run(entryPoint+"/"+wrong, func(t *testing.T) {
				fixture, handler, queue, acker := newSocketFixture(t, 1)
				var event socketmode.Event
				if entryPoint == "command" {
					cmd := fixture.command()
					mutateCommandContext(&cmd, wrong)
					event = slashSocketEvent(cmd, "envelope-1")
				} else {
					callback := fixture.callback(fixture.created.ID, 1)
					mutateCallbackContext(&callback, wrong)
					event = interactiveSocketEvent(callback, "envelope-1")
				}
				if err := handler.Handle(t.Context(), acker, event); err == nil {
					t.Fatal("expected authorization error")
				}
				if acker.calls != 1 {
					t.Fatalf("wrong context acknowledgements=%d, want 1", acker.calls)
				}
				if len(queue) != 0 || len(handler.seen.entries) != 0 {
					t.Fatalf("wrong context consumed capacity: queue=%d cache=%d", len(queue), len(handler.seen.entries))
				}
				if len(fixture.chat.calls) != 0 || fixture.requests.Load() != 0 {
					t.Fatal("wrong context produced Slack or ledger calls")
				}
			})
		}
	}
}

func TestSocketHandlerFullQueueNotifiesBusy(t *testing.T) {
	fixture, handler, queue, acker := newSocketFixture(t, 1)
	queue <- Work{}
	err := handler.Handle(t.Context(), acker, slashSocketEvent(fixture.command(), "envelope-1"))
	if !errors.Is(err, errQueueFull) {
		t.Fatalf("got %v, want errQueueFull", err)
	}
	if acker.calls != 1 || len(queue) != 1 {
		t.Fatalf("full queue changed acknowledgement/backlog: ack=%d queue=%d", acker.calls, len(queue))
	}
	if got := fixture.chat.count("ephemeral"); got != 1 {
		t.Fatalf("full queue produced %d busy responses, want 1", got)
	}
	if got := fixture.requests.Load(); got != 0 {
		t.Fatalf("full queue caused %d ledger reads", got)
	}
}

func TestWorkHandleRejectsUnknownKind(t *testing.T) {
	var work Work
	if err := work.Handle(t.Context(), nil); err == nil {
		t.Fatal("expected unknown work kind to be rejected")
	}
}

func newSocketFixture(t *testing.T, queueSize int) (*bridgeFixture, *SocketHandler, chan Work, *fakeAcker) {
	t.Helper()
	fixture := newBridgeFixture(t)
	queue := make(chan Work, queueSize)
	handler := NewSocketHandler(fixture.config, fixture.bridge, NewEnvelopeCache(time.Now), queue)
	return fixture, handler, queue, &fakeAcker{}
}

func slashSocketEvent(cmd slack.SlashCommand, envelopeID string) socketmode.Event {
	return socketmode.Event{
		Type:    socketmode.EventTypeSlashCommand,
		Data:    cmd,
		Request: &socketmode.Request{EnvelopeID: envelopeID},
	}
}

func interactiveSocketEvent(callback slack.InteractionCallback, envelopeID string) socketmode.Event {
	return socketmode.Event{
		Type:    socketmode.EventTypeInteractive,
		Data:    callback,
		Request: &socketmode.Request{EnvelopeID: envelopeID},
	}
}
