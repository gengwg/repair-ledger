package slackbridge

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

type Config struct {
	LedgerURL    *url.URL
	TeamID       string
	ChannelID    string
	AllowedUsers map[string]struct{}
}

func ParseConfig(ledgerURL, teamID, channelID, allowedUsers string) (Config, error) {
	parsed, err := parseLedgerURL(ledgerURL)
	if err != nil {
		return Config{}, err
	}
	teamID = strings.TrimSpace(teamID)
	channelID = strings.TrimSpace(channelID)
	if teamID == "" || channelID == "" {
		return Config{}, errors.New("team ID and channel ID are required")
	}
	users := map[string]struct{}{}
	for _, value := range strings.Split(allowedUsers, ",") {
		userID := strings.TrimSpace(value)
		if userID == "" {
			return Config{}, errors.New("allowed users must contain non-empty IDs")
		}
		users[userID] = struct{}{}
	}
	return Config{
		LedgerURL:    parsed,
		TeamID:       teamID,
		ChannelID:    channelID,
		AllowedUsers: users,
	}, nil
}

func ReadTokens(getenv func(string) string) (string, string, error) {
	botToken := strings.TrimSpace(getenv("SLACK_BOT_TOKEN"))
	appToken := strings.TrimSpace(getenv("SLACK_APP_TOKEN"))
	if len(botToken) <= len("xoxb-") || !strings.HasPrefix(botToken, "xoxb-") {
		return "", "", errors.New("SLACK_BOT_TOKEN has an invalid format")
	}
	if len(appToken) <= len("xapp-") || !strings.HasPrefix(appToken, "xapp-") {
		return "", "", errors.New("SLACK_APP_TOKEN has an invalid format")
	}
	return botToken, appToken, nil
}

func (c Config) Allows(teamID, channelID, userID string) bool {
	if teamID != c.TeamID || channelID != c.ChannelID {
		return false
	}
	_, ok := c.AllowedUsers[userID]
	return ok
}

func parseLedgerURL(value string) (*url.URL, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() == "" || parsed.Opaque != "" {
		return nil, errors.New("ledger URL must be an HTTP loopback origin")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") {
		return nil, errors.New("ledger URL must not contain credentials, a path, query or fragment")
	}
	hostname := parsed.Hostname()
	if strings.EqualFold(hostname, "localhost") {
		return parsed, nil
	}
	ip := net.ParseIP(hostname)
	if ip == nil || !ip.IsLoopback() {
		return nil, errors.New("ledger URL must use localhost or a loopback IP")
	}
	return parsed, nil
}
