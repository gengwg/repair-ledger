package slackbridge

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slack-go/slack"
)

func TestSlackChatRequestOptions(t *testing.T) {
	var requests atomic.Int32
	var lastPath string
	var lastForm url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		lastPath = r.URL.Path
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		lastForm = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"channel":"C123","ts":"123.456","text":"ok"}`))
	}))
	t.Cleanup(server.Close)
	chat := NewSlackChat("test-token")
	chat.client = slack.New("test-token", slack.OptionAPIURL(server.URL+"/"), slack.OptionDebug(false))
	if chat.client.Debug() {
		t.Fatal("Slack debug logging must remain disabled")
	}
	_, blocks := RenderCard(CaseSnapshot{ID: testCaseID, Summary: "Synthetic", Revision: 1}, time.Now())

	if err := chat.PostCard(t.Context(), "C123", "fallback", blocks); err != nil {
		t.Fatalf("PostCard: %v", err)
	}
	assertSlackRequest(t, lastPath, "/chat.postMessage", lastForm, false)
	if err := chat.UpdateCard(t.Context(), "C123", "123.456", "fallback", blocks); err != nil {
		t.Fatalf("UpdateCard: %v", err)
	}
	assertSlackRequest(t, lastPath, "/chat.update", lastForm, true)
	if got := lastForm.Get("ts"); got != "123.456" {
		t.Fatalf("update timestamp=%q, want 123.456", got)
	}
	if err := chat.PostEphemeral(t.Context(), "C123", "U1", "generic error"); err != nil {
		t.Fatalf("PostEphemeral: %v", err)
	}
	assertSlackRequest(t, lastPath, "/chat.postEphemeral", lastForm, false)
	if got := lastForm.Get("user"); got != "U1" {
		t.Fatalf("ephemeral user=%q, want U1", got)
	}
	if got := requests.Load(); got != 3 {
		t.Fatalf("got %d requests, want 3", got)
	}
}

func TestSlackChatRateLimitIsNotRetried(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"ok":false,"error":"ratelimited"}`))
	}))
	t.Cleanup(server.Close)
	chat := NewSlackChat("test-token")
	chat.client = slack.New("test-token", slack.OptionAPIURL(server.URL+"/"))
	err := chat.PostCard(t.Context(), "C123", "fallback", []slack.Block{})
	if err == nil {
		t.Fatal("expected rate-limit error")
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("rate-limited post was retried %d times", got)
	}
}

func TestPacedChat(t *testing.T) {
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	inner := &fakeChat{}
	var sleeps []time.Duration
	sleep := func(_ context.Context, delay time.Duration) error {
		sleeps = append(sleeps, delay)
		now = now.Add(delay)
		return nil
	}
	chat := NewPacedChat(inner, func() time.Time { return now }, sleep)
	if err := chat.PostCard(t.Context(), "C123", "first", []slack.Block{}); err != nil {
		t.Fatal(err)
	}
	if err := chat.UpdateCard(t.Context(), "C123", "123.456", "second", []slack.Block{}); err != nil {
		t.Fatal(err)
	}
	if len(sleeps) != 1 || sleeps[0] != time.Second {
		t.Fatalf("got sleeps %v, want one second", sleeps)
	}
	if err := chat.PostEphemeral(t.Context(), "C123", "U1", "error"); err != nil {
		t.Fatal(err)
	}
	if len(sleeps) != 1 {
		t.Fatal("ephemeral message should bypass card pacing")
	}
	if got := inner.count("post") + inner.count("update"); got != 2 {
		t.Fatalf("got %d card calls, want 2", got)
	}
}

func TestPacedChatDoesNotRetryAmbiguousPost(t *testing.T) {
	inner := &fakeChat{postErr: errors.New("ambiguous timeout")}
	chat := NewPacedChat(inner, time.Now, func(context.Context, time.Duration) error { return nil })
	if err := chat.PostCard(t.Context(), "C123", "fallback", []slack.Block{}); err == nil {
		t.Fatal("expected post error")
	}
	if got := inner.count("post"); got != 1 {
		t.Fatalf("ambiguous post was attempted %d times", got)
	}
}

func assertSlackRequest(t *testing.T, path, wantPath string, form url.Values, update bool) {
	t.Helper()
	if path != wantPath {
		t.Fatalf("got path %q, want %q", path, wantPath)
	}
	if form.Get("token") != "test-token" || form.Get("channel") != "C123" {
		t.Fatalf("request missing token/channel: %v", form)
	}
	if form.Get("text") == "" || form.Get("blocks") == "" && !strings.Contains(path, "Ephemeral") {
		t.Fatal("request missing fallback text or blocks")
	}
	if form.Get("link_names") != "false" || form.Get("parse") != "none" ||
		form.Get("unfurl_links") != "false" || form.Get("unfurl_media") != "false" {
		t.Fatalf("unsafe Slack rendering options: %v", form)
	}
	if update && form.Get("as_user") != "true" {
		t.Fatalf("update must use as_user=true: %v", form)
	}
}
