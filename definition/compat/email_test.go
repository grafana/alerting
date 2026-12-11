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
	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"
	yamlv2 "gopkg.in/yaml.v2"

	"github.com/grafana/alerting/definition/compat"
	"github.com/grafana/alerting/notify"
	"github.com/grafana/alerting/receivers"
	email_v0mimir1 "github.com/grafana/alerting/receivers/email/v0mimir1"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	"github.com/grafana/alerting/templates"
)

const minimalEmailImport = `
route:
  receiver: email
receivers:
  - name: email
    email_configs:
      - to: to@example.com
        from: from@example.com
        smarthost: localhost:587
`

func TestEmailCompatGrafanaImport(t *testing.T) {
	for _, tc := range []struct {
		name       string
		global     string
		receiver   string
		difference string
		threading  string
	}{
		{name: "minimal"},
		{name: "empty threading", receiver: "        threading: {}\n"},
		{name: "null threading", receiver: "        threading: null\n"},
		{name: "explicit false threading", receiver: "        threading: {enabled: false}\n"},
		{name: "disabled threading retains date", receiver: "        threading: {enabled: false, thread_by_date: daily}\n", threading: `{"thread_by_date":"daily"}`},
		{name: "explicit empty global", global: "  smtp_tls_config: {}\n"},
		{name: "nil effective TLS", global: "  smtp_tls_config: null\n", difference: ".TLSConfig"},
		{name: "nil receiver and effective TLS", global: "  smtp_tls_config: null\n", receiver: "        tls_config: null\n", difference: ".TLSConfig"},
		{name: "explicit empty receiver and nil global", global: "  smtp_tls_config: null\n", receiver: "        tls_config: {}\n"},
		{name: "explicit empty receiver overrides global", global: "  smtp_tls_config: {server_name: smtp.example.com}\n", receiver: "        tls_config: {}\n"},
		{name: "receiver inherits populated global", global: "  smtp_tls_config: {server_name: smtp.example.com}\n  smtp_force_implicit_tls: true\n", receiver: "        tls_config: null\n"},
		{name: "receiver overrides implicit TLS and TLS config", global: "  smtp_tls_config: {server_name: smtp.example.com}\n  smtp_force_implicit_tls: true\n", receiver: "        tls_config: {server_name: relay.example.com, min_version: TLS12, max_version: TLS13}\n        force_implicit_tls: false\n        threading: {enabled: true, thread_by_date: daily}\n", threading: `{"enabled":true,"thread_by_date":"daily"}`},
		{name: "receiver password file", receiver: "        auth_password_file: unused.txt\n", difference: ".AuthPasswordFile"},
		{name: "global secret file inherited despite inline secret", global: "  smtp_auth_secret_file: unused.txt\n", receiver: "        auth_secret: 'inline synthetic secret'\n", difference: ".AuthSecretFile"},
		{name: "global password file not inherited over inline password", global: "  smtp_auth_password_file: unused.txt\n", receiver: "        auth_password: 'inline synthetic password'\n"},
		{name: "global password file inherited", global: "  smtp_auth_password_file: unused.txt\n", difference: ".AuthPasswordFile"},
		{name: "receiver secret file", receiver: "        auth_secret_file: unused.txt\n", difference: ".AuthSecretFile"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := minimalEmailImport + tc.receiver
			if tc.global != "" {
				input = "global:\n" + tc.global + input
			}
			original := parseEmailImport(t, input)
			local := compat.UpstreamReceiverToDefinitionReceiver(original)
			roundTripped := compat.DefinitionReceiverToUpstreamReceiver(local)
			// Use the same comparison options as Grafana's strict import.
			options := cmp.Options{cmp.Exporter(func(reflect.Type) bool { return true }), cmpopts.EquateEmpty()}
			if tc.difference != "" {
				require.Contains(t, cmp.Diff(original.EmailConfigs[0], roundTripped.EmailConfigs[0], options), strings.TrimPrefix(tc.difference, "."))
				if tc.difference == ".TLSConfig" {
					require.Nil(t, original.EmailConfigs[0].TLSConfig)
					require.NotNil(t, roundTripped.EmailConfigs[0].TLSConfig)
					require.Zero(t, *roundTripped.EmailConfigs[0].TLSConfig)
				}
				return
			}
			require.Empty(t, cmp.Diff(original, roundTripped, options))
			require.NoError(t, local.Validate())
			converted, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
			require.NoError(t, err)
			require.Len(t, converted.GrafanaManagedReceivers, 1)
			integration := converted.GrafanaManagedReceivers[0]
			require.Equal(t, "email", integration.Type)
			require.Equal(t, string(email_v0mimir1.Version), integration.Version)
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(integration.Settings, &fields))
			if tc.threading == "" {
				require.Nil(t, local.EmailConfigs[0].Threading)
				require.NotContains(t, fields, "threading")
			} else {
				require.JSONEq(t, tc.threading, string(fields["threading"]))
			}
			loaded, err := email_v0mimir1.NewConfig(json.RawMessage(integration.Settings), receiversTesting.DecryptForTesting(nil))
			require.NoError(t, err)
			require.Equal(t, *local.EmailConfigs[0], loaded)
			n, err := email_v0mimir1.Factory.NewNotifier(json.RawMessage(integration.Settings), receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
				Template: templates.ForTests(t), Logger: log.NewNopLogger(),
			})
			require.NoError(t, err)
			require.False(t, n.SendResolved())
		})
	}
}

func TestEmailMinimalLegacySettingsBoundary(t *testing.T) {
	const yamlInput = `
name: email
email_configs:
  - to: to@example.com
    from: from@example.com
    smarthost: localhost:587
`
	const jsonInput = `{"name":"email","email_configs":[{"to":"to@example.com","from":"from@example.com","smarthost":"localhost:587"}]}`
	for _, tc := range []struct {
		name, input string
		decode      func([]byte, any) error
	}{
		{name: "YAML v2", input: yamlInput, decode: yamlv2.UnmarshalStrict},
		{name: "YAML v3", input: yamlInput, decode: yamlv3.Unmarshal},
		{name: "JSON", input: jsonInput, decode: json.Unmarshal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var legacy compat.Receiver
			require.NoError(t, tc.decode([]byte(tc.input), &legacy))
			require.NoError(t, legacy.Validate())
			converted, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(legacy)
			require.NoError(t, err)
			require.Len(t, converted.GrafanaManagedReceivers, 1)
			integration := converted.GrafanaManagedReceivers[0]
			require.Equal(t, string(email_v0mimir1.Type), integration.Type)
			require.Equal(t, string(email_v0mimir1.Version), integration.Version)
			factory, ok := notify.GetFactoryForIntegrationVersion(email_v0mimir1.Type, email_v0mimir1.Version)
			require.True(t, ok)
			n, err := factory.NewNotifier(json.RawMessage(integration.Settings), receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
				Template: templates.ForTests(t), Logger: log.NewNopLogger(),
			})
			require.NoError(t, err)
			require.False(t, n.SendResolved())
		})
	}
}

func TestEmailCompatPreservesInlineCredentials(t *testing.T) {
	const input = `global:
  smtp_from: from@example.com
  smtp_smarthost: localhost:587
  smtp_hello: relay.example.com
  smtp_auth_username: smtp-user
  smtp_auth_password: ' global password '
  smtp_auth_secret: ' global secret '
  smtp_auth_identity: smtp-identity
  smtp_require_tls: false
  smtp_tls_config: {ca: test-ca, cert: test-cert, key: ' global key '}
route:
  receiver: email
receivers:
  - name: email
    email_configs:
      - to: to@example.com
      - to: to@example.com
        auth_password: ' receiver password '
        auth_secret: ' receiver secret '
`
	original := parseEmailImport(t, input)
	local := compat.UpstreamReceiverToDefinitionReceiver(original)
	require.NoError(t, local.Validate())
	require.Equal(t, original, compat.DefinitionReceiverToUpstreamReceiver(local))
	converted, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
	require.NoError(t, err)
	require.Len(t, converted.GrafanaManagedReceivers, 2)
	for i, integration := range converted.GrafanaManagedReceivers {
		loaded, err := email_v0mimir1.NewConfig(json.RawMessage(integration.Settings), receiversTesting.DecryptForTesting(nil))
		require.NoError(t, err)
		require.Equal(t, *local.EmailConfigs[i], loaded)
		require.Equal(t, " global key ", string(loaded.TLSConfig.Key))
		if i == 0 {
			require.Equal(t, " global password ", string(loaded.AuthPassword))
			require.Equal(t, " global secret ", string(loaded.AuthSecret))
		} else {
			require.Equal(t, " receiver password ", string(loaded.AuthPassword))
			require.Equal(t, " receiver secret ", string(loaded.AuthSecret))
		}
	}
}

func TestEmailCompatImportRejectsInvalidEmailConfig(t *testing.T) {
	for _, tc := range []struct {
		field, wantError string
	}{
		{field: "tls_config: bad", wantError: "cannot unmarshal"},
		{field: "force_implicit_tls: bad", wantError: "cannot unmarshal"},
		{field: "threading: {enabled: true}", wantError: "threading.thread_by_date must be either 'none' or 'daily'"},
	} {
		t.Run(tc.field, func(t *testing.T) {
			var parsed config.Config
			decoder := yamlv3.NewDecoder(strings.NewReader(minimalEmailImport + "        " + tc.field + "\n"))
			decoder.KnownFields(true)
			require.ErrorContains(t, decoder.Decode(&parsed), tc.wantError)
		})
	}
	var parsed config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(`route: {receiver: email}
receivers:
  - name: email
    email_configs: [null]
`))
	decoder.KnownFields(true)
	require.ErrorContains(t, decoder.Decode(&parsed), "missing email config")
}

func parseEmailImport(t *testing.T, input string) config.Receiver {
	t.Helper()
	var parsed config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&parsed))
	require.Len(t, parsed.Receivers, 1)
	require.NotEmpty(t, parsed.Receivers[0].EmailConfigs)
	return parsed.Receivers[0]
}
