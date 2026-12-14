package compat_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/config"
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
