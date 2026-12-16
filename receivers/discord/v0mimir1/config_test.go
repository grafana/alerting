package v0mimir1

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v2"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
)

func TestValidate(t *testing.T) {
	t.Run("FullValidConfigForTesting is valid", func(t *testing.T) {
		var cfg Config
		err := yaml.UnmarshalStrict([]byte(FullValidConfigForTesting), &cfg)
		require.NoError(t, err)
		require.NoError(t, cfg.Validate())
	})
	cases := []struct {
		name        string
		mutate      func(cfg *Config)
		expectedErr string
	}{
		{
			name:   "GetFullValidConfig is valid",
			mutate: func(cfg *Config) {},
		},
		{
			name:        "Missing webhook_url",
			mutate:      func(cfg *Config) { cfg.WebhookURL = nil },
			expectedErr: "missing webhook_url",
		},
		{
			name: "Invalid http_config",
			mutate: func(cfg *Config) {
				cfg.HTTPConfig = &httpcfg.HTTPClientConfig{
					BasicAuth: &httpcfg.BasicAuth{},
					OAuth2:    &httpcfg.OAuth2{},
				}
			},
			expectedErr: "invalid http_config",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := GetFullValidConfig()
			c.mutate(&cfg)
			err := cfg.Validate()

			if c.expectedErr != "" {
				require.ErrorContains(t, err, c.expectedErr)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestNewConfigStoredFields(t *testing.T) {
	for _, tc := range []struct {
		name, settings, title, message, errMsg string
	}{
		{
			name: "omitted text", settings: `{"webhook_url":"https://example.com/webhook"}`,
			title: `{{ template "discord.default.title" . }}`, message: `{{ template "discord.default.message" . }}`,
		},
		{
			name: "null text", settings: `{"webhook_url":"https://example.com/webhook","title":null,"message":null}`,
			title: `{{ template "discord.default.title" . }}`, message: `{{ template "discord.default.message" . }}`,
		},
		{
			name: "empty text", settings: `{"webhook_url":"https://example.com/webhook","title":"","message":""}`,
		},
		{
			name: "scalar text", settings: `{"webhook_url":"https://example.com/webhook","title":" title ","message":" message "}`,
			title: " title ", message: " message ",
		},
		{name: "numeric title", settings: `{"webhook_url":"https://example.com/webhook","title":1}`, errMsg: "failed to unmarshal settings"},
		{name: "object message", settings: `{"webhook_url":"https://example.com/webhook","message":{}}`, errMsg: "failed to unmarshal settings"},
		{name: "omitted webhook URL", settings: `{}`, errMsg: "missing webhook_url"},
		{name: "null webhook URL", settings: `{"webhook_url":null}`, errMsg: "missing webhook_url"},
		{name: "empty webhook URL", settings: `{"webhook_url":""}`, errMsg: "unsupported scheme"},
		{name: "object webhook URL", settings: `{"webhook_url":{}}`, errMsg: "failed to unmarshal settings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := NewConfig(json.RawMessage(tc.settings), receiversTesting.DecryptForTesting(nil))
			if tc.errMsg != "" {
				require.ErrorContains(t, err, tc.errMsg)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "https://example.com/webhook", cfg.WebhookURL.String())
			require.Equal(t, tc.title, cfg.Title)
			require.Equal(t, tc.message, cfg.Message)
		})
	}
}

func TestNewConfig(t *testing.T) {
	defaultHTTPConfig := httpcfg.DefaultHTTPClientConfig

	cases := []struct {
		name              string
		settings          string
		secrets           map[string][]byte
		expectedConfig    Config
		expectedInitError string
	}{
		{
			name:              "Error if empty",
			settings:          "",
			expectedInitError: "failed to unmarshal settings",
		},
		{
			name:              "Error if empty JSON object",
			settings:          `{}`,
			expectedInitError: "missing webhook_url",
		},
		{
			name:     "Minimal valid configuration",
			settings: `{"webhook_url": "http://localhost"}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				WebhookURL:     receivers.MustParseSecretURL("http://localhost"),
				Title:          DefaultConfig.Title,
				Message:        DefaultConfig.Message,
			},
		},
		{
			name:     "Minimal valid configuration from secrets",
			settings: `{}`,
			secrets: map[string][]byte{
				"webhook_url": []byte("http://localhost"),
			},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				WebhookURL:     receivers.MustParseSecretURL("http://localhost"),
				Title:          DefaultConfig.Title,
				Message:        DefaultConfig.Message,
			},
		},
		{
			name:     "Secret overrides setting",
			settings: `{"webhook_url": "http://original"}`,
			secrets: map[string][]byte{
				"webhook_url": []byte("http://override"),
			},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				WebhookURL:     receivers.MustParseSecretURL("http://override"),
				Title:          DefaultConfig.Title,
				Message:        DefaultConfig.Message,
			},
		},
		{
			name:     "Custom title and message",
			settings: `{"webhook_url": "http://localhost", "title": "custom-title", "message": "custom-message"}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				WebhookURL:     receivers.MustParseSecretURL("http://localhost"),
				Title:          "custom-title",
				Message:        "custom-message",
			},
		},
		{
			name:              "Invalid webhook URL from secrets",
			settings:          `{}`,
			secrets:           map[string][]byte{"webhook_url": []byte("://invalid")},
			expectedInitError: "invalid URL for webhook_url",
		},
		{
			name:     "FullValidConfigForTesting is valid",
			settings: FullValidConfigForTesting,
			expectedConfig: func() Config {
				cfg := DefaultConfig
				cfg.WebhookURL = receivers.MustParseSecretURL("http://localhost")
				cfg.Content = "test content"
				cfg.Title = "test title"
				cfg.Message = "test message"
				cfg.Username = "test username"
				cfg.AvatarURL = "https://example.com/avatar.png"
				httpCfg := httpcfg.DefaultHTTPClientConfig
				cfg.HTTPConfig = &httpCfg
				return cfg
			}(),
		},
		{
			name:     "GetFullValidConfig round-trips through JSON",
			settings: func() string { b, _ := json.Marshal(GetFullValidConfig()); return string(b) }(),
			secrets: map[string][]byte{
				"webhook_url": []byte("http://discord.example.com/webhook"),
			},
			expectedConfig: func() Config {
				cfg := GetFullValidConfig()
				cfg.HTTPConfig = &defaultHTTPConfig
				return cfg
			}(),
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			actual, err := NewConfig(json.RawMessage(c.settings), receiversTesting.DecryptForTesting(c.secrets))

			if c.expectedInitError != "" {
				require.ErrorContains(t, err, c.expectedInitError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, c.expectedConfig, actual)
		})
	}
}
