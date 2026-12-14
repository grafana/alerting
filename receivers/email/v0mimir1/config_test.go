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
	"bytes"
	"crypto/tls"
	"encoding/json"
	"net/mail"
	"reflect"
	"testing"

	"github.com/go-kit/log"
	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"
	"gopkg.in/yaml.v2"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	"github.com/grafana/alerting/templates"
)

func TestNewNotifierWithIPv6Smarthost(t *testing.T) {
	settings := json.RawMessage(`{"to":"to@example.com","from":"from@example.com","smarthost":"[::1]:587"}`)
	n, err := Factory.NewNotifier(settings, receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
		Template: templates.ForTests(t),
		Logger:   log.NewNopLogger(),
	})
	require.NoError(t, err)
	require.NotNil(t, n)
}

func TestEmailToIsPresent(t *testing.T) {
	in := `
to: ''
`
	var cfg Config
	err := yaml.UnmarshalStrict([]byte(in), &cfg)

	expected := "missing to address in email config"

	if err == nil {
		t.Fatalf("no error returned, expected:\n%v", expected)
	}
	if err.Error() != expected {
		t.Errorf("\nexpected:\n%v\ngot:\n%v", expected, err.Error())
	}
}

func TestEmailHeadersCollision(t *testing.T) {
	in := `
to: 'to@email.com'
headers:
  Subject: 'Alert'
  subject: 'New Alert'
`
	var cfg Config
	err := yaml.UnmarshalStrict([]byte(in), &cfg)

	expected := "duplicate header \"Subject\" in email config"

	if err == nil {
		t.Fatalf("no error returned, expected:\n%v", expected)
	}
	if err.Error() != expected {
		t.Errorf("\nexpected:\n%v\ngot:\n%v", expected, err.Error())
	}
}

func TestEmailToAllowsMultipleAdresses(t *testing.T) {
	in := `
to: 'a@example.com, ,b@example.com,c@example.com'
`
	var cfg Config
	err := yaml.UnmarshalStrict([]byte(in), &cfg)
	if err != nil {
		t.Fatal(err)
	}

	expected := []*mail.Address{
		{Address: "a@example.com"},
		{Address: "b@example.com"},
		{Address: "c@example.com"},
	}

	res, err := mail.ParseAddressList(cfg.To)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(res, expected) {
		t.Fatalf("expected %v, got %v", expected, res)
	}
}

func TestEmailDisallowMalformed(t *testing.T) {
	in := `
to: 'a@'
`
	var cfg Config
	err := yaml.UnmarshalStrict([]byte(in), &cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = mail.ParseAddressList(cfg.To)
	if err == nil {
		t.Fatalf("no error returned, expected:\n%v", "mail: no angle-addr")
	}
}

func TestNewConfig(t *testing.T) {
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
			name: "Error if missing to",
			settings: `{
				"from": "a@b.com",
				"smarthost": "smtp:587"
			}`,
			expectedInitError: "missing to address in email config",
		},
		{
			name: "Error if missing smarthost",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com"
			}`,
			expectedInitError: "missing smarthost in email config",
		},
		{
			name: "Error if missing from",
			settings: `{
				"to": "a@b.com",
				"smarthost": "smtp:587"
			}`,
			expectedInitError: "missing from address in email config",
		},
		{
			name: "Minimal valid configuration",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com",
				"smarthost": "smtp:587"
			}`,
			expectedConfig: Config{
				NotifierConfig: DefaultConfig.NotifierConfig,
				To:             "a@b.com",
				From:           "b@b.com",
				Smarthost:      receivers.HostPort{Host: "smtp", Port: "587"},
				Headers:        map[string]string{},
				HTML:           DefaultConfig.HTML,
			},
		},
		{
			name: "Secret fields from decrypt",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com",
				"smarthost": "smtp:587"
			}`,
			secrets: map[string][]byte{
				"auth_password": []byte("secret-pass"),
				"auth_secret":   []byte("secret-sec"),
			},
			expectedConfig: Config{
				NotifierConfig: DefaultConfig.NotifierConfig,
				To:             "a@b.com",
				From:           "b@b.com",
				Smarthost:      receivers.HostPort{Host: "smtp", Port: "587"},
				AuthPassword:   "secret-pass",
				AuthSecret:     "secret-sec",
				Headers:        map[string]string{},
				HTML:           DefaultConfig.HTML,
			},
		},
		{
			name: "Secrets override settings",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com",
				"smarthost": "smtp:587",
				"auth_password": "original"
			}`,
			secrets: map[string][]byte{
				"auth_password": []byte("override"),
			},
			expectedConfig: Config{
				NotifierConfig: DefaultConfig.NotifierConfig,
				To:             "a@b.com",
				From:           "b@b.com",
				Smarthost:      receivers.HostPort{Host: "smtp", Port: "587"},
				AuthPassword:   "override",
				Headers:        map[string]string{},
				HTML:           DefaultConfig.HTML,
			},
		},
		{
			name: "Multiple addresses in to",
			settings: `{
				"to": "a@example.com, ,b@example.com,c@example.com",
				"from": "b@b.com",
				"smarthost": "smtp:587"
			}`,
			expectedConfig: Config{
				NotifierConfig: DefaultConfig.NotifierConfig,
				To:             "a@example.com, ,b@example.com,c@example.com",
				From:           "b@b.com",
				Smarthost:      receivers.HostPort{Host: "smtp", Port: "587"},
				Headers:        map[string]string{},
				HTML:           DefaultConfig.HTML,
			},
		},
		{
			name: "Inline TLS material and secure key are not loaded",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com",
				"smarthost": "smtp:587",
				"tls_config": {"ca": "synthetic-ca", "cert": "synthetic-cert", "key": "synthetic-key"}
			}`,
			secrets: map[string][]byte{
				"tls_config.key": []byte("synthetic-secure-key"),
			},
			expectedConfig: Config{
				NotifierConfig: DefaultConfig.NotifierConfig,
				To:             "a@b.com",
				From:           "b@b.com",
				Smarthost:      receivers.HostPort{Host: "smtp", Port: "587"},
				Headers:        map[string]string{},
				HTML:           DefaultConfig.HTML,
			},
		},
		{
			name: "Authentication secrets still load and a secure TLS key alone is ignored",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com",
				"smarthost": "smtp:587"
			}`,
			secrets: map[string][]byte{
				"auth_password":  []byte("pass"),
				"auth_secret":    []byte("sec"),
				"tls_config.key": []byte("key"),
			},
			expectedConfig: Config{
				NotifierConfig: DefaultConfig.NotifierConfig,
				To:             "a@b.com",
				From:           "b@b.com",
				Smarthost:      receivers.HostPort{Host: "smtp", Port: "587"},
				AuthPassword:   "pass",
				AuthSecret:     "sec",
				Headers:        map[string]string{},
				HTML:           DefaultConfig.HTML,
			},
		},
		{
			name: "Duplicate headers",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com",
				"smarthost": "smtp:587",
				"headers": {"Subject": "a", "subject": "b"}
			}`,
			expectedInitError: "duplicate header",
		},
		{
			name:     "FullValidConfigForTesting is valid",
			settings: FullValidConfigForTesting,
			expectedConfig: func() Config {
				cfg := DefaultConfig
				_ = json.Unmarshal([]byte(FullValidConfigForTesting), &cfg)
				// validate() normalizes headers
				cfg.Headers = map[string]string{"Subject": "test subject"}
				return cfg
			}(),
		},
		{
			name:     "GetFullValidConfig round-trips through JSON",
			settings: func() string { b, _ := json.Marshal(GetFullValidConfig()); return string(b) }(),
			secrets: map[string][]byte{
				"auth_password": []byte(string(GetFullValidConfig().AuthPassword)),
				"auth_secret":   []byte(string(GetFullValidConfig().AuthSecret)),
			},
			expectedConfig: GetFullValidConfig(),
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

func TestNewConfig_TLSOptions(t *testing.T) {
	const required = `{"to":"to@example.com","from":"from@example.com","smarthost":"smtp.example.com:587"`
	for _, tc := range []struct {
		name    string
		options string
		want    httpcfg.TLSConfig
		invalid bool
	}{
		{name: "omitted"},
		{name: "null", options: `,"tls_config":null`},
		{name: "empty object", options: `,"tls_config":{}`},
		{name: "empty inline material", options: `,"tls_config":{"ca":"","cert":null,"key":""}`},
		{name: "scalar", options: `,"tls_config":"invalid"`, invalid: true},
		{
			name:    "supported options",
			options: `,"tls_config":{"server_name":"smtp.example.com","insecure_skip_verify":true,"min_version":"TLS12","max_version":"TLS13"}`,
			want: httpcfg.TLSConfig{
				ServerName:         "smtp.example.com",
				InsecureSkipVerify: true,
				MinVersion:         tls.VersionTLS12,
				MaxVersion:         tls.VersionTLS13,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := NewConfig(json.RawMessage(required+tc.options+`}`), receiversTesting.DecryptForTesting(nil))
			if tc.invalid {
				require.ErrorContains(t, err, "failed to unmarshal settings")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, cfg.TLSConfig)
		})
	}
}

func TestTypedConfig_TLSOptions(t *testing.T) {
	decoders := []struct {
		name   string
		decode func([]byte, any) error
	}{
		{"JSON", json.Unmarshal},
		{"lenient YAML v2", yaml.Unmarshal},
		{"strict YAML v2", yaml.UnmarshalStrict},
		{"lenient YAML v3", yamlv3.Unmarshal},
		{"strict YAML v3", func(input []byte, out any) error {
			decoder := yamlv3.NewDecoder(bytes.NewReader(input))
			decoder.KnownFields(true)
			return decoder.Decode(out)
		}},
	}
	// Use syntax that both JSON and YAML accept so each decoder gets the same input.
	const required = `{"to":"to@example.com"`
	for _, tc := range []struct {
		name    string
		options string
		want    httpcfg.TLSConfig
		invalid bool
	}{
		{name: "omitted"},
		{name: "null", options: `,"tls_config":null`},
		{name: "empty object", options: `,"tls_config":{}`},
		{name: "scalar", options: `,"tls_config":"invalid"`, invalid: true},
		{
			name:    "supported object",
			options: `,"tls_config":{"server_name":"smtp.example.com","insecure_skip_verify":true,"min_version":"TLS12","max_version":"TLS13"}`,
			want: httpcfg.TLSConfig{
				ServerName:         "smtp.example.com",
				InsecureSkipVerify: true,
				MinVersion:         tls.VersionTLS12,
				MaxVersion:         tls.VersionTLS13,
			},
		},
	} {
		for _, decoder := range decoders {
			t.Run(decoder.name+"/"+tc.name, func(t *testing.T) {
				var cfg Config
				err := decoder.decode([]byte(required+tc.options+`}`), &cfg)
				if tc.invalid {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
				require.Equal(t, tc.want, cfg.TLSConfig)
			})
		}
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
			name:        "Missing to",
			mutate:      func(cfg *Config) { cfg.To = "" },
			expectedErr: "missing to address in email config",
		},
		{
			name:        "Missing smarthost",
			mutate:      func(cfg *Config) { cfg.Smarthost = receivers.HostPort{} },
			expectedErr: "missing smarthost in email config",
		},
		{
			name:        "Missing from",
			mutate:      func(cfg *Config) { cfg.From = "" },
			expectedErr: "missing from address in email config",
		},
		{
			name:        "Duplicate headers",
			mutate:      func(cfg *Config) { cfg.Headers = map[string]string{"Subject": "a", "subject": "b"} },
			expectedErr: "duplicate header",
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
