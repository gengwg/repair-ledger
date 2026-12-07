package slackbridge

import (
	"context"
	"sync"
	"time"

	"github.com/slack-go/slack"
)

type Chat interface {
	PostCard(ctx context.Context, channelID, fallback string, blocks []slack.Block) error
	UpdateCard(ctx context.Context, channelID, messageTS, fallback string, blocks []slack.Block) error
	PostEphemeral(ctx context.Context, channelID, userID, text string) error
}

type SlackChat struct {
	client *slack.Client
}

func NewSlackChat(botToken string) *SlackChat {
	return &SlackChat{client: slack.New(botToken, slack.OptionDebug(false))}
}

func (s *SlackChat) PostCard(ctx context.Context, channelID, fallback string, blocks []slack.Block) error {
	_, _, err := s.client.PostMessageContext(ctx, channelID, cardOptions(fallback, blocks)...)
	return err
}

func (s *SlackChat) UpdateCard(
	ctx context.Context,
	channelID string,
	messageTS string,
	fallback string,
	blocks []slack.Block,
) error {
	options := append(cardOptions(fallback, blocks), slack.MsgOptionAsUser(true))
	_, _, _, err := s.client.UpdateMessageContext(ctx, channelID, messageTS, options...)
	return err
}

func (s *SlackChat) PostEphemeral(ctx context.Context, channelID, userID, text string) error {
	_, err := s.client.PostEphemeralContext(ctx, channelID, userID,
		slack.MsgOptionText(text, false),
		slack.MsgOptionLinkNames(false),
		slack.MsgOptionParse(false),
		slack.MsgOptionDisableLinkUnfurl(),
		slack.MsgOptionDisableMediaUnfurl(),
	)
	return err
}

func cardOptions(fallback string, blocks []slack.Block) []slack.MsgOption {
	return []slack.MsgOption{
		slack.MsgOptionText(fallback, false),
		slack.MsgOptionBlocks(blocks...),
		slack.MsgOptionLinkNames(false),
		slack.MsgOptionParse(false),
		slack.MsgOptionDisableLinkUnfurl(),
		slack.MsgOptionDisableMediaUnfurl(),
	}
}

type pacedChat struct {
	inner    Chat
	now      func() time.Time
	sleep    func(context.Context, time.Duration) error
	mu       sync.Mutex
	nextCard time.Time
}

func NewPacedChat(
	inner Chat,
	now func() time.Time,
	sleep func(context.Context, time.Duration) error,
) Chat {
	return &pacedChat{inner: inner, now: now, sleep: sleep}
}

func (p *pacedChat) PostCard(ctx context.Context, channelID, fallback string, blocks []slack.Block) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	return p.inner.PostCard(ctx, channelID, fallback, blocks)
}

func (p *pacedChat) UpdateCard(
	ctx context.Context,
	channelID string,
	messageTS string,
	fallback string,
	blocks []slack.Block,
) error {
	if err := p.wait(ctx); err != nil {
		return err
	}
	return p.inner.UpdateCard(ctx, channelID, messageTS, fallback, blocks)
}

func (p *pacedChat) PostEphemeral(ctx context.Context, channelID, userID, text string) error {
	return p.inner.PostEphemeral(ctx, channelID, userID, text)
}

func (p *pacedChat) wait(ctx context.Context) error {
	p.mu.Lock()
	now := p.now()
	start := now
	if p.nextCard.After(start) {
		start = p.nextCard
	}
	p.nextCard = start.Add(time.Second)
	p.mu.Unlock()
	delay := start.Sub(now)
	if delay <= 0 {
		return nil
	}
	return p.sleep(ctx, delay)
}
