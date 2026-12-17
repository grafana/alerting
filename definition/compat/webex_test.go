package compat_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/config"
	"github.com/prometheus/alertmanager/notify/test"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/grafana/alerting/definition/compat"
	"github.com/grafana/alerting/notify"
	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/receivers/schema"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	"github.com/grafana/alerting/templates"
)

func TestWebexCompatGrafanaImport(t *testing.T) {
	const input = `
route:
  receiver: webex
receivers:
- name: webex
  webex_configs:
  - room_id: '{{.GroupLabels.webex_room_id}}'
    http_config:
      authorization:
        credentials: test-token
`
	var upstream config.Config
	decoder := yaml.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&upstream))
	require.Len(t, upstream.Receivers, 1)
	original := upstream.Receivers[0]
	local := compat.UpstreamReceiverToDefinitionReceiver(original)
	require.Equal(t, original, compat.DefinitionReceiverToUpstreamReceiver(local))

	converted, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
	require.NoError(t, err)
	require.Len(t, converted.GrafanaManagedReceivers, 1)
	integration := converted.GrafanaManagedReceivers[0]
	factory, ok := notify.GetFactoryForIntegrationVersion(schema.IntegrationType(integration.Type), schema.Version(integration.Version))
	require.True(t, ok)
	_, err = factory.NewNotifier(json.RawMessage(integration.Settings), receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
		Template: &templates.Template{Template: test.CreateTmpl(t)},
		Logger:   log.NewNopLogger(),
	})
	require.NoError(t, err)
}
