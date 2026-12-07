package slackbridge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slack-go/slack"

	"repair-ledger/internal/domain"
	"repair-ledger/internal/httpapi"
	"repair-ledger/internal/store"
)

type chatCall struct {
	kind      string
	channelID string
	userID    string
	messageTS string
	fallback  string
	text      string
	blocks    []slack.Block
}

type fakeChat struct {
	calls        []chatCall
	postErr      error
	updateErr    error
	ephemeralErr error
}

func (f *fakeChat) PostCard(_ context.Context, channelID, fallback string, blocks []slack.Block) error {
	f.calls = append(f.calls, chatCall{kind: "post", channelID: channelID, fallback: fallback, blocks: blocks})
	return f.postErr
}

func (f *fakeChat) UpdateCard(_ context.Context, channelID, messageTS, fallback string, blocks []slack.Block) error {
	f.calls = append(f.calls, chatCall{kind: "update", channelID: channelID, messageTS: messageTS, fallback: fallback, blocks: blocks})
	return f.updateErr
}

func (f *fakeChat) PostEphemeral(ctx context.Context, channelID, userID, text string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.calls = append(f.calls, chatCall{kind: "ephemeral", channelID: channelID, userID: userID, text: text})
	return f.ephemeralErr
}

func (f *fakeChat) count(kind string) int {
	count := 0
	for _, call := range f.calls {
		if call.kind == kind {
			count++
		}
	}
	return count
}

type bridgeFixture struct {
	config   Config
	db       *store.Store
	created  domain.Case
	server   *httptest.Server
	chat     *fakeChat
	bridge   *Bridge
	requests atomic.Int32
}

func TestBridgeCommandAndRefresh(t *testing.T) {
	fixture := newBridgeFixture(t)
	if err := fixture.bridge.HandleCommand(t.Context(), fixture.command()); err != nil {
		t.Fatalf("HandleCommand: %v", err)
	}
	if got := fixture.chat.count("post"); got != 1 {
		t.Fatalf("got %d posts, want 1", got)
	}
	if got := fixture.chat.count("ephemeral"); got != 0 {
		t.Fatalf("successful command sent %d ephemeral messages", got)
	}

	next := fixture.created.Editable
	next.Summary = "Updated synthetic repair"
	updated, err := fixture.db.Update(t.Context(), "test-actor", fixture.created.ID, fixture.created.Revision, next)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 {
		t.Fatalf("updated revision=%d, want 2", updated.Revision)
	}
	if err := fixture.bridge.HandleRefresh(t.Context(), fixture.callback(fixture.created.ID, 1)); err != nil {
		t.Fatalf("HandleRefresh: %v", err)
	}
	if got := fixture.chat.count("update"); got != 1 {
		t.Fatalf("got %d updates, want 1", got)
	}
	call := fixture.chat.calls[len(fixture.chat.calls)-1]
	if call.messageTS != "123.456" || call.channelID != "C123" {
		t.Fatalf("update targeted wrong message: %#v", call)
	}
	if text := collectBlockText(call.blocks); !strings.Contains(text, "Updated synthetic repair") ||
		!strings.Contains(text, "revision: 2") {
		t.Fatalf("refresh did not render latest revision:\n%s", text)
	}
}

func TestBridgeRejectsOlderRevision(t *testing.T) {
	fixture := newBridgeFixture(t)
	err := fixture.bridge.HandleRefresh(t.Context(), fixture.callback(fixture.created.ID, fixture.created.Revision+1))
	if err == nil {
		t.Fatal("expected older ledger response to be rejected")
	}
	if got := fixture.chat.count("update"); got != 0 {
		t.Fatalf("older revision caused %d updates", got)
	}
	if got := fixture.chat.count("ephemeral"); got != 1 {
		t.Fatalf("got %d ephemeral errors, want 1", got)
	}
}

func TestBridgeCommandValidation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*slack.SlashCommand)
	}{
		{name: "wrong command", mutate: func(cmd *slack.SlashCommand) { cmd.Command = "/other" }},
		{name: "missing ID", mutate: func(cmd *slack.SlashCommand) { cmd.Text = "" }},
		{name: "malformed ID", mutate: func(cmd *slack.SlashCommand) { cmd.Text = "not-a-uuid" }},
		{name: "unknown case", mutate: func(cmd *slack.SlashCommand) { cmd.Text = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newBridgeFixture(t)
			cmd := fixture.command()
			tt.mutate(&cmd)
			if err := fixture.bridge.HandleCommand(t.Context(), cmd); err == nil {
				t.Fatal("expected command to be rejected")
			}
			if got := fixture.chat.count("post"); got != 0 {
				t.Fatalf("invalid command posted %d cards", got)
			}
			if got := fixture.chat.count("ephemeral"); got != 1 {
				t.Fatalf("got %d ephemeral errors, want 1", got)
			}
		})
	}
}

func TestBridgeRefreshValidation(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*slack.InteractionCallback)
	}{
		{name: "wrong interaction type", mutate: func(cb *slack.InteractionCallback) { cb.Type = slack.InteractionTypeShortcut }},
		{name: "no actions", mutate: func(cb *slack.InteractionCallback) { cb.ActionCallback.BlockActions = nil }},
		{name: "wrong block", mutate: func(cb *slack.InteractionCallback) { cb.ActionCallback.BlockActions[0].BlockID = "other" }},
		{name: "wrong action", mutate: func(cb *slack.InteractionCallback) { cb.ActionCallback.BlockActions[0].ActionID = "other" }},
		{name: "wrong action type", mutate: func(cb *slack.InteractionCallback) { cb.ActionCallback.BlockActions[0].Type = "select" }},
		{name: "malformed value", mutate: func(cb *slack.InteractionCallback) { cb.ActionCallback.BlockActions[0].Value = "{" }},
		{name: "unknown value field", mutate: func(cb *slack.InteractionCallback) {
			cb.ActionCallback.BlockActions[0].Value = fmt.Sprintf(`{"caseId":%q,"revision":1,"extra":true}`, testCaseID)
		}},
		{name: "zero revision", mutate: func(cb *slack.InteractionCallback) {
			cb.ActionCallback.BlockActions[0].Value = fmt.Sprintf(`{"caseId":%q,"revision":0}`, testCaseID)
		}},
		{name: "invalid case ID", mutate: func(cb *slack.InteractionCallback) {
			cb.ActionCallback.BlockActions[0].Value = `{"caseId":"invalid","revision":1}`
		}},
		{name: "missing timestamp", mutate: func(cb *slack.InteractionCallback) { cb.Message.Timestamp = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newBridgeFixture(t)
			callback := fixture.callback(fixture.created.ID, fixture.created.Revision)
			tt.mutate(&callback)
			if err := fixture.bridge.HandleRefresh(t.Context(), callback); err == nil {
				t.Fatal("expected callback to be rejected")
			}
			if got := fixture.chat.count("update"); got != 0 {
				t.Fatalf("invalid callback caused %d updates", got)
			}
			if got := fixture.chat.count("ephemeral"); got != 1 {
				t.Fatalf("got %d ephemeral errors, want 1", got)
			}
		})
	}
}

func TestBridgeAuthorization(t *testing.T) {
	for _, entryPoint := range []string{"command", "refresh"} {
		for _, wrong := range []string{"team", "channel", "user"} {
			t.Run(entryPoint+"/"+wrong, func(t *testing.T) {
				fixture := newBridgeFixture(t)
				var err error
				if entryPoint == "command" {
					cmd := fixture.command()
					mutateCommandContext(&cmd, wrong)
					err = fixture.bridge.HandleCommand(t.Context(), cmd)
				} else {
					callback := fixture.callback(fixture.created.ID, fixture.created.Revision)
					mutateCallbackContext(&callback, wrong)
					err = fixture.bridge.HandleRefresh(t.Context(), callback)
				}
				if err == nil {
					t.Fatal("expected authorization failure")
				}
				if got := fixture.requests.Load(); got != 0 {
					t.Fatalf("authorization failure caused %d ledger reads", got)
				}
				if wrong == "user" {
					if got := fixture.chat.count("ephemeral"); got != 1 {
						t.Fatalf("disallowed user got %d ephemeral responses, want 1", got)
					}
					if got := fixture.chat.count("post") + fixture.chat.count("update"); got != 0 {
						t.Fatal("disallowed user received case data")
					}
					return
				}
				if len(fixture.chat.calls) != 0 {
					t.Fatalf("wrong team/channel produced Slack calls: %#v", fixture.chat.calls)
				}
			})
		}
	}
}

func TestBridgeFailureReporting(t *testing.T) {
	t.Run("ledger failure", func(t *testing.T) {
		fixture := newBridgeFixture(t)
		fixture.server.Close()
		if err := fixture.bridge.HandleCommand(t.Context(), fixture.command()); err == nil {
			t.Fatal("expected ledger failure")
		}
		if got := fixture.chat.count("post"); got != 0 {
			t.Fatal("ledger failure posted a card")
		}
		if got := fixture.chat.count("ephemeral"); got != 1 {
			t.Fatalf("got %d ephemeral errors, want 1", got)
		}
	})
	t.Run("ambiguous post", func(t *testing.T) {
		fixture := newBridgeFixture(t)
		fixture.chat.postErr = errors.New("rate limited")
		if err := fixture.bridge.HandleCommand(t.Context(), fixture.command()); err == nil {
			t.Fatal("expected post failure")
		}
		assertUnknownOutcome(t, fixture.chat, "post")
	})
	t.Run("ambiguous update", func(t *testing.T) {
		fixture := newBridgeFixture(t)
		fixture.chat.updateErr = errors.New("rate limited")
		callback := fixture.callback(fixture.created.ID, fixture.created.Revision)
		if err := fixture.bridge.HandleRefresh(t.Context(), callback); err == nil {
			t.Fatal("expected update failure")
		}
		assertUnknownOutcome(t, fixture.chat, "update")
	})
}

func TestBridgeFailureUsesFreshContextForEphemeral(t *testing.T) {
	fixture := newBridgeFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := fixture.bridge.HandleCommand(ctx, fixture.command()); err == nil {
		t.Fatal("expected cancelled ledger request to fail")
	}
	if got := fixture.chat.count("post"); got != 0 {
		t.Fatal("cancelled request posted a card")
	}
	if got := fixture.chat.count("ephemeral"); got != 1 {
		t.Fatalf("cancelled request delivered %d ephemeral errors, want 1", got)
	}
}

func TestBridgeNotifyBusy(t *testing.T) {
	fixture := newBridgeFixture(t)
	if err := fixture.bridge.NotifyBusy(t.Context(), "T123", "C123", "U1"); err != nil {
		t.Fatalf("NotifyBusy: %v", err)
	}
	if got := fixture.chat.count("ephemeral"); got != 1 || !strings.Contains(fixture.chat.calls[0].text, "busy") {
		t.Fatalf("unexpected busy response: %#v", fixture.chat.calls)
	}
	if err := fixture.bridge.NotifyBusy(t.Context(), "T999", "C123", "U1"); err == nil {
		t.Fatal("expected wrong team to be rejected")
	}
	if got := len(fixture.chat.calls); got != 1 {
		t.Fatalf("wrong context produced another Slack call: %#v", fixture.chat.calls)
	}
}

func assertUnknownOutcome(t *testing.T, chat *fakeChat, kind string) {
	t.Helper()
	if got := chat.count(kind); got != 1 {
		t.Fatalf("%s attempted %d times, want 1", kind, got)
	}
	if got := chat.count("ephemeral"); got != 1 {
		t.Fatalf("got %d ephemeral errors, want 1", got)
	}
	last := chat.calls[len(chat.calls)-1]
	if !strings.Contains(strings.ToLower(last.text), "outcome unknown") {
		t.Fatalf("error did not report unknown outcome: %q", last.text)
	}
}

func newBridgeFixture(t *testing.T) *bridgeFixture {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "bridge.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	created, err := db.Create(t.Context(), "test-actor", "create-1", ledgerEditable())
	if err != nil {
		t.Fatal(err)
	}
	fixture := &bridgeFixture{db: db, created: created, chat: &fakeChat{}}
	api := httpapi.New(db, nil, time.Now)
	fixture.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.requests.Add(1)
		api.ServeHTTP(w, r)
	}))
	t.Cleanup(fixture.server.Close)
	config, err := ParseConfig(fixture.server.URL, "T123", "C123", "U1")
	if err != nil {
		t.Fatal(err)
	}
	ledger := newTestLedgerClient(t, fixture.server.URL, time.Second)
	now := func() time.Time { return time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC) }
	fixture.config = config
	fixture.bridge = NewBridge(config, ledger, fixture.chat, now)
	return fixture
}

func (f *bridgeFixture) command() slack.SlashCommand {
	return slack.SlashCommand{
		TeamID:    "T123",
		ChannelID: "C123",
		UserID:    "U1",
		Command:   "/repair-ledger",
		Text:      f.created.ID,
	}
}

func (f *bridgeFixture) callback(id string, revision int64) slack.InteractionCallback {
	channel := slack.Channel{}
	channel.ID = "C123"
	return slack.InteractionCallback{
		Type:    slack.InteractionTypeBlockActions,
		Team:    slack.Team{ID: "T123"},
		Channel: channel,
		User:    slack.User{ID: "U1"},
		Message: slack.Message{Msg: slack.Msg{Timestamp: "123.456"}},
		ActionCallback: slack.ActionCallbacks{BlockActions: []*slack.BlockAction{{
			ActionID: refreshActionID,
			BlockID:  refreshBlockID,
			Type:     "button",
			Value:    fmt.Sprintf(`{"caseId":%q,"revision":%d}`, id, revision),
		}}},
	}
}

func mutateCommandContext(cmd *slack.SlashCommand, wrong string) {
	switch wrong {
	case "team":
		cmd.TeamID = "T999"
	case "channel":
		cmd.ChannelID = "C999"
	case "user":
		cmd.UserID = "U999"
	}
}

func mutateCallbackContext(callback *slack.InteractionCallback, wrong string) {
	switch wrong {
	case "team":
		callback.Team.ID = "T999"
	case "channel":
		callback.Channel.ID = "C999"
	case "user":
		callback.User.ID = "U999"
	}
}
