package v0mimir1

import "github.com/grafana/alerting/receivers"

const FullValidConfigForTesting = `{
	"send_resolved": true,
	"webhook_url": "http://localhost",
	"http_config": {},
	"content": "test content",
	"title": "test title",
	"message": "test message",
	"username": "test username",
	"avatar_url": "https://example.com/avatar.png"
}`

// GetFullValidConfig returns a fully populated Config struct with all fields
// set to non-zero values.
func GetFullValidConfig() Config {
	cfg := DefaultConfig
	cfg.WebhookURL = receivers.MustParseSecretURL("http://discord.example.com/webhook")
	cfg.Content = "Custom Content"
	cfg.Title = "Custom Title"
	cfg.Message = "Custom Message"
	cfg.Username = "Custom Username"
	cfg.AvatarURL = "https://example.com/avatar.png"
	return cfg
}
