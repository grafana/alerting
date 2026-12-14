package compat_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/go-kit/log"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/prometheus/alertmanager/config"
	commoncfg "github.com/prometheus/common/config"
	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"
	"gopkg.in/yaml.v2"

	"github.com/grafana/alerting/definition/compat"
	"github.com/grafana/alerting/notify"
	"github.com/grafana/alerting/receivers"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	webhook "github.com/grafana/alerting/receivers/webhook/v0mimir1"
	"github.com/grafana/alerting/templates"
)

func TestWebhookHTTPAndOAuth2TLSImportRoundTrip(t *testing.T) {
	const minimal = `
route:
  receiver: webhook
receivers:
- name: webhook
  webhook_configs:
  - url: https://webhook.example.com/
`
	const httpConfig = `    http_config:
      tls_config:
        server_name: webhook.example.com
        insecure_skip_verify: true
        min_version: TLS12
        max_version: TLS13
%s      oauth2:
        client_id: test-id
        client_secret: synthetic-client-secret
        token_url: https://token.example.com/
        tls_config:
          server_name: token.example.com
          insecure_skip_verify: true
          min_version: TLS12
          max_version: TLS13
%s`
	for _, tc := range []struct {
		name, extra string
		lost        func(c *commoncfg.HTTPClientConfig)
	}{
		{name: "minimal"},
		{name: "supported options", extra: fmt.Sprintf(httpConfig, "", "")},
		{name: "empty inline fields", extra: fmt.Sprintf(httpConfig, "        ca: ''\n", "          cert: null\n          key: ''\n")},
		{
			name:  "HTTP inline CA",
			extra: fmt.Sprintf(httpConfig, "        ca: synthetic-ca\n", ""),
			lost:  func(c *commoncfg.HTTPClientConfig) { c.TLSConfig.CA = "synthetic-ca" },
		},
		{
			name:  "OAuth2 inline certificate and key",
			extra: fmt.Sprintf(httpConfig, "", "          cert: synthetic-cert\n          key: synthetic-key\n"),
			lost: func(c *commoncfg.HTTPClientConfig) {
				c.OAuth2.TLSConfig.Cert, c.OAuth2.TLSConfig.Key = "synthetic-cert", "synthetic-key"
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, strict := range []bool{true, false} {
				decoder := yamlv3.NewDecoder(strings.NewReader(minimal + tc.extra))
				decoder.KnownFields(strict)
				var parsed config.Config
				require.NoError(t, decoder.Decode(&parsed))
				require.Len(t, parsed.Receivers, 1)
				original := parsed.Receivers[0]
				local := compat.UpstreamReceiverToDefinitionReceiver(original)
				back := compat.DefinitionReceiverToUpstreamReceiver(local)
				require.Len(t, back.WebhookConfigs, 1)
				cmpOptions := []cmp.Option{cmp.Exporter(func(reflect.Type) bool { return true }), cmpopts.EquateEmpty()}
				// The import check compares the parsed and reconstructed receivers.
				if tc.lost != nil {
					require.False(t, cmp.Equal(original, back, cmpOptions...))
					httpConfig := back.WebhookConfigs[0].HTTPConfig
					require.NotNil(t, httpConfig)
					require.NotNil(t, httpConfig.OAuth2)
					for _, tlsConfig := range []commoncfg.TLSConfig{httpConfig.TLSConfig, httpConfig.OAuth2.TLSConfig} {
						require.Empty(t, tlsConfig.CA)
						require.Empty(t, tlsConfig.Cert)
						require.Empty(t, tlsConfig.Key)
					}
					tc.lost(httpConfig)
					require.True(t, cmp.Equal(original, back, cmpOptions...), "only the unsupported TLS fields differ")
					continue
				}
				require.True(t, cmp.Equal(original, back, cmpOptions...))
				settings := materializeWebhookSettings(t, local)
				decrypt := receiversTesting.DecryptForTesting(nil)
				cfg, err := webhook.NewConfig(settings, decrypt)
				require.NoError(t, err)
				want := original.WebhookConfigs[0].HTTPConfig
				got := cfg.HTTPConfig.ToCommonHTTPClientConfig()
				require.Equal(t, want.TLSConfig, got.TLSConfig)
				if want.OAuth2 == nil {
					require.Nil(t, got.OAuth2)
				} else {
					require.NotNil(t, got.OAuth2)
					require.Equal(t, want.OAuth2.TLSConfig, got.OAuth2.TLSConfig)
					require.Equal(t, want.OAuth2.ClientSecret, got.OAuth2.ClientSecret)
				}
				tmpl, err := new(templates.Factory).GetTemplate(templates.MimirKind)
				require.NoError(t, err)
				n, err := webhook.Factory.NewNotifier(settings, decrypt, receivers.Metadata{}, receivers.NotifierOpts{
					Template: tmpl,
					Logger:   log.NewNopLogger(),
				})
				require.NoError(t, err)
				require.NotNil(t, n)
			}
		})
	}
}

func TestWebhookHTTPAndOAuth2TLSInTypedLegacySettings(t *testing.T) {
	// Flow-style YAML lets both JSON and YAML decoders use the same settings.
	const input = `{
  "name":"webhook",
  "webhook_configs":[{
    "url":"https://webhook.example.com/",
    "http_config":{
      "tls_config":{"ca":"synthetic-ca","cert":"synthetic-cert","key":"synthetic-key","server_name":"webhook.example.com"},
      "oauth2":{
        "client_id":"test-id","client_secret":"synthetic-client-secret","token_url":"https://token.example.com/",
        "tls_config":{"ca":"synthetic-ca","cert":"synthetic-cert","key":"synthetic-key","server_name":"token.example.com"}
      }
    }
  }]
}`
	for _, tc := range []struct {
		name   string
		decode func([]byte, any) error
		strict bool
	}{
		{name: "JSON", decode: json.Unmarshal},
		{name: "YAML v2", decode: yaml.Unmarshal},
		{name: "YAML v3", decode: yamlv3.Unmarshal},
		{name: "strict YAML v2", decode: yaml.UnmarshalStrict, strict: true},
		{name: "strict YAML v3", strict: true, decode: func(data []byte, out any) error {
			d := yamlv3.NewDecoder(bytes.NewReader(data))
			d.KnownFields(true)
			return d.Decode(out)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var local compat.Receiver
			err := tc.decode([]byte(input), &local)
			if tc.strict {
				require.Error(t, err)
				for _, field := range []string{"ca", "cert", "key"} {
					require.Equal(t, 2, strings.Count(err.Error(), "field "+field+" not found"))
				}
				require.NotContains(t, err.Error(), "synthetic-")
				return
			}
			require.NoError(t, err)
			settings := materializeWebhookSettings(t, local)
			require.NotContains(t, string(settings), `"ca"`)
			require.NotContains(t, string(settings), `"cert"`)
			require.NotContains(t, string(settings), `"key"`)
			cfg, err := webhook.NewConfig(settings, receiversTesting.DecryptForTesting(nil))
			require.NoError(t, err)
			require.Equal(t, "webhook.example.com", cfg.HTTPConfig.TLSConfig.ServerName)
			require.NotNil(t, cfg.HTTPConfig.OAuth2)
			require.Equal(t, "token.example.com", cfg.HTTPConfig.OAuth2.TLSConfig.ServerName)
			require.Equal(t, commoncfg.Secret("synthetic-client-secret"), cfg.HTTPConfig.OAuth2.ClientSecret)
		})
	}
}

func TestWebhookNotifierFromMinimalTypedLegacyReceiver(t *testing.T) {
	const input = `
name: webhook
webhook_configs:
- url: https://webhook.example.com/
`
	var local compat.Receiver
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&local))

	settings := materializeWebhookSettings(t, local)
	tmpl, err := new(templates.Factory).GetTemplate(templates.MimirKind)
	require.NoError(t, err)
	n, err := webhook.Factory.NewNotifier(settings, receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
		Template: tmpl,
		Logger:   log.NewNopLogger(),
	})
	require.NoError(t, err)
	require.NotNil(t, n)
}

func materializeWebhookSettings(t *testing.T, local compat.Receiver) json.RawMessage {
	t.Helper()
	require.NoError(t, local.Validate())
	postable, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
	require.NoError(t, err)
	loaded, err := notify.PostableAPIReceiverToReceiverConfig(postable)
	require.NoError(t, err)
	require.Len(t, loaded.Integrations, 1)
	return loaded.Integrations[0].Settings
}
