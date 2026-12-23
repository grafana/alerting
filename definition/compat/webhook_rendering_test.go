package compat_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/config"
	amnotify "github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/notify/test"
	"github.com/prometheus/alertmanager/notify/webhook"
	"github.com/prometheus/alertmanager/types"
	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"

	"github.com/grafana/alerting/definition/compat"
	"github.com/grafana/alerting/notify"
	"github.com/grafana/alerting/receivers"
	receiverstesting "github.com/grafana/alerting/receivers/testing"
	webhookv0 "github.com/grafana/alerting/receivers/webhook/v0mimir1"
	"github.com/grafana/alerting/templates"
)

// TestWebhookPayloadRenderingParity compares deliveries from the fork config
// with deliveries after Grafana's legacy conversion and JSON settings reload.
func TestWebhookPayloadRenderingParity(t *testing.T) {
	const defaultBody = `{"receiver":"ops","status":"firing","alerts":[{"status":"firing","labels":{"alertname":"DiskFull"},` +
		`"annotations":{},"startsAt":"2025-01-01T00:00:00Z","endsAt":"0001-01-01T00:00:00Z","generatorURL":"","fingerprint":"744e61ca074bea90"}],` +
		`"notification_reason":"unknown","groupLabels":{"alertname":"DiskFull"},"commonLabels":{"alertname":"DiskFull"},` +
		`"commonAnnotations":{},"routeLabels":{},"externalURL":"http://am","version":"4","groupKey":"disk","truncatedAlerts":0}`
	labels := model.LabelSet{"alertname": "DiskFull"}
	alerts := []*types.Alert{{Alert: model.Alert{Labels: labels, StartsAt: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}}}

	for _, tc := range []struct {
		name, yaml, want, wantLegacy, wantErr string
	}{
		{name: "plain message", yaml: `payload: Disk space is low`, want: `"Disk space is low"`},
		{name: "templated message", yaml: `payload: '{{ .CommonLabels.alertname }} is {{ .Status }}'`, want: `"DiskFull is firing"`},
		{name: "quoted YAML scalars render as bool and number", yaml: `payload: ['true', '42']`, want: `[true,42]`},
		{
			name: "root toJson keeps YAML-like strings",
			yaml: `payload: '{{ toJson (dict "alert" .CommonLabels.alertname "details" (list "true" "42" "disk: low" "{{ .Status }}")) }}'`,
			want: `{"alert":"DiskFull","details":["true","42","disk: low","{{ .Status }}"]}`,
		},
		{name: "omitted payload sends default message", want: defaultBody},
		{name: "quoted empty payload sends null", yaml: `payload: ""`, want: `null`},
		{
			name: "nested templated key and array preserve large integers",
			yaml: `payload: {'{{ .CommonLabels.alertname }}': ['{{ .Status }}', {tickets: [9007199254740993, 18446744073709551615], note: null}]}`,
			want: `{"DiskFull":["firing",{"note":null,"tickets":[9007199254740993,18446744073709551615]}]}`,
		},
		// Legacy settings write -0 as YAML text, which reloads as integer zero.
		{name: "signed zero changes after legacy reload", yaml: `payload: -0.0`, want: `-0`, wantLegacy: `0`},
		{name: "malformed template does not send", yaml: `payload: '{{ .Status'`, wantErr: "unclosed action"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type post struct{ method, path, body string }
			var mu sync.Mutex
			var posts []post
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				mu.Lock()
				posts = append(posts, post{r.Method, r.URL.Path, string(body)})
				mu.Unlock()
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(server.Close)

			input := "route: {receiver: ops}\nreceivers:\n- name: ops\n  webhook_configs:\n  - url: " + server.URL + "/hook\n"
			if tc.yaml != "" {
				input += "    " + tc.yaml + "\n"
			}
			// Match Grafana's strict parser on the fork config types.
			var upstream config.Config
			decoder := yaml.NewDecoder(strings.NewReader(input))
			decoder.KnownFields(true)
			require.NoError(t, decoder.Decode(&upstream))
			require.Len(t, upstream.Receivers, 1)
			original := upstream.Receivers[0]
			require.Len(t, original.WebhookConfigs, 1)

			tmpl := test.CreateTmpl(t)
			fork, err := webhook.New(original.WebhookConfigs[0], tmpl, slog.New(slog.DiscardHandler))
			require.NoError(t, err)
			postable, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(compat.UpstreamReceiverToDefinitionReceiver(original))
			require.NoError(t, err)
			require.Len(t, postable.GrafanaManagedReceivers, 1)
			legacy, err := webhookv0.Factory.NewNotifier(json.RawMessage(postable.GrafanaManagedReceivers[0].Settings),
				receiverstesting.DecryptForTesting(nil), receivers.Metadata{}, receivers.NotifierOpts{
					Template: &templates.Template{Template: tmpl}, Logger: log.NewNopLogger(),
				})
			require.NoError(t, err)

			wantLegacy := tc.want
			if tc.wantLegacy != "" {
				wantLegacy = tc.wantLegacy
			}
			for _, impl := range []struct {
				name     string
				notifier amnotify.Notifier
				want     string
			}{
				{"fork", fork, tc.want},
				{"legacy v0", legacy, wantLegacy},
			} {
				t.Run(impl.name, func(t *testing.T) {
					ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
					defer cancel()
					ctx = amnotify.WithReceiverName(ctx, "ops")
					ctx = amnotify.WithGroupKey(ctx, "disk")
					ctx = amnotify.WithGroupLabels(ctx, labels)
					retry, err := impl.notifier.Notify(ctx, alerts...)
					mu.Lock()
					sent := posts
					posts = nil
					mu.Unlock()
					require.False(t, retry)
					if tc.wantErr != "" {
						require.ErrorContains(t, err, "failed to render custom payload")
						require.ErrorContains(t, err, tc.wantErr)
						require.Empty(t, sent)
						t.Logf("no POST: %v", err)
						return
					}
					require.NoError(t, err)
					require.Equal(t, []post{{http.MethodPost, "/hook", impl.want + "\n"}}, sent)
					t.Logf("POST body: %s", strings.TrimSuffix(sent[0].body, "\n"))
				})
			}
		})
	}
}
