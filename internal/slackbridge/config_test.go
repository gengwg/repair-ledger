package slackbridge

import (
	"strings"
	"testing"
)

func TestParseConfig(t *testing.T) {
	tests := []struct {
		name         string
		ledgerURL    string
		teamID       string
		channelID    string
		allowedUsers string
		wantUsers    int
		wantErr      bool
	}{
		{
			name:         "valid loopback configuration",
			ledgerURL:    " http://127.0.0.1:8080 ",
			teamID:       " T123 ",
			channelID:    " C123 ",
			allowedUsers: " U1,U2,U1 ",
			wantUsers:    2,
		},
		{
			name:         "valid localhost and IPv6 loopback",
			ledgerURL:    "http://[::1]:8080",
			teamID:       "T123",
			channelID:    "C123",
			allowedUsers: "U1",
			wantUsers:    1,
		},
		{name: "missing URL", ledgerURL: "", teamID: "T123", channelID: "C123", allowedUsers: "U1", wantErr: true},
		{name: "missing team", ledgerURL: "http://localhost:8080", channelID: "C123", allowedUsers: "U1", wantErr: true},
		{name: "missing channel", ledgerURL: "http://localhost:8080", teamID: "T123", allowedUsers: "U1", wantErr: true},
		{name: "missing users", ledgerURL: "http://localhost:8080", teamID: "T123", channelID: "C123", wantErr: true},
		{name: "empty user entry", ledgerURL: "http://localhost:8080", teamID: "T123", channelID: "C123", allowedUsers: "U1,,U2", wantErr: true},
		{name: "non-loopback host", ledgerURL: "http://example.com", teamID: "T123", channelID: "C123", allowedUsers: "U1", wantErr: true},
		{name: "deceptive host", ledgerURL: "http://127.0.0.1.example.com", teamID: "T123", channelID: "C123", allowedUsers: "U1", wantErr: true},
		{name: "HTTPS scheme", ledgerURL: "https://127.0.0.1:8080", teamID: "T123", channelID: "C123", allowedUsers: "U1", wantErr: true},
		{name: "credentials", ledgerURL: "http://user@127.0.0.1:8080", teamID: "T123", channelID: "C123", allowedUsers: "U1", wantErr: true},
		{name: "query", ledgerURL: "http://127.0.0.1:8080?token=value", teamID: "T123", channelID: "C123", allowedUsers: "U1", wantErr: true},
		{name: "fragment", ledgerURL: "http://127.0.0.1:8080#fragment", teamID: "T123", channelID: "C123", allowedUsers: "U1", wantErr: true},
		{name: "path", ledgerURL: "http://127.0.0.1:8080/cases", teamID: "T123", channelID: "C123", allowedUsers: "U1", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, err := ParseConfig(tt.ledgerURL, tt.teamID, tt.channelID, tt.allowedUsers)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected configuration to be rejected")
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseConfig returned error: %v", err)
			}
			if len(config.AllowedUsers) != tt.wantUsers {
				t.Fatalf("got %d allowed users, want %d", len(config.AllowedUsers), tt.wantUsers)
			}
			if config.TeamID != "T123" || config.ChannelID != "C123" {
				t.Fatalf("team/channel were not normalized: %#v", config)
			}
			if !config.Allows("T123", "C123", "U1") {
				t.Fatal("expected exact configured team, channel and user to be allowed")
			}
			if config.Allows("T999", "C123", "U1") ||
				config.Allows("T123", "C999", "U1") ||
				config.Allows("T123", "C123", "U999") {
				t.Fatal("authorization must require exact team, channel and user matches")
			}
		})
	}
}

func TestReadTokens(t *testing.T) {
	const (
		botToken = "xoxb-" + "1234567890-secret"
		appToken = "xapp-" + "1234567890-secret"
	)
	tests := []struct {
		name     string
		botValue string
		appValue string
		wantErr  bool
	}{
		{name: "valid tokens", botValue: botToken, appValue: appToken},
		{name: "missing bot", appValue: appToken, wantErr: true},
		{name: "missing app", botValue: botToken, wantErr: true},
		{name: "wrong bot prefix", botValue: "xapp-" + "1234567890-secret", appValue: appToken, wantErr: true},
		{name: "wrong app prefix", botValue: botToken, appValue: "xoxb-" + "1234567890-secret", wantErr: true},
		{name: "bare bot prefix", botValue: "xoxb-", appValue: appToken, wantErr: true},
		{name: "bare app prefix", botValue: botToken, appValue: "xapp-", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(name string) string {
				if name == "SLACK_BOT_TOKEN" {
					return tt.botValue
				}
				if name == "SLACK_APP_TOKEN" {
					return tt.appValue
				}
				return ""
			}
			gotBot, gotApp, err := ReadTokens(getenv)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected tokens to be rejected")
				}
				botLeaked := tt.botValue != "" && strings.Contains(err.Error(), tt.botValue)
				appLeaked := tt.appValue != "" && strings.Contains(err.Error(), tt.appValue)
				if botLeaked || appLeaked {
					t.Fatal("error echoed a token value")
				}
				return
			}
			if err != nil {
				t.Fatalf("ReadTokens returned error: %v", err)
			}
			if gotBot != botToken || gotApp != appToken {
				t.Fatal("valid tokens were not returned unchanged")
			}
		})
	}
}
