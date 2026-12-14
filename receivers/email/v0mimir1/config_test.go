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
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/mail"
	"reflect"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v2"

	commoncfg "github.com/prometheus/common/config"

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

func TestNewConfigTLSModes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		port       string
		requireTLS string
		wantErr    string
	}{
		{name: "implicit TLS with require_tls omitted", port: "465", wantErr: "unable to use specified CA cert"},
		{name: "implicit TLS with require_tls false", port: "465", requireTLS: `,"require_tls":false`, wantErr: "unable to use specified CA cert"},
		{name: "implicit TLS with require_tls true", port: "465", requireTLS: `,"require_tls":true`, wantErr: "unable to use specified CA cert"},
		{name: "required STARTTLS", port: "587", requireTLS: `,"require_tls":true`, wantErr: "unable to use specified CA cert"},
		{name: "plain SMTP with require_tls omitted", port: "587"},
		{name: "plain SMTP with require_tls null", port: "587", requireTLS: `,"require_tls":null`},
		{name: "plain SMTP with require_tls false", port: "587", requireTLS: `,"require_tls":false`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := fmt.Sprintf(`{"to":"to@example.com","from":"from@example.com","smarthost":"smtp:%s","tls_config":{"ca":"invalid-ca"}%s}`, tc.port, tc.requireTLS)
			cfg, err := NewConfig(json.RawMessage(settings), receiversTesting.DecryptForTesting(nil))
			if tc.wantErr != "" {
				require.ErrorContains(t, err, "invalid tls_config: "+tc.wantErr)
				require.NotContains(t, err.Error(), "invalid-ca")
				return
			}
			require.NoError(t, err)
			require.Equal(t, httpcfg.TLSConfig{CA: "invalid-ca"}, cfg.TLSConfig)
		})
	}
}

func TestNewConfigTLSValue(t *testing.T) {
	const settings = `{"to":"to@example.com","from":"from@example.com","smarthost":"smtp:587","require_tls":true`
	for _, tc := range []struct {
		name    string
		tlsJSON string
		wantErr string
	}{
		{name: "omitted"},
		{name: "null", tlsJSON: `,"tls_config":null`},
		{name: "empty object", tlsJSON: `,"tls_config":{}`},
		{name: "scalar rejected by decoder", tlsJSON: `,"tls_config":"invalid"`, wantErr: "failed to unmarshal settings"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := NewConfig(json.RawMessage(settings+tc.tlsJSON+`}`), receiversTesting.DecryptForTesting(nil))
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, httpcfg.TLSConfig{}, cfg.TLSConfig)
		})
	}
}

func TestNewConfigTLSClientCertificate(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	cert := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             time.Unix(0, 0),
		NotAfter:              time.Unix(1, 0),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	certDER, err := x509.CreateCertificate(rand.Reader, cert, cert, pub, key)
	require.NoError(t, err)
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}))
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})

	settings, err := json.Marshal(Config{
		To:        "to@example.com",
		From:      "from@example.com",
		Smarthost: receivers.HostPort{Host: "smtp", Port: "465"},
		TLSConfig: httpcfg.TLSConfig{CA: certPEM, Cert: certPEM},
	})
	require.NoError(t, err)

	t.Run("valid PEM after decrypt", func(t *testing.T) {
		cfg, err := NewConfig(settings, receiversTesting.DecryptForTesting(map[string][]byte{"tls_config.key": keyPEM}))
		require.NoError(t, err)
		require.Equal(t, httpcfg.TLSConfig{CA: certPEM, Cert: certPEM, Key: commoncfg.Secret(keyPEM)}, cfg.TLSConfig)
	})
	t.Run("invalid decrypted key", func(t *testing.T) {
		_, err := NewConfig(settings, receiversTesting.DecryptForTesting(map[string][]byte{"tls_config.key": []byte("invalid-private-key")}))
		require.ErrorContains(t, err, "invalid tls_config: unable to use specified client cert")
		require.NotContains(t, err.Error(), "invalid-private-key")
	})
}

func TestValidateTLSVersions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		active  bool
		min     commoncfg.TLSVersion
		max     commoncfg.TLSVersion
		wantErr bool
	}{
		{name: "rejects inverted active bounds", active: true, min: commoncfg.TLSVersions["TLS13"], max: commoncfg.TLSVersions["TLS12"], wantErr: true},
		{name: "accepts inverted unused bounds", min: commoncfg.TLSVersions["TLS13"], max: commoncfg.TLSVersions["TLS12"]},
		{name: "accepts equal bounds", active: true, min: commoncfg.TLSVersions["TLS12"], max: commoncfg.TLSVersions["TLS12"]},
		{name: "accepts minimum only", active: true, min: commoncfg.TLSVersions["TLS12"]},
		{name: "accepts maximum only", active: true, max: commoncfg.TLSVersions["TLS12"]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{
				To:         "to@example.com",
				From:       "from@example.com",
				Smarthost:  receivers.HostPort{Host: "smtp", Port: "587"},
				RequireTLS: new(tc.active),
				TLSConfig:  httpcfg.TLSConfig{MinVersion: tc.min, MaxVersion: tc.max},
			}
			err := cfg.Validate()
			if tc.wantErr {
				require.ErrorContains(t, err, "invalid tls_config: tls_config.max_version must be greater than or equal to tls_config.min_version")
				return
			}
			require.NoError(t, err)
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
