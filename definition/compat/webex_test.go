package compat_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/config"
	amnotify "github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/notify/test"
	"github.com/prometheus/common/model"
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
	t.Run("minimal YAML uses default API URL", func(t *testing.T) {
		importWebexNotifier(t, "", "https://webexapis.com/v1/messages")
	})

	t.Run("inherited API URL receives rendered room ID", func(t *testing.T) {
		type request struct {
			auth string
			body struct {
				RoomID string `json:"roomId"`
			}
			err error
		}
		requests := make(chan request, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got := request{auth: r.Header.Get("Authorization")}
			got.err = json.NewDecoder(r.Body).Decode(&got.body)
			requests <- got
		}))
		t.Cleanup(srv.Close)
		n := importWebexNotifier(t, "global:\n  webex_api_url: "+srv.URL+"\n", srv.URL)

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		ctx = amnotify.WithGroupKey(ctx, "test")
		ctx = amnotify.WithGroupLabels(ctx, model.LabelSet{"webex_room_id": "group-label-room-id"})
		retry, err := n.Notify(ctx)
		require.NoError(t, err)
		require.False(t, retry)
		select {
		case got := <-requests:
			require.NoError(t, got.err)
			require.Equal(t, "Bearer test-token", got.auth)
			require.Equal(t, "group-label-room-id", got.body.RoomID)
		default:
			t.Fatal("expected a Webex request")
		}
	})
}

func importWebexNotifier(t *testing.T, globals, wantURL string) receivers.NotificationChannel {
	t.Helper()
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
	decoder := yaml.NewDecoder(strings.NewReader(globals + input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&upstream))
	require.Len(t, upstream.Receivers, 1)
	original := upstream.Receivers[0]
	require.Len(t, original.WebexConfigs, 1)
	rc := original.WebexConfigs[0]
	require.Equal(t, "{{.GroupLabels.webex_room_id}}", rc.RoomID)
	require.Equal(t, wantURL, rc.APIURL.String())
	require.Equal(t, `{{ template "webex.default.message" . }}`, rc.Message)
	require.True(t, rc.VSendResolved)
	require.Equal(t, "Bearer", rc.HTTPConfig.Authorization.Type)
	require.Equal(t, "test-token", string(rc.HTTPConfig.Authorization.Credentials))

	local := compat.UpstreamReceiverToDefinitionReceiver(original)
	require.NoError(t, local.Validate())
	require.Equal(t, original, compat.DefinitionReceiverToUpstreamReceiver(local))

	converted, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
	require.NoError(t, err)
	require.Len(t, converted.GrafanaManagedReceivers, 1)
	integration := converted.GrafanaManagedReceivers[0]
	require.Equal(t, "webex", integration.Type)
	require.Equal(t, string(schema.V0mimir1), integration.Version)
	var stored map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(integration.Settings, &stored))
	require.JSONEq(t, `"{{.GroupLabels.webex_room_id}}"`, string(stored["room_id"]))

	factory, ok := notify.GetFactoryForIntegrationVersion(schema.IntegrationType(integration.Type), schema.Version(integration.Version))
	require.True(t, ok)
	n, err := factory.NewNotifier(json.RawMessage(integration.Settings), receiversTesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
		Template: &templates.Template{Template: test.CreateTmpl(t)},
		Logger:   log.NewNopLogger(),
	})
	require.NoError(t, err)
	require.True(t, n.SendResolved())
	return n
}
