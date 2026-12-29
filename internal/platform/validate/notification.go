package validate

import (
	"net/url"
	"strconv"
	"strings"
)

const discordChannels = "https://discord.com/api/v10/channels/"

// OperationSubscription recognizes the lifecycle events emitted by the
// operation outbox. A one-shot notification test is never a subscription.
func OperationSubscription(event string) (family, phase string, ok bool) {
	value, ok := strings.CutPrefix(event, "example.codename.")
	if !ok {
		return "", "", false
	}
	family, phase, _ = strings.Cut(value, ".")
	switch family {
	case "deployment", "backup", "route", "operation":
		switch phase {
		case "queued", "held", "succeeded", "failed", "cancelled":
			return family, phase, true
		case "recovered":
			return family, phase, family != "operation"
		}
	}
	return "", "", false
}

// DiscordSnowflake accepts positive uint64 IDs in their canonical wire form.
// Do not coerce channel IDs through a floating point JSON number.
func DiscordSnowflake(id string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == id
}

func DiscordChannelEndpoint(id string) (string, error) {
	if !DiscordSnowflake(id) {
		return "", ErrInvalid
	}
	return discordChannels + id + "/messages", nil
}

// NotificationDiscordChannel recognizes only the exact Create Message route.
// Reject other Discord URLs (including token-bearing incoming webhooks) rather
// than silently treating them as generic CloudEvents receivers. An empty ID
// and nil error means a regular webhook. Egress approval is always separate.
func NotificationDiscordChannel(endpoint string) (string, error) {
	if rest, ok := strings.CutPrefix(endpoint, discordChannels); ok {
		if id, ok := strings.CutSuffix(rest, "/messages"); ok && DiscordSnowflake(id) {
			return id, nil
		}
		return "", ErrInvalid
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", ErrInvalid
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	for _, domain := range []string{"discord.com", "discordapp.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return "", ErrInvalid
		}
	}
	return "", nil
}
