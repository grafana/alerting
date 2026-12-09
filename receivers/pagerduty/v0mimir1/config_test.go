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
	"maps"
	"testing"
	"time"

	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v2"
	yamlv3 "gopkg.in/yaml.v3"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
)

func TestPagerdutyTestRoutingKey(t *testing.T) {
	t.Run("error if no routing key or key file", func(t *testing.T) {
		in := `
routing_key: ''
`
		var cfg Config
		err := yaml.UnmarshalStrict([]byte(in), &cfg)

		expected := "missing service or routing key in PagerDuty config"

		if err == nil {
			t.Fatalf("no error returned, expected:\n%v", expected)
		}
		if err.Error() != expected {
			t.Errorf("\nexpected:\n%v\ngot:\n%v", expected, err.Error())
		}
	})

}

func TestPagerdutyServiceKey(t *testing.T) {
	t.Run("error if no service key or key file", func(t *testing.T) {
		in := `
service_key: ''
`
		var cfg Config
		err := yaml.UnmarshalStrict([]byte(in), &cfg)

		expected := "missing service or routing key in PagerDuty config"

		if err == nil {
			t.Fatalf("no error returned, expected:\n%v", expected)
		}
		if err.Error() != expected {
			t.Errorf("\nexpected:\n%v\ngot:\n%v", expected, err.Error())
		}
	})

}

func TestPagerdutyDetails(t *testing.T) {
	tests := []struct {
		in      string
		checkFn func(map[string]any)
	}{
		{
			in: `
routing_key: 'xyz'
`,
			checkFn: func(d map[string]any) {
				if len(d) != 4 {
					t.Errorf("expected 4 items, got: %d", len(d))
				}
			},
		},
		{
			in: `
routing_key: 'xyz'
details:
  key1: val1
`,
			checkFn: func(d map[string]any) {
				if len(d) != 5 {
					t.Errorf("expected 5 items, got: %d", len(d))
				}
			},
		},
		{
			in: `
routing_key: 'xyz'
details:
  key1: val1
  key2: val2
  firing: firing
`,
			checkFn: func(d map[string]any) {
				if len(d) != 6 {
					t.Errorf("expected 6 items, got: %d", len(d))
				}
			},
		},
	}
	for _, tc := range tests {
		var cfg Config
		err := yaml.UnmarshalStrict([]byte(tc.in), &cfg)
		if err != nil {
			t.Errorf("expected no error, got:%v", err)
		}

		if tc.checkFn != nil {
			tc.checkFn(cfg.Details)
		}
	}
}

func TestPagerDutySource(t *testing.T) {
	for _, tc := range []struct {
		title string
		in    string

		expectedSource string
	}{
		{
			title: "check source field is backward compatible",
			in: `
routing_key: 'xyz'
client: 'alert-manager-client'
`,
			expectedSource: "alert-manager-client",
		},
		{
			title: "check source field is set",
			in: `
routing_key: 'xyz'
client: 'alert-manager-client'
source: 'alert-manager-source'
`,
			expectedSource: "alert-manager-source",
		},
	} {
		t.Run(tc.title, func(t *testing.T) {
			var cfg Config
			err := yaml.UnmarshalStrict([]byte(tc.in), &cfg)
			require.NoError(t, err)
			require.Equal(t, tc.expectedSource, cfg.Source)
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
			name:        "Missing url",
			mutate:      func(cfg *Config) { cfg.URL = nil },
			expectedErr: "missing url in PagerDuty config",
		},
		{
			name: "Missing service or routing key",
			mutate: func(cfg *Config) {
				cfg.RoutingKey = ""
				cfg.ServiceKey = ""
			},
			expectedErr: "missing service or routing key in PagerDuty config",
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

func TestPagerDutyDetailsCompatibility(t *testing.T) {
	cases := []struct {
		name    string
		details string
		want    string
	}{
		{name: "omitted", want: `null`},
		{name: "null", details: `,"details":null`, want: `null`},
		{name: "empty object", details: `,"details":{}`, want: `{}`},
		{name: "empty string", details: `,"details":""`},
		{name: "scalar", details: `,"details":42`},
		{name: "array", details: `,"details":["word"]`},
		{name: "null override", details: `,"details":{"firing":null}`, want: `{"firing":null}`},
		{
			name:    "flat strings",
			details: `,"details":{"firing":"override","flag":"true","count":"123","empty":""}`,
			want:    `{"firing":"override","flag":"true","count":"123","empty":""}`,
		},
		{
			name:    "nested maps and lists",
			details: `,"details":{"nested":{"null":null,"empty":"","list":[{"flag":true,"count":123},null,""]}}`,
			want:    `{"nested":{"null":null,"empty":"","list":[{"flag":true,"count":123},null,""]}}`,
		},
	}
	for _, decoder := range []struct {
		name     string
		decode   func([]byte, *Config) error
		defaults bool
	}{
		{name: "raw JSON", decode: func(b []byte, c *Config) error { return json.Unmarshal(b, c) }},
		{name: "YAML v2", decode: func(b []byte, c *Config) error { return yaml.UnmarshalStrict(b, c) }, defaults: true},
		{name: "YAML v3", decode: func(b []byte, c *Config) error { return yamlv3.Unmarshal(b, c) }, defaults: true},
		{name: "NewConfig", decode: func(b []byte, c *Config) error {
			var err error
			*c, err = NewConfig(b, receiversTesting.DecryptForTesting(map[string][]byte{"routing_key": []byte("test")}))
			return err
		}, defaults: true},
	} {
		t.Run(decoder.name, func(t *testing.T) {
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					var cfg Config
					err := decoder.decode([]byte(`{"url":"https://example.org","routing_key":"placeholder"`+tc.details+`}`), &cfg)
					if tc.want == "" {
						require.Error(t, err)
						return
					}
					require.NoError(t, err)
					require.NoError(t, cfg.Validate())
					if decoder.name == "NewConfig" {
						require.Equal(t, receivers.Secret("test"), cfg.RoutingKey)
					}
					want := tc.want
					if decoder.defaults {
						details := map[string]any{
							"firing":       `{{ .Alerts.Firing | toJson }}`,
							"resolved":     `{{ .Alerts.Resolved | toJson }}`,
							"num_firing":   `{{ .Alerts.Firing | len }}`,
							"num_resolved": `{{ .Alerts.Resolved | len }}`,
						}
						var overrides map[string]any
						require.NoError(t, json.Unmarshal([]byte(want), &overrides))
						maps.Copy(details, overrides)
						encoded, err := json.Marshal(details)
						require.NoError(t, err)
						want = string(encoded)
					}
					encoded, err := json.Marshal(cfg.Details)
					require.NoError(t, err)
					require.JSONEq(t, want, string(encoded))
				})
			}
		})
	}
}

func TestPagerDutyStoredDetailsNumberEncoding(t *testing.T) {
	const input = `{"url":"https://example.org","routing_key":"test","details":{"nested":{"numbers":[123,9007199254740993,18446744073709551615,0.123456789012345678901,1e400]}}}`
	const wantNumbers = `[123,9007199254740993,18446744073709551615,0.12345678901234568,"1e400"]`
	cfg, err := NewConfig(json.RawMessage(input), receiversTesting.DecryptForTesting(nil))
	require.NoError(t, err)
	require.Equal(t, map[string]any{"numbers": []any{
		int64(123), int64(9007199254740993), uint64(18446744073709551615), 0.12345678901234568, "1e400",
	}}, cfg.Details["nested"])

	t.Run("plain-secret JSON", func(t *testing.T) {
		encoded, err := receivers.PlainSecretsJSON.Marshal(cfg)
		require.NoError(t, err)
		require.Contains(t, string(encoded), `"routing_key":"test"`)
		require.Contains(t, string(encoded), `"numbers":`+wantNumbers)
	})

	for _, codec := range []struct {
		name      string
		marshal   func(any) ([]byte, error)
		unmarshal func([]byte, any) error
	}{
		{name: "YAML v2", marshal: yaml.Marshal, unmarshal: yaml.Unmarshal},
		{name: "YAML v3", marshal: yamlv3.Marshal, unmarshal: yamlv3.Unmarshal},
	} {
		t.Run(codec.name, func(t *testing.T) {
			encoded, err := codec.marshal(cfg)
			require.NoError(t, err)
			// Read the exported values without validating the redacted key.
			var decoded struct {
				Details struct {
					Nested struct {
						Numbers []any `yaml:"numbers"`
					} `yaml:"nested"`
				} `yaml:"details"`
			}
			require.NoError(t, codec.unmarshal(encoded, &decoded))
			numbers, err := json.Marshal(decoded.Details.Nested.Numbers)
			require.NoError(t, err)
			require.Equal(t, wantNumbers, string(numbers))
		})
	}
}

func TestPagerDutyDirectJSONDetailsNumbers(t *testing.T) {
	var cfg Config
	require.NoError(t, json.Unmarshal([]byte(`{"details":{"id":9007199254740993}}`), &cfg))
	require.Equal(t, float64(9007199254740992), cfg.Details["id"])

	var overflow Config
	require.ErrorContains(t, json.Unmarshal([]byte(`{"details":{"number":1e400}}`), &overflow),
		"cannot unmarshal number 1e400 into Go struct field Config.details of type float64")
}

func TestPagerDutyJSONDetailsDuplicateKeys(t *testing.T) {
	for _, tc := range []struct {
		name    string
		details string
		want    string
	}{
		{name: "legacy flat key", details: `{"a":"first","a":"last"}`, want: `"last"`},
		{name: "legacy flat null", details: `{"a":null,"a":"last"}`, want: `"last"`},
		{name: "root objects", details: `{"a":{"keep":1},"a":{"other":2}}`, want: `{"other":2}`},
		{name: "root string then list", details: `{"a":"old","a":["new"]}`, want: `["new"]`},
		{name: "root object then string", details: `{"a":{"n":1},"a":"last"}`, want: `"last"`},
		{name: "root list then null", details: `{"a":["new"],"a":null}`, want: `null`},
		{name: "root null then number", details: `{"a":null,"a":1}`, want: `1`},
		{name: "across repeated details fields", details: `{"a":"old"},"details":{"a":[]}`, want: `[]`},
		{name: "nested object", details: `{"a":{"n":1,"n":2}}`, want: `{"n":2}`},
		{name: "object in a list", details: `{"a":[{"n":1,"\u006e":2}]}`, want: `[{"n":2}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := json.RawMessage(`{"url":"https://example.org","routing_key":"test","details":` + tc.details + `}`)
			var raw Config
			require.NoError(t, json.Unmarshal(input, &raw))
			cfg, err := NewConfig(input, receiversTesting.DecryptForTesting(nil))
			require.NoError(t, err)
			for _, details := range []map[string]any{raw.Details, cfg.Details} {
				require.Contains(t, details, "a")
				encoded, err := json.Marshal(details["a"])
				require.NoError(t, err)
				require.Equal(t, tc.want, string(encoded))
			}
		})
	}
	t.Run("repeated flat details fields merge", func(t *testing.T) {
		var raw Config
		require.NoError(t, json.Unmarshal([]byte(`{"details":{"old":"keep","flat":"first"},"details":{"flat":"last"}}`), &raw))
		require.Equal(t, map[string]any{"old": "keep", "flat": "last"}, raw.Details)
	})
}

func TestPagerDutyYAMLDetailsKeys(t *testing.T) {
	for _, tc := range []struct {
		name   string
		key    string
		decode func([]byte, any) error
		valid  bool
	}{
		{name: "v2 quoted yes", key: `"yes"`, decode: yaml.UnmarshalStrict, valid: true},
		{name: "v2 ambiguous yes", key: "yes", decode: yaml.UnmarshalStrict},
		{name: "v2 numeric key", key: "42", decode: yaml.UnmarshalStrict},
		{name: "v3 plain yes", key: "yes", decode: yamlv3.Unmarshal, valid: true},
		{name: "v3 numeric key", key: "42", decode: yamlv3.Unmarshal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg Config
			err := tc.decode([]byte("routing_key: test\nurl: https://example.org\ndetails:\n  nested:\n    "+tc.key+": keep\n"), &cfg)
			if !tc.valid {
				require.ErrorContains(t, err, "details object keys must be strings")
				return
			}
			require.NoError(t, err)
			require.NoError(t, cfg.Validate())
			encoded, err := json.Marshal(cfg.Details["nested"])
			require.NoError(t, err)
			require.JSONEq(t, `{"yes":"keep"}`, string(encoded))
		})
	}
}

func TestPagerDutyJSONTimeout(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setting string
		want    time.Duration
		wire    string
		wantErr string
	}{
		{name: "omitted", wire: `"0s"`},
		{name: "zero duration", setting: `,"timeout":"0s"`, wire: `"0s"`},
		{name: "whole seconds", setting: `,"timeout":"5s"`, want: 5 * time.Second, wire: `"5s"`},
		{name: "days", setting: `,"timeout":"1d"`, want: 24 * time.Hour, wire: `"1d"`},
		{name: "seconds and milliseconds", setting: `,"timeout":"1s200ms"`, want: 1200 * time.Millisecond, wire: `"1s200ms"`},
		{name: "fractional seconds", setting: `,"timeout":"1.2s"`, wantErr: `unknown unit "." in duration "1.2s"`},
		{name: "microseconds", setting: `,"timeout":"250µs"`, wantErr: `unknown unit "µs" in duration "250µs"`},
		{name: "null", setting: `,"timeout":null`, wantErr: "empty duration string"},
		{name: "empty string", setting: `,"timeout":""`, wantErr: "empty duration string"},
		{name: "numeric zero", setting: `,"timeout":0`, wantErr: "cannot unmarshal number"},
		{name: "positive number", setting: `,"timeout":5`, wantErr: "cannot unmarshal number"},
		{name: "negative duration", setting: `,"timeout":"-1s"`, wantErr: `not a valid duration string: "-1s"`},
		{name: "signed positive duration", setting: `,"timeout":"+1s"`, wantErr: `not a valid duration string: "+1s"`},
		{name: "padded duration", setting: `,"timeout":" 1s "`, wantErr: `not a valid duration string: " 1s "`},
		{name: "out of range duration", setting: `,"timeout":"9223372036855ms"`, wantErr: "duration out of range"},
		{
			name:    "invalid timeout followed by valid duplicate",
			setting: `,"timeout":"timeout-test-marker","timeout":"1s"`,
			wantErr: `not a valid duration string: "timeout-test-marker"`,
		},
		{name: "object", setting: `,"timeout":{}`, wantErr: "cannot unmarshal object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := json.RawMessage(`{"url":"https://example.org","routing_key":"test"` + tc.setting + `}`)
			var raw Config
			rawErr := json.Unmarshal(settings, &raw)
			cfg, err := NewConfig(settings, receiversTesting.DecryptForTesting(nil))
			if tc.wantErr != "" {
				require.ErrorContains(t, rawErr, tc.wantErr)
				require.ErrorContains(t, err, "failed to unmarshal settings: ")
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, rawErr)
			require.NoError(t, err)
			require.Equal(t, tc.want, time.Duration(raw.Timeout))
			require.Equal(t, tc.want, time.Duration(cfg.Timeout))
			encoded, err := json.Marshal(cfg)
			require.NoError(t, err)
			var exported struct {
				Timeout json.RawMessage `json:"timeout"`
			}
			require.NoError(t, json.Unmarshal(encoded, &exported))
			if tc.want == 0 {
				require.Nil(t, exported.Timeout)
				return
			}
			require.JSONEq(t, tc.wire, string(exported.Timeout))
		})
	}
}

func TestPagerDutyDirectJSONUsesRawTimeout(t *testing.T) {
	for _, tc := range []struct {
		name    string
		timeout model.Duration
		wire    string
	}{
		{name: "zero omitted"},
		{name: "negative", timeout: model.Duration(-time.Second), wire: `"-1s"`},
		{name: "microseconds truncated to zero", timeout: model.Duration(250 * time.Microsecond), wire: `"0s"`},
		{name: "fractional milliseconds truncated", timeout: model.Duration(1500 * time.Microsecond), wire: `"1ms"`},
		{name: "whole milliseconds", timeout: model.Duration(1200 * time.Millisecond), wire: `"1s200ms"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := json.Marshal(Config{Timeout: tc.timeout})
			require.NoError(t, err)
			var wire struct {
				Timeout json.RawMessage `json:"timeout"`
			}
			require.NoError(t, json.Unmarshal(encoded, &wire))
			require.Equal(t, tc.wire, string(wire.Timeout))
		})
	}
}

func TestPagerDutyYAMLTimeout(t *testing.T) {
	for _, decoder := range []struct {
		name   string
		decode func([]byte, any) error
		encode func(any) ([]byte, error)
	}{
		{name: "v2", decode: yaml.UnmarshalStrict, encode: yaml.Marshal},
		{name: "v3", decode: yamlv3.Unmarshal, encode: yamlv3.Marshal},
	} {
		t.Run(decoder.name, func(t *testing.T) {
			for _, tc := range []struct {
				setting string
				want    time.Duration
			}{
				{setting: ""},
				{setting: "timeout: null\n"},
				{setting: "timeout: 0s\n"},
				{setting: "timeout: 0\n"},
				{setting: "timeout: 1d\n", want: 24 * time.Hour},
				{setting: "timeout: 1s200ms\n", want: 1200 * time.Millisecond},
				{setting: "description: &duration 5s\ntimeout: *duration\n", want: 5 * time.Second},
			} {
				var cfg Config
				require.NoError(t, decoder.decode([]byte("routing_key: test\n"+tc.setting), &cfg), tc.setting)
				require.Equal(t, tc.want, time.Duration(cfg.Timeout), tc.setting)
				encoded, err := decoder.encode(cfg)
				require.NoError(t, err)
				var roundTripped Config
				require.NoError(t, decoder.decode(encoded, &roundTripped))
				require.Equal(t, tc.want, time.Duration(roundTripped.Timeout), tc.setting)
			}
			for _, invalid := range []string{
				"timeout: ''", "timeout: {}", "timeout: 5", "timeout: 1.2s",
				"timeout: -1s", "timeout: +1s", "timeout: timeout-test-marker",
				"description: &bad timeout-test-marker\ntimeout: *bad",
			} {
				var cfg Config
				err := decoder.decode([]byte("routing_key: test\n"+invalid), &cfg)
				require.Error(t, err, invalid)
			}
			t.Run("microseconds", func(t *testing.T) {
				var cfg Config
				err := decoder.decode([]byte("routing_key: test\ntimeout: 250µs\n"), &cfg)
				require.ErrorContains(t, err, `unknown unit "µs" in duration "250µs"`)
			})
		})
	}
}

func TestPagerDutyYAMLTimeoutKeepsStrictValidation(t *testing.T) {
	var cfg Config
	err := yaml.UnmarshalStrict([]byte("routing_key: test\ntimeout: 5s\nunknown: value\n"), &cfg)
	require.ErrorContains(t, err, "field unknown not found")
}

func TestNewConfigPreservesExistingSettings(t *testing.T) {
	t.Run("case insensitive and duplicate keys", func(t *testing.T) {
		settings := json.RawMessage(`{"URL":"https://example.org","ROUTING_KEY":"inline","description":"first","DESCRIPTION":"last"}`)
		cfg, err := NewConfig(settings, receiversTesting.DecryptForTesting(nil))
		require.NoError(t, err)
		require.Equal(t, "https://example.org", cfg.URL.String())
		require.Equal(t, "last", cfg.Description)
		require.Equal(t, receivers.Secret("inline"), cfg.RoutingKey)
	})

	t.Run("decrypted keys override inline keys", func(t *testing.T) {
		settings := json.RawMessage(`{"url":"https://example.org","routing_key":"inline","service_key":"inline"}`)
		cfg, err := NewConfig(settings, receiversTesting.DecryptForTesting(map[string][]byte{
			"routing_key": []byte("decrypted-routing"),
			"service_key": []byte("decrypted-service"),
		}))
		require.NoError(t, err)
		require.Equal(t, receivers.Secret("decrypted-routing"), cfg.RoutingKey)
		require.Equal(t, receivers.Secret("decrypted-service"), cfg.ServiceKey)
	})

	t.Run("invalid JSON retains the decode error", func(t *testing.T) {
		_, err := NewConfig(json.RawMessage(`{"description":`), receiversTesting.DecryptForTesting(nil))
		require.EqualError(t, err, "failed to unmarshal settings: unexpected end of JSON input")
	})

	t.Run("trailing input is rejected", func(t *testing.T) {
		const input = `{"url":"https://example.org","routing_key":"test"}`
		decrypt := receiversTesting.DecryptForTesting(nil)
		_, err := NewConfig(json.RawMessage(input+" \n\t"), decrypt)
		require.NoError(t, err)
		_, err = NewConfig(json.RawMessage(input+` {}`), decrypt)
		require.EqualError(t, err, "failed to unmarshal settings: invalid character '{' after top-level value")
		_, err = NewConfig(json.RawMessage(input+` x`), decrypt)
		require.EqualError(t, err, "failed to unmarshal settings: invalid character 'x' after top-level value")
	})
}

func TestPagerDutyJSONTypeErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		wantErr string
	}{
		{
			name:    "numeric description",
			input:   `{"description":5}`,
			wantErr: "json: cannot unmarshal number into Go struct field Config.description of type string",
		},
		{
			name:    "array instead of object",
			input:   `[]`,
			wantErr: "json: cannot unmarshal array into Go value of type v0mimir1.Config",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg Config
			require.EqualError(t, json.Unmarshal([]byte(tc.input), &cfg), tc.wantErr)
			_, err := NewConfig(json.RawMessage(tc.input), receiversTesting.DecryptForTesting(nil))
			require.EqualError(t, err, "failed to unmarshal settings: "+tc.wantErr)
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
			name: "Error if missing url",
			settings: `{
				"routing_key": "key"
			}`,
			expectedInitError: "missing url in PagerDuty config",
		},
		{
			name: "Error if missing routing/service key",
			settings: `{
				"url": "http://localhost"
			}`,
			expectedInitError: "missing service or routing key in PagerDuty config",
		},
		{
			name: "Minimal valid with routing_key",
			settings: `{
				"url": "http://localhost",
				"routing_key": "test-key"
			}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            receivers.MustParseURL("http://localhost"),
				RoutingKey:     "test-key",
				Description:    DefaultConfig.Description,
				Client:         DefaultConfig.Client,
				ClientURL:      DefaultConfig.ClientURL,
				Source:         DefaultConfig.Client,
				Details:        DefaultPagerdutyDetails,
			},
		},
		{
			name: "Minimal valid with service_key",
			settings: `{
				"url": "http://localhost",
				"service_key": "test-key"
			}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            receivers.MustParseURL("http://localhost"),
				ServiceKey:     "test-key",
				Description:    DefaultConfig.Description,
				Client:         DefaultConfig.Client,
				ClientURL:      DefaultConfig.ClientURL,
				Source:         DefaultConfig.Client,
				Details:        DefaultPagerdutyDetails,
			},
		},
		{
			name: "Secrets from decrypt",
			settings: `{
				"url": "http://localhost"
			}`,
			secrets: map[string][]byte{
				"routing_key": []byte("secret-routing"),
				"service_key": []byte("secret-service"),
			},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            receivers.MustParseURL("http://localhost"),
				RoutingKey:     "secret-routing",
				ServiceKey:     "secret-service",
				Description:    DefaultConfig.Description,
				Client:         DefaultConfig.Client,
				ClientURL:      DefaultConfig.ClientURL,
				Source:         DefaultConfig.Client,
				Details:        DefaultPagerdutyDetails,
			},
		},
		{
			name: "Source defaults to Client when empty",
			settings: `{
				"url": "http://localhost",
				"routing_key": "test-key",
				"client": "custom-client"
			}`,
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            receivers.MustParseURL("http://localhost"),
				RoutingKey:     "test-key",
				Description:    DefaultConfig.Description,
				Client:         "custom-client",
				ClientURL:      DefaultConfig.ClientURL,
				Source:         "custom-client",
				Details:        DefaultPagerdutyDetails,
			},
		},
		{
			name: "Details merges with defaults",
			settings: `{
				"url": "http://localhost",
				"routing_key": "test-key",
				"details": {"custom_key": "custom_value"}
			}`,
			expectedConfig: func() Config {
				details := make(map[string]any)
				for k, v := range DefaultPagerdutyDetails {
					details[k] = v
				}
				details["custom_key"] = "custom_value"
				return Config{
					NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
					HTTPConfig:     &defaultHTTPConfig,
					URL:            receivers.MustParseURL("http://localhost"),
					RoutingKey:     "test-key",
					Description:    DefaultConfig.Description,
					Client:         DefaultConfig.Client,
					ClientURL:      DefaultConfig.ClientURL,
					Source:         DefaultConfig.Client,
					Details:        details,
				}
			}(),
		},
		{
			name: "Secrets override settings",
			settings: `{
				"url": "http://localhost",
				"routing_key": "original-routing",
				"service_key": "original-service"
			}`,
			secrets: map[string][]byte{
				"routing_key": []byte("override-routing"),
				"service_key": []byte("override-service"),
			},
			expectedConfig: Config{
				NotifierConfig: receivers.NotifierConfig{VSendResolved: true},
				HTTPConfig:     &defaultHTTPConfig,
				URL:            receivers.MustParseURL("http://localhost"),
				RoutingKey:     "override-routing",
				ServiceKey:     "override-service",
				Description:    DefaultConfig.Description,
				Client:         DefaultConfig.Client,
				ClientURL:      DefaultConfig.ClientURL,
				Source:         DefaultConfig.Client,
				Details:        DefaultPagerdutyDetails,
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
				// NewConfig merges DefaultPagerdutyDetails into Details
				for k, v := range DefaultPagerdutyDetails {
					if _, ok := cfg.Details[k]; !ok {
						cfg.Details[k] = v
					}
				}
				return cfg
			}(),
		},
		{
			name:     "GetFullValidConfig round-trips through JSON",
			settings: func() string { b, _ := json.Marshal(GetFullValidConfig()); return string(b) }(),
			secrets: map[string][]byte{
				"routing_key": []byte(string(GetFullValidConfig().RoutingKey)),
				"service_key": []byte(string(GetFullValidConfig().ServiceKey)),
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
