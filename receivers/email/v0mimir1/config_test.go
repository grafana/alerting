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
	"fmt"
	"net/mail"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"
	"gopkg.in/yaml.v2"

	commoncfg "github.com/prometheus/common/config"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
)

func TestTLSValueDecoders(t *testing.T) {
	const jsonSettings = `"to":"to@example.com","from":"from@example.com","smarthost":"smtp.example.com:587"`
	const yamlSettings = "to: to@example.com\nfrom: from@example.com\nsmarthost: smtp.example.com:587\n"
	for _, tc := range []struct {
		name       string
		tlsJSON    string
		tlsYAML    string
		serverName string
		invalid    bool
	}{
		{name: "omitted"},
		{name: "null", tlsJSON: `,"tls_config":null`, tlsYAML: "tls_config: null"},
		{name: "empty", tlsJSON: `,"tls_config":{}`, tlsYAML: "tls_config: {}"},
		{name: "scalar", tlsJSON: `,"tls_config":"bad"`, tlsYAML: "tls_config: bad", invalid: true},
		{name: "object", tlsJSON: `,"tls_config":{"server_name":"smtp.example.com"}`, tlsYAML: "tls_config: {server_name: smtp.example.com}", serverName: "smtp.example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, decoder := range []struct {
				name   string
				decode func(*Config) error
			}{
				{name: "native settings", decode: func(cfg *Config) error {
					var err error
					*cfg, err = NewConfig(json.RawMessage("{"+jsonSettings+tc.tlsJSON+"}"), receiversTesting.DecryptForTesting(nil))
					return err
				}},
				{name: "direct JSON", decode: func(cfg *Config) error {
					return json.Unmarshal([]byte("{"+jsonSettings+tc.tlsJSON+"}"), cfg)
				}},
				{name: "YAML v2", decode: func(cfg *Config) error {
					return yaml.UnmarshalStrict([]byte(yamlSettings+tc.tlsYAML), cfg)
				}},
				{name: "YAML v3", decode: func(cfg *Config) error {
					return yamlv3.Unmarshal([]byte(yamlSettings+tc.tlsYAML), cfg)
				}},
			} {
				t.Run(decoder.name, func(t *testing.T) {
					var cfg Config
					err := decoder.decode(&cfg)
					if tc.invalid {
						require.Error(t, err)
						return
					}
					require.NoError(t, err)
					require.Equal(t, httpcfg.TLSConfig{ServerName: tc.serverName}, cfg.TLSConfig)
					encoded, err := json.Marshal(cfg)
					require.NoError(t, err)
					var settings map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(encoded, &settings))
					want := `{"insecure_skip_verify":false}`
					if tc.serverName != "" {
						want = fmt.Sprintf(`{"insecure_skip_verify":false,"server_name":%q}`, tc.serverName)
					}
					require.JSONEq(t, want, string(settings["tls_config"]))
				})
			}
		})
	}
}

func TestThreadingOptionalSettings(t *testing.T) {
	const required = `"to":"to@example.com","from":"from@example.com","smarthost":"smtp.example.com:587"`
	for _, tc := range []struct {
		name string
		wire string
		want *ThreadingConfig
	}{
		{name: "omitted"},
		{name: "null", wire: `,"threading":null`},
		{name: "empty", wire: `,"threading":{}`, want: &ThreadingConfig{}},
		{name: "explicitly disabled", wire: `,"threading":{"enabled":false}`, want: &ThreadingConfig{}},
		{name: "disabled with date", wire: `,"threading":{"enabled":false,"thread_by_date":"daily"}`, want: &ThreadingConfig{ThreadByDate: "daily"}},
		{name: "enabled", wire: `,"threading":{"enabled":true,"thread_by_date":"none"}`, want: &ThreadingConfig{Enabled: true, ThreadByDate: "none"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := []byte("{" + required + tc.wire + "}")
			loaded, err := NewConfig(input, receiversTesting.DecryptForTesting(nil))
			require.NoError(t, err)
			require.Equal(t, tc.want, loaded.Threading)
			for _, decode := range []func([]byte, any) error{json.Unmarshal, yaml.UnmarshalStrict, yamlv3.Unmarshal} {
				var cfg Config
				require.NoError(t, decode(input, &cfg))
				require.Equal(t, tc.want, cfg.Threading)
			}

			stored, err := receivers.PlainSecretsJSON.Marshal(loaded)
			require.NoError(t, err)
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(stored, &fields))
			if tc.want == nil {
				require.NotContains(t, fields, "threading")
			} else {
				require.Contains(t, fields, "threading")
			}
			reloaded, err := NewConfig(stored, receiversTesting.DecryptForTesting(nil))
			require.NoError(t, err)
			require.Equal(t, tc.want, reloaded.Threading)
		})
	}
}

func TestThreadingValidation(t *testing.T) {
	const required = `"to":"to@example.com","from":"from@example.com","smarthost":"smtp.example.com:587"`
	for _, tc := range []struct {
		name, extra, wantError string
	}{
		{name: "omitted"},
		{name: "null", extra: `,"threading":null`},
		{name: "empty", extra: `,"threading":{}`},
		{name: "disabled", extra: `,"threading":{"enabled":false,"thread_by_date":"unused"},"headers":{"references":"custom"}`},
		{name: "daily", extra: `,"threading":{"enabled":true,"thread_by_date":"daily"}`},
		{name: "none", extra: `,"threading":{"enabled":true,"thread_by_date":"none"}`},
		{name: "invalid date", extra: `,"threading":{"enabled":true,"thread_by_date":"weekly"}`, wantError: "threading.thread_by_date must be either 'none' or 'daily'"},
		{name: "missing date", extra: `,"threading":{"enabled":true}`, wantError: "threading.thread_by_date must be either 'none' or 'daily'"},
		{name: "references conflict", extra: `,"threading":{"enabled":true,"thread_by_date":"none"},"headers":{"references":"custom"}`, wantError: "conflicts with custom References header"},
		{name: "in-reply-to conflict", extra: `,"threading":{"enabled":true,"thread_by_date":"none"},"headers":{"in-reply-to":"custom"}`, wantError: "conflicts with custom In-Reply-To header"},
		{name: "scalar", extra: `,"threading":true`, wantError: "failed to unmarshal settings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewConfig(json.RawMessage("{"+required+tc.extra+"}"), receiversTesting.DecryptForTesting(nil))
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
		})
	}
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
			name: "TLS config key from secrets",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com",
				"smarthost": "smtp:587",
				"tls_config": {"cert": "cert-pem"}
			}`,
			secrets: map[string][]byte{
				"tls_config.key": []byte("tls-private-key"),
			},
			expectedConfig: Config{
				NotifierConfig: DefaultConfig.NotifierConfig,
				To:             "a@b.com",
				From:           "b@b.com",
				Smarthost:      receivers.HostPort{Host: "smtp", Port: "587"},
				Headers:        map[string]string{},
				HTML:           DefaultConfig.HTML,
				TLSConfig: httpcfg.TLSConfig{
					Cert: "cert-pem",
					Key:  commoncfg.Secret("tls-private-key"),
				},
			},
		},
		{
			name: "All secrets at once",
			settings: `{
				"to": "a@b.com",
				"from": "b@b.com",
				"smarthost": "smtp:587",
				"tls_config": {"cert": "cert-pem"}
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
				TLSConfig: httpcfg.TLSConfig{
					Cert: "cert-pem",
					Key:  commoncfg.Secret("key"),
				},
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
		{
			name:        "Invalid TLS config",
			mutate:      func(cfg *Config) { cfg.TLSConfig = httpcfg.TLSConfig{Key: "key-without-cert"} },
			expectedErr: "invalid tls_config",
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
