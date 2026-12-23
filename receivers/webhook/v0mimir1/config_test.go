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
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"
	"gopkg.in/yaml.v2"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
)

func TestWebhookURLIsPresent(t *testing.T) {
	in := `{}`
	var cfg Config
	err := yaml.UnmarshalStrict([]byte(in), &cfg)

	expected := "missing url in webhook config"

	if err == nil {
		t.Fatalf("no error returned, expected:\n%v", expected)
	}
	if err.Error() != expected {
		t.Errorf("\nexpected:\n%v\ngot:\n%v", expected, err.Error())
	}
}

func TestWebhookYAMLURL(t *testing.T) {
	type urlCase struct{ name, input, url, err string }
	cases := []urlCase{
		{name: "null", input: `url: null`, err: "missing url in webhook config"},
		{name: "empty", input: `url: ''`, err: "unsupported scheme"},
		{name: "object", input: `url: {}`, err: "cannot unmarshal"},
		{name: "static", input: `url: http://localhost:8080/hooks`, url: "http://localhost:8080/hooks"},
		{name: "redacted", input: `url: '<secret>'`},
		{name: "template", input: `url: 'http://localhost:8080/{{ .Status }}'`, url: "http://localhost:8080/{{ .Status }}"},
		{name: "invalid template", input: `url: 'http://localhost:8080/{{'`, err: "invalid webhook URL template syntax"},
	}
	for _, decoder := range []struct {
		name   string
		decode func([]byte, any) error
		cases  []urlCase
	}{
		{"YAML v2", yaml.UnmarshalStrict, cases},
		{"YAML v3", yamlv3.Unmarshal, append([]urlCase{{name: "omitted", input: `{}`, err: "missing url in webhook config"}}, cases...)},
	} {
		t.Run(decoder.name, func(t *testing.T) {
			for _, tc := range decoder.cases {
				t.Run(tc.name, func(t *testing.T) {
					var cfg Config
					err := decoder.decode([]byte(tc.input), &cfg)
					if tc.err != "" {
						require.ErrorContains(t, err, tc.err)
						return
					}
					require.NoError(t, err)
					require.NotNil(t, cfg.URL)
					require.Equal(t, tc.url, cfg.URL.String())
				})
			}
		})
	}
}

func TestWebhookYAMLPayload(t *testing.T) {
	for _, codec := range []struct {
		name   string
		decode func([]byte, any) error
		encode func(any) ([]byte, error)
	}{
		{"YAML v2", yaml.Unmarshal, yaml.Marshal},
		{"YAML v3", yamlv3.Unmarshal, yamlv3.Marshal},
	} {
		t.Run(codec.name, func(t *testing.T) {
			for _, tc := range []struct {
				value string
				want  any
			}{
				{`""`, ""},
				{`false`, false},
				{`['true', '{{ .Status }}', null, '']`, []any{"true", "{{ .Status }}", nil, ""}},
			} {
				var cfg Config
				require.NoError(t, codec.decode([]byte("url: http://localhost/hook\npayload: "+tc.value), &cfg))
				encoded, err := codec.encode(cfg)
				require.NoError(t, err)
				var wire struct {
					Payload any `yaml:"payload"`
				}
				require.NoError(t, codec.decode(encoded, &wire))
				require.Equal(t, tc.want, wire.Payload)
			}
		})
	}
}

func TestWebhookHttpConfigIsOptional(t *testing.T) {
	in := `
url: 'http://example.com'
`
	var cfg Config
	err := yaml.UnmarshalStrict([]byte(in), &cfg)
	if err != nil {
		t.Fatalf("no error expected, returned:\n%v", err.Error())
	}
}

func TestWebhookPasswordIsObfuscated(t *testing.T) {
	in := `
url: 'http://example.com'
http_config:
  basic_auth:
    username: foo
    password: supersecret
`
	var cfg Config
	err := yaml.UnmarshalStrict([]byte(in), &cfg)
	if err != nil {
		t.Fatalf("no error expected, returned:\n%v", err.Error())
	}

	ycfg, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatalf("no error expected, returned:\n%v", err.Error())
	}
	if strings.Contains(string(ycfg), "supersecret") {
		t.Errorf("Found password in the YAML cfg: %s\n", ycfg)
	}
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
			name:        "Missing url",
			mutate:      func(cfg *Config) { cfg.URL = nil },
			expectedErr: "missing url in webhook config",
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
			name:              "Error if missing url",
			settings:          `{}`,
			expectedInitError: "missing url in webhook config",
		},
		{
			name:              "Null URL is missing",
			settings:          `{"url": null}`,
			expectedInitError: "missing url in webhook config",
		},
		{
			name:              "Empty settings URL fails before secure override",
			settings:          `{"url": ""}`,
			secrets:           map[string][]byte{"url": []byte("http://localhost:8080/hooks")},
			expectedInitError: "unsupported scheme",
		},
		{
			name:              "Object URL fails before secure override",
			settings:          `{"url": {}}`,
			secrets:           map[string][]byte{"url": []byte("http://localhost:8080/hooks")},
			expectedInitError: "cannot unmarshal object",
		},
		{
			name:     "Empty decrypted URL preserves legacy loading",
			settings: `{"url": "http://localhost:8080/hooks"}`,
			secrets:  map[string][]byte{"url": {}},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("")),
			},
		},
		{
			name:     "Relative decrypted URL preserves legacy loading",
			settings: `{"url": null}`,
			secrets:  map[string][]byte{"url": []byte("hooks")},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("hooks")),
			},
		},
		{
			name:     "Redacted URL without secure value preserves legacy loading",
			settings: `{"url": "\u003csecret\u003e"}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("")),
			},
		},
		{
			name:     "Decrypted template overrides a redacted URL",
			settings: `{"url": "\u003csecret\u003e"}`,
			secrets:  map[string][]byte{"url": []byte(`http://localhost:8080/{{ .Status }}`)},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL(`http://localhost:8080/{{ .Status }}`)),
			},
		},
		{
			name:              "Invalid template syntax",
			settings:          `{"url": "http://localhost:8080/{{"}`,
			expectedInitError: "invalid webhook URL template syntax",
		},
		{
			name:              "JSON number is not YAML source text",
			settings:          `{"url":"http://localhost/h","payload":42}`,
			expectedInitError: "cannot unmarshal number",
		},
		{
			name:     "JSON object is accepted as a payload",
			settings: `{"url":"http://localhost/h","payload":{"count":2}}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("http://localhost/h")),
				Payload:        new(Payload{Value: map[string]any{"count": 2}}),
			},
		},
		{
			name:     "JSON object keeps nested values and exact large integers",
			settings: `{"url":"http://localhost/h","payload":{"items":[18446744073709551615,1.25,true,null,{"template":"{{ .Status }}","text":"true","unicode":"\ud83d\ude00"}]}}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("http://localhost/h")),
				Payload: new(Payload{Value: map[string]any{"items": []any{
					uint64(18446744073709551615), 1.25, true, nil,
					map[string]any{"template": "{{ .Status }}", "text": "true", "unicode": "😀"},
				}}}),
			},
		},
		{
			name:              "JSON object rejects integer overflow",
			settings:          `{"url":"http://localhost/h","payload":{"count":18446744073709551616}}`,
			expectedInitError: "integer out of range",
		},
		{
			name:              "Malformed YAML payload",
			settings:          `{"url":"http://localhost/h","payload":"items: ["}`,
			expectedInitError: "invalid webhook payload YAML",
		},
		{
			name:              "Multiple YAML documents are not a payload",
			settings:          `{"url":"http://localhost/h","payload":"first\n---\nsecond"}`,
			expectedInitError: "expected one document",
		},
		{
			name:     "JSON syntax inside YAML source keeps its types",
			settings: `{"url":"http://localhost/h","payload":"[18446744073709551615, 1.0e+20, true, {\"key\": [null, \"\"]}]\n"}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("http://localhost/h")),
				Payload:        new(Payload{Value: []any{uint64(18446744073709551615), 1.0e+20, true, map[string]any{"key": []any{nil, ""}}}}),
			},
		},
		{
			name:              "Duplicate YAML keys are rejected",
			settings:          `{"url":"http://localhost/h","payload":"{count: 1, count: 2}"}`,
			expectedInitError: `mapping key "count" already defined`,
		},
		{
			name:     "Legacy setting duplicates and stored duration grammar are unchanged",
			settings: `{"url":"http://localhost/first","url":"http://localhost/last","timeout":"1d"}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("http://localhost/last")),
				Timeout:        86400000000000,
			},
		},
		{
			name: "Minimal valid configuration",
			settings: `{
				"url": "http://webhook.example.com"
			}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("http://webhook.example.com")),
			},
		},
		{
			name:     "Secret url from decrypt",
			settings: `{}`,
			secrets: map[string][]byte{
				"url": []byte("http://webhook.example.com/secret"),
			},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("http://webhook.example.com/secret")),
			},
		},
		{
			name: "Secret overrides setting",
			settings: `{
				"url": "http://original.example.com"
			}`,
			secrets: map[string][]byte{
				"url": []byte("http://override.example.com"),
			},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            new(receivers.SecretTemplateURL("http://override.example.com")),
			},
		},
		{
			name:     "FullValidConfigForTesting is valid",
			settings: FullValidConfigForTesting,
			expectedConfig: func() Config {
				cfg := DefaultConfig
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
				"url": []byte(GetFullValidConfig().URL.String()),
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
			encoded, err := json.Marshal(actual)
			require.NoError(t, err)
			var wire struct {
				Payload *string `json:"payload"`
			}
			require.NoError(t, json.Unmarshal(encoded, &wire))
			if actual.Payload != nil {
				require.NotNil(t, wire.Payload)
			}
			var reloaded Config
			require.NoError(t, json.Unmarshal(encoded, &reloaded))
			require.Equal(t, c.expectedConfig.Payload, reloaded.Payload)
		})
	}
}
