package validate

import "testing"

func TestDiscordNotificationEndpoint(t *testing.T) {
	for _, id := range []string{"1", "1234567890123456789", "18446744073709551615"} {
		endpoint, err := DiscordChannelEndpoint(id)
		if err != nil || endpoint != "https://discord.com/api/v10/channels/"+id+"/messages" {
			t.Fatal("failed to construct a canonical Create Message route")
		}
		if got, err := NotificationDiscordChannel(endpoint); err != nil || got != id {
			t.Fatal("channel ID did not survive round trip")
		}
	}
	for _, id := range []string{"", "0", "01", " 1", "-1", "+1", "1e9", "1\n", "123/456", "١٢٣", "18446744073709551616"} {
		if endpoint, err := DiscordChannelEndpoint(id); err == nil || endpoint != "" {
			t.Fatal("noncanonical channel ID accepted")
		}
	}
	for _, raw := range []string{
		"https://discord.com/api/webhooks/123/private", "https://discordapp.com/api/webhooks/123/private",
		"https://canary.discord.com/api/webhooks/123/private", "https://DISCORD.COM./api/v10/channels/1/messages",
		"https://discord.com:443/api/v10/channels/1/messages", "https://discord.com/api/v9/channels/1/messages",
		"https://user@discord.com/api/v10/channels/1/messages", "http://discord.com/api/v10/channels/1/messages",
		discordChannels + "1/messages?key=value", discordChannels + "1/messages/", discordChannels + "1/messages#fragment",
		discordChannels + "1%2F2/messages", discordChannels + "01/messages", discordChannels + "1/../2/messages",
	} {
		if id, err := NotificationDiscordChannel(raw); err == nil || id != "" {
			t.Fatal("unsafe Discord route accepted")
		}
	}
	for _, raw := range []string{
		"https://hooks.example.org/alerts", "https://discord.com.example.org/api/v10/channels/1/messages",
		"https://notdiscord.com/api/v10/channels/1/messages",
	} {
		if id, err := NotificationDiscordChannel(raw); err != nil || id != "" {
			t.Fatal("another host would receive bot authentication")
		}
	}
}
