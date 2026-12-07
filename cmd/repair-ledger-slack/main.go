package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"

	"repair-ledger/internal/slackbridge"
)

const (
	queueSize      = 16
	ledgerTimeout  = 5 * time.Second
	requestTimeout = 10 * time.Second
	eventTimeout   = 3 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, log.Default()); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, logger *log.Logger) error {
	flags := flag.NewFlagSet("repair-ledger-slack", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	ledgerURL := flags.String("ledger-url", "http://127.0.0.1:8080", "loopback Repair Ledger URL")
	teamID := flags.String("team-id", "", "Slack team ID")
	channelID := flags.String("channel-id", "", "Slack channel ID")
	allowedUsers := flags.String("allowed-users", "", "comma-separated Slack user IDs")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(logger.Writer())
			_, _ = fmt.Fprintln(logger.Writer(), "Usage: repair-ledger-slack [flags]")
			flags.PrintDefaults()
			return flag.ErrHelp
		}
		return errors.New("invalid command-line flags")
	}
	botToken, appToken, err := slackbridge.ReadTokens(getenv)
	if err != nil {
		return err
	}
	config, err := slackbridge.ParseConfig(*ledgerURL, *teamID, *channelID, *allowedUsers)
	if err != nil {
		return err
	}
	ledger, err := slackbridge.NewLedgerClient(config.LedgerURL, &http.Client{Timeout: ledgerTimeout})
	if err != nil {
		return err
	}
	chat := slackbridge.NewPacedChat(slackbridge.NewSlackChat(botToken), time.Now, sleepContext)
	bridge := slackbridge.NewBridge(config, ledger, chat, time.Now)
	queue := make(chan slackbridge.Work, queueSize)
	handler := slackbridge.NewSocketHandler(config, bridge, slackbridge.NewEnvelopeCache(time.Now), queue)
	api := slack.New(botToken, slack.OptionAppLevelToken(appToken), slack.OptionDebug(false))
	client := socketmode.New(api, socketmode.OptionDebug(false), socketmode.OptionReadLimit(1<<20))

	runContext, cancel := context.WithCancel(ctx)
	defer cancel()
	var workers sync.WaitGroup
	workers.Add(2)
	runErrors := make(chan error, 1)
	go func() {
		defer workers.Done()
		runErrors <- client.RunContext(runContext)
	}()
	go func() {
		defer workers.Done()
		runWorker(runContext, queue, bridge, logger)
	}()

	for {
		select {
		case <-ctx.Done():
			cancel()
			workers.Wait()
			return nil
		case err := <-runErrors:
			cancel()
			workers.Wait()
			if errors.Is(err, context.Canceled) {
				return nil
			}
			return errors.New("Slack Socket Mode stopped")
		case evt, ok := <-client.Events:
			if !ok {
				cancel()
				workers.Wait()
				return errors.New("Slack event stream closed")
			}
			logSocketEvent(logger, evt)
			eventContext, stopEvent := context.WithTimeout(runContext, eventTimeout)
			err := handler.Handle(eventContext, client, evt)
			stopEvent()
			if err != nil && !errors.Is(err, context.Canceled) {
				logger.Printf("Slack event failed: %s", slackbridge.LogCategory(err))
			}
		}
	}
}

func runWorker(ctx context.Context, queue <-chan slackbridge.Work, bridge *slackbridge.Bridge, logger *log.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case work, ok := <-queue:
			if !ok {
				return
			}
			workContext, cancel := context.WithTimeout(ctx, requestTimeout)
			err := work.Handle(workContext, bridge)
			cancel()
			if err != nil && !errors.Is(err, context.Canceled) {
				logger.Printf("Slack work failed: %s", slackbridge.LogCategory(err))
			}
		}
	}
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func logSocketEvent(logger *log.Logger, evt socketmode.Event) {
	switch evt.Type {
	case socketmode.EventTypeConnected:
		logger.Print("Slack Socket Mode connected")
	case socketmode.EventTypeConnectionError:
		logger.Print("Slack Socket Mode reconnecting")
	case socketmode.EventTypeInvalidAuth:
		logger.Print("Slack authentication failed")
	}
}
