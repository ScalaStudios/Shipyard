package discord

import (
	"context"
	"errors"
	"testing"
	"time"

	"git.lunarlabs.dev/Shipyard/shipyard/internal/identity"
)

func TestValidateWebhookURL(t *testing.T) {
	for _, raw := range []string{
		"https://discord.com/api/webhooks/123456789012345678/abcDEF_-123",
		"https://discordapp.com/api/webhooks/1/x",
		"https://canary.discord.com/api/webhooks/1/x",
		"https://ptb.discord.com/api/webhooks/1/x?thread_id=5",
		"https://canary.discordapp.com/api/webhooks/1/x",
		"https://ptb.discordapp.com/api/webhooks/1/x",
	} {
		if err := ValidateWebhookURL(raw); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{
		"",
		"http://discord.com/api/webhooks/1/x",
		"https://discord.com.evil.test/api/webhooks/1/x",
		"https://evil.test/api/webhooks/1/x",
		"https://discord.com@evil.test/api/webhooks/1/x",
		"https://user:pass@discord.com/api/webhooks/1/x",
		"https://discord.com:8443/api/webhooks/1/x",
		"https://discord.com/api/v10/users/@me",
		"https://discord.com/api/webhooks/1/x/../../../v10/users/@me",
		"https://discord.com/api/webhooks/abc/x",
		"https://discord.com/api/webhooks/1/",
		"https://cdn.discord.com/api/webhooks/1/x",
		"https://127.0.0.1/api/webhooks/1/x",
		"https://169.254.169.254/api/webhooks/1/x",
		"https://[::1]/api/webhooks/1/x",
		"https://2130706433/api/webhooks/1/x",
	} {
		if err := ValidateWebhookURL(raw); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%q: got %v, want ErrInvalidInput", raw, err)
		}
	}
}

func TestSendEnforcesAllowlist(t *testing.T) {
	s := &Service{client: policy.Client(time.Second)}
	for _, integ := range []Integration{
		{Mode: "webhook", WebhookURL: "https://127.0.0.1:1/api/webhooks/1/x"},
		{Mode: "webhook", WebhookURL: "http://169.254.169.254/latest/meta-data/"},
		{Mode: "webhook", WebhookURL: "https://evil.test/api/webhooks/1/x"},
		{Mode: "bot", BotToken: "t", ChannelID: "../../users/@me"},
	} {
		if err := s.send(context.Background(), integ, Event{Kind: "test"}); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%+v: got %v, want ErrInvalidInput", integ, err)
		}
	}
	if policy.Redirects != 0 {
		t.Fatal("discord client must not follow redirects")
	}
}
