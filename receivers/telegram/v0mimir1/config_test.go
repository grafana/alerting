// Copyright 2018 Prometheus Team
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package v0mimir1

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v2"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/receivers/schema"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
)

func TestTelegramConfiguration(t *testing.T) {
	tc := []struct {
		name         string
		in           string
		wantThreadID int
		wantAPIURL   string
		expected     error
	}{
		{
			name: "with no bot_token - it fails",
			in: `
bot_token: ''
`,
			expected: errors.New("missing bot_token on telegram_config"),
		},
		{
			name: "with bot_token, chat_id, and message_thread_id set - it succeeds",
			in: `
bot_token: xyz
chat_id: 123
message_thread_id: 1357
`,
			wantThreadID: 1357,
			wantAPIURL:   "https://api.telegram.org",
		},
		{
			name:       "custom api_url",
			in:         "bot_token: xyz\nchat_id: 123\napi_url: https://telegram.example.org",
			wantAPIURL: "https://telegram.example.org",
		},
		{
			name:     "null api_url",
			in:       "bot_token: xyz\nchat_id: 123\napi_url: null",
			expected: errors.New("missing api_url on telegram_config"),
		},
		{
			name: "with no chat_id set - it fails",
			in: `
bot_token: xyz
`,
			expected: errors.New("missing chat_id on telegram_config"),
		},
		{
			name: "with unknown parse_mode - it fails",
			in: `
bot_token: xyz
chat_id: 123
parse_mode: invalid
`,
			expected: errors.New("unknown parse_mode on telegram_config, must be Markdown, MarkdownV2, HTML or empty string"),
		},
		{
			name:       "json tags are supported",
			wantAPIURL: "https://api.telegram.org",
			in: `
token: xyz
chat: 123
parse_mode: Markdown
`,
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			var cfg Config
			err := yaml.UnmarshalStrict([]byte(tt.in), &cfg)

			require.Equal(t, tt.expected, err)
			if err == nil {
				require.Equal(t, tt.wantThreadID, cfg.MessageThreadID)
				require.Equal(t, tt.wantAPIURL, cfg.APIUrl.String())
			}
		})
	}
}

func TestMessageThreadIDSchema(t *testing.T) {
	field, ok := Schema(nil).GetField(schema.ParseIntegrationPath("message_thread_id"))
	require.True(t, ok)
	require.Equal(t, schema.InputType("number"), field.InputType)
	require.False(t, field.Required)
	require.False(t, field.Secure)
}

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
			name:        "Missing bot_token",
			mutate:      func(cfg *Config) { cfg.BotToken = "" },
			expectedErr: "missing bot_token on telegram_config",
		},
		{
			name:        "Missing chat_id",
			mutate:      func(cfg *Config) { cfg.ChatID = 0 },
			expectedErr: "missing chat_id on telegram_config",
		},
		{
			name:        "Invalid parse_mode",
			mutate:      func(cfg *Config) { cfg.ParseMode = "invalid" },
			expectedErr: "unknown parse_mode on telegram_config",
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

func TestNewConfig(t *testing.T) {
	defaultHTTPConfig := httpcfg.DefaultHTTPClientConfig
	minimalConfig := Config{
		NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
		HTTPConfig:     &defaultHTTPConfig,
		APIUrl:         receivers.MustParseURL("https://api.telegram.org"),
		BotToken:       "test-token",
		ChatID:         123,
		Message:        DefaultConfig.Message,
		ParseMode:      DefaultConfig.ParseMode,
	}
	customURLConfig := minimalConfig
	customURLConfig.APIUrl = receivers.MustParseURL("https://telegram.example.org")
	threadConfig := minimalConfig
	threadConfig.MessageThreadID = 1357
	const threadIDError = "Config.message_thread_id of type int"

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
			name:              "Error if missing bot_token",
			settings:          `{"chat": 123}`,
			expectedInitError: "missing bot_token on telegram_config",
		},
		{
			name:              "Error if missing chat_id",
			settings:          `{"token": "tok"}`,
			expectedInitError: "missing chat_id on telegram_config",
		},
		{
			name: "Minimal valid configuration",
			settings: `{
				"token": "test-token",
				"chat": 123
			}`,
			expectedConfig: minimalConfig,
		},
		{
			name:           "Custom api_url",
			settings:       `{"token":"test-token","chat":123,"api_url":"https://telegram.example.org"}`,
			expectedConfig: customURLConfig,
		},
		{
			name:              "Null api_url",
			settings:          `{"token":"test-token","chat":123,"api_url":null}`,
			expectedInitError: "missing api_url on telegram_config",
		},
		// The base ignored this key. The loader now decodes it as an integer.
		{
			name:           "Null message_thread_id",
			settings:       `{"token":"test-token","chat":123,"message_thread_id":null}`,
			expectedConfig: minimalConfig,
		},
		{
			name:           "Zero message_thread_id",
			settings:       `{"token":"test-token","chat":123,"message_thread_id":0}`,
			expectedConfig: minimalConfig,
		},
		{
			name:           "Integer message_thread_id",
			settings:       `{"token":"test-token","chat":123,"message_thread_id":1357}`,
			expectedConfig: threadConfig,
		},
		{
			name:              "Empty string message_thread_id",
			settings:          `{"token":"test-token","chat":123,"message_thread_id":""}`,
			expectedInitError: threadIDError,
		},
		{
			name:              "Quoted integer message_thread_id",
			settings:          `{"token":"test-token","chat":123,"message_thread_id":"1357"}`,
			expectedInitError: threadIDError,
		},
		{
			name:              "Object message_thread_id",
			settings:          `{"token":"test-token","chat":123,"message_thread_id":{}}`,
			expectedInitError: threadIDError,
		},
		{
			name:              "Boolean message_thread_id",
			settings:          `{"token":"test-token","chat":123,"message_thread_id":true}`,
			expectedInitError: threadIDError,
		},
		{
			name:              "Fractional message_thread_id",
			settings:          `{"token":"test-token","chat":123,"message_thread_id":1.5}`,
			expectedInitError: threadIDError,
		},
		{
			name:              "Overflowing message_thread_id",
			settings:          `{"token":"test-token","chat":123,"message_thread_id":9223372036854775808}`,
			expectedInitError: threadIDError,
		},
		{
			name:     "Secret token from decrypt",
			settings: `{"chat": 123}`,
			secrets: map[string][]byte{
				"token": []byte("secret-token"),
			},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				APIUrl:         minimalConfig.APIUrl,
				BotToken:       "secret-token",
				ChatID:         123,
				Message:        DefaultConfig.Message,
				ParseMode:      DefaultConfig.ParseMode,
			},
		},
		{
			name: "Secret overrides setting",
			settings: `{
				"token": "original",
				"chat": 123
			}`,
			secrets: map[string][]byte{
				"token": []byte("override"),
			},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				APIUrl:         minimalConfig.APIUrl,
				BotToken:       "override",
				ChatID:         123,
				Message:        DefaultConfig.Message,
				ParseMode:      DefaultConfig.ParseMode,
			},
		},
		{
			name:     "FullValidConfigForTesting is valid",
			settings: FullValidConfigForTesting,
			expectedConfig: func() Config {
				cfg := configWithDefaults()
				_ = json.Unmarshal([]byte(FullValidConfigForTesting), &cfg)
				httpCfg := httpcfg.DefaultHTTPClientConfig
				cfg.HTTPConfig = &httpCfg
				return cfg
			}(),
		},
		{
			name:     "GetFullValidConfig round-trips through JSON",
			settings: func() string { b, _ := json.Marshal(GetFullValidConfig()); return string(b) }(),
			secrets: map[string][]byte{
				"token": []byte(string(GetFullValidConfig().BotToken)),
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
