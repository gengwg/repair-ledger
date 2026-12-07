package main

import (
	"context"
	"io"
	"log"
	"testing"
	"time"

	"repair-ledger/internal/slackbridge"
)

func TestRunRejectsConfigurationBeforeNetwork(t *testing.T) {
	validTokens := func(name string) string {
		if name == "SLACK_BOT_TOKEN" {
			return "xoxb-" + "[PHONE]-test"
		}
		if name == "SLACK_APP_TOKEN" {
			return "xapp-" + "[PHONE]-test"
		}
		return ""
	}
	tests := []struct {
		name   string
		args   []string
		getenv func(string) string
	}{
		{
			name:   "missing tokens",
			args:   []string{"-team-id", "T123", "-channel-id", "C123", "-allowed-users", "U1"},
			getenv: func(string) string { return "" },
		},
		{
			name:   "missing team",
			args:   []string{"-channel-id", "C123", "-allowed-users", "U1"},
			getenv: validTokens,
		},
		{
			name:   "remote ledger",
			args:   []string{"-ledger-url", "http://example.com", "-team-id", "T123", "-channel-id", "C123", "-allowed-users", "U1"},
			getenv: validTokens,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger := log.New(io.Discard, "", 0)
			if err := run(context.Background(), tt.args, tt.getenv, logger); err == nil {
				t.Fatal("expected configuration error before any network connection")
			}
		})
	}
}

func TestRunWorkerStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	queue := make(chan slackbridge.Work)
	done := make(chan struct{})
	go func() {
		runWorker(ctx, queue, nil, log.New(io.Discard, "", 0))
		close(done)
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop after cancellation")
	}
}

func TestSleepContextHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepContext(ctx, time.Hour); err != context.Canceled {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}
