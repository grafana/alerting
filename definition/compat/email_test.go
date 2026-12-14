package compat_test

import (
	"encoding/json"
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
	email_v0mimir1 "github.com/grafana/alerting/receivers/email/v0mimir1"
	"github.com/grafana/alerting/receivers/schema"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	"github.com/grafana/alerting/templates"
)

func TestEmailIPv6SmarthostImport(t *testing.T) {
	const input = `
global:
  smtp_smarthost: '[2001:db8::1]:587'
  smtp_from: from@example.com
route:
  receiver: email
receivers:
- name: email
  email_configs:
  - to: to@example.com
`
	var upstream config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&upstream))
	require.Len(t, upstream.Receivers, 1)
	original := upstream.Receivers[0]
	local := compat.UpstreamReceiverToDefinitionReceiver(original)
	require.Equal(t, original, compat.DefinitionReceiverToUpstreamReceiver(local))
	requireEmailIPv6SettingsReload(t, local)
}

func TestEmailTLSImportRoundTrip(t *testing.T) {
	const input = `
route:
  receiver: email
receivers:
- name: email
  email_configs:
  - to: to@example.com
    from: from@example.com
    smarthost: smtp.example.com:587
`
	const options = `    tls_config:
      server_name: smtp.example.com
      insecure_skip_verify: true
      min_version: TLS12
      max_version: TLS13
`
	for _, tc := range []struct {
		name, tlsYAML   string
		unrepresentable func(c *commoncfg.TLSConfig)
	}{
		{name: "omitted"},
		{name: "null", tlsYAML: "    tls_config: null\n"},
		{name: "empty", tlsYAML: "    tls_config: {}\n"},
		{name: "supported options", tlsYAML: options},
		{name: "empty inline fields", tlsYAML: options + "      ca: ''\n      cert: null\n      key: ''\n"},
		{
			name: "inline CA", tlsYAML: options + "      ca: ' '\n",
			unrepresentable: func(c *commoncfg.TLSConfig) { c.CA = " " },
		},
		{
			name: "inline certificate and key", tlsYAML: options + "      cert: synthetic-cert\n      key: synthetic-key\n",
			unrepresentable: func(c *commoncfg.TLSConfig) { c.Cert, c.Key = "synthetic-cert", "synthetic-key" },
		},
		{
			name: "file-backed TLS", tlsYAML: options + "      ca_file: ca.pem\n      cert_file: client.pem\n      key_file: client.key\n",
			unrepresentable: func(c *commoncfg.TLSConfig) { c.CAFile, c.CertFile, c.KeyFile = "ca.pem", "client.pem", "client.key" },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Grafana checks the receiver round trip after either strict or lenient parsing.
			for _, strict := range []bool{true, false} {
				decoder := yamlv3.NewDecoder(strings.NewReader(input + tc.tlsYAML))
				decoder.KnownFields(strict)
				var upstream config.Config
				require.NoError(t, decoder.Decode(&upstream))
				require.Len(t, upstream.Receivers, 1)
				original := upstream.Receivers[0]
				require.Len(t, original.EmailConfigs, 1)
				local := compat.UpstreamReceiverToDefinitionReceiver(original)
				back := compat.DefinitionReceiverToUpstreamReceiver(local)
				require.Len(t, back.EmailConfigs, 1)
				cmpOptions := []cmp.Option{cmp.Exporter(func(reflect.Type) bool { return true }), cmpopts.EquateEmpty()}
				require.Equal(t, tc.unrepresentable == nil, cmp.Equal(original, back, cmpOptions...))
				if tc.unrepresentable != nil {
					tc.unrepresentable(&back.EmailConfigs[0].TLSConfig)
					require.True(t, cmp.Equal(original, back, cmpOptions...), "only unsupported TLS options differ")
				}
			}
		})
	}
}

func TestEmailTLSInTypedLegacySettings(t *testing.T) {
	const jsonInput = `{"name":"email","email_configs":[{"to":"to@example.com","from":"from@example.com","smarthost":"smtp.example.com:587","tls_config":{"ca":"synthetic-ca","cert":"synthetic-cert","key":"synthetic-key","server_name":"smtp.example.com"}}]}`
	const yamlInput = `
name: email
email_configs:
- to: to@example.com
  from: from@example.com
  smarthost: smtp.example.com:587
  tls_config:
    ca: synthetic-ca
    cert: synthetic-cert
    key: synthetic-key
    server_name: smtp.example.com
`
	for _, tc := range []struct {
		name, input string
		decode      func([]byte, any) error
		strict      bool
	}{
		{name: "JSON", input: jsonInput, decode: json.Unmarshal},
		{name: "lenient YAML", input: yamlInput, decode: yaml.Unmarshal},
		{name: "strict YAML", input: yamlInput, decode: yaml.UnmarshalStrict, strict: true},
		{name: "strict YAML v3", input: yamlInput, strict: true, decode: func(data []byte, out any) error {
			decoder := yamlv3.NewDecoder(strings.NewReader(string(data)))
			decoder.KnownFields(true)
			return decoder.Decode(out)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var local compat.Receiver
			err := tc.decode([]byte(tc.input), &local)
			if tc.strict {
				for _, name := range []string{"ca", "cert", "key"} {
					require.ErrorContains(t, err, "field "+name+" not found")
				}
				require.NotContains(t, err.Error(), "synthetic-")
				return
			}
			require.NoError(t, err)
			require.NoError(t, local.Validate())
			postable, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
			require.NoError(t, err)
			require.Len(t, postable.GrafanaManagedReceivers, 1)
			var settings map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(postable.GrafanaManagedReceivers[0].Settings, &settings))
			require.JSONEq(t, `{"server_name":"smtp.example.com","insecure_skip_verify":false}`, string(settings["tls_config"]))
		})
	}
}

func TestEmailIPv6SmarthostLegacySettings(t *testing.T) {
	const jsonInput = `{"name":"email","email_configs":[{"to":"to@example.com","from":"from@example.com","smarthost":"[2001:db8::1]:587"}]}`
	const yamlInput = `
name: email
email_configs:
- to: to@example.com
  from: from@example.com
  smarthost: '[2001:db8::1]:587'
`
	for _, tc := range []struct {
		name      string
		input     string
		unmarshal func([]byte, any) error
	}{
		{"JSON", jsonInput, json.Unmarshal},
		{"YAML v2", yamlInput, yaml.UnmarshalStrict},
		{"YAML v3", yamlInput, func(data []byte, out any) error {
			decoder := yamlv3.NewDecoder(strings.NewReader(string(data)))
			decoder.KnownFields(true)
			return decoder.Decode(out)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var local compat.Receiver
			require.NoError(t, tc.unmarshal([]byte(tc.input), &local))
			requireEmailIPv6SettingsReload(t, local)
		})
	}
}

func TestEmailReceiverValidateReportsMissingEntry(t *testing.T) {
	receiver := compat.Receiver{
		Name: "email",
		EmailConfigs: []*email_v0mimir1.Config{
			nil,
			{From: "from@example.com"},
		},
	}

	err := receiver.Validate()
	require.ErrorContains(t, err, "email [0]: missing config")
	require.ErrorContains(t, err, "email [1]: missing to address in email config")
}

func requireEmailIPv6SettingsReload(t *testing.T, receiver compat.Receiver) {
	t.Helper()
	require.NoError(t, receiver.Validate())
	postable, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(receiver)
	require.NoError(t, err)
	loaded, err := notify.PostableAPIReceiverToReceiverConfig(postable)
	require.NoError(t, err)
	require.Len(t, loaded.Integrations, 1)
	integration := loaded.Integrations[0]
	require.Equal(t, schema.EmailType, integration.Type)
	require.Equal(t, schema.V0mimir1, integration.Version)
	var settings map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(integration.Settings, &settings))
	require.JSONEq(t, `"[2001:db8::1]:587"`, string(settings["smarthost"]))

	factory, ok := notify.GetFactoryForIntegrationVersion(integration.Type, integration.Version)
	require.True(t, ok)
	tmpl, err := new(templates.Factory).GetTemplate(templates.MimirKind)
	require.NoError(t, err)
	n, err := factory.NewNotifier(integration.Settings, receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
		Template: tmpl,
		Logger:   log.NewNopLogger(),
	})
	require.NoError(t, err)
	require.NotNil(t, n)
}
