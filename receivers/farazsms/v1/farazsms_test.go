package v1

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"testing"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/types"
	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"

	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/templates"
)

type failingWebhookSender struct {
	err error
}

func (f failingWebhookSender) SendWebhook(_ context.Context, _ log.Logger, _ *receivers.SendWebhookSettings) error {
	return f.err
}

func TestNotify(t *testing.T) {
	tmpl := templates.ForTests(t)
	externalURL, err := url.Parse("http://localhost")
	require.NoError(t, err)
	tmpl.ExternalURL = externalURL

	t.Run("sends alert with custom title and message", func(t *testing.T) {
		webhookSender := receivers.MockNotificationService()
		cfg := Config{
			APIKey:       "secret-api-key",
			LineNumber:   "+983000505",
			Recipients:   "+989120000001, +989120000002",
			NumberFormat: "english",
			Title:        "Alert {{ .Alerts.Firing | len }}",
			Message:      "High CPU on web-01",
		}
		alerts := []*types.Alert{
			{
				Alert: model.Alert{
					Labels: model.LabelSet{"alertname": "HighCPU", "instance": "web-01"},
				},
			},
		}

		n := New(cfg, receivers.Metadata{Name: "farazsms-test"}, tmpl, webhookSender, log.NewNopLogger())
		ctx := notify.WithGroupKey(context.Background(), "group-1")
		ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": "HighCPU"})

		ok, err := n.Notify(ctx, alerts...)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, APIURL, webhookSender.Webhook.URL)
		require.Equal(t, "POST", webhookSender.Webhook.HTTPMethod)
		require.Equal(t, "application/json", webhookSender.Webhook.HTTPHeader["Content-Type"])
		require.Equal(t, "secret-api-key", webhookSender.Webhook.HTTPHeader["Api-Key"])

		var got smsPayload
		require.NoError(t, json.Unmarshal([]byte(webhookSender.Webhook.Body), &got))
		require.Equal(t, "+983000505", got.LineNumber)
		require.Equal(t, []string{"+989120000001", "+989120000002"}, got.Recipients)
		require.Equal(t, "english", got.NumberFormat)
		require.Equal(t, "Alert 1\nHigh CPU on web-01", got.Text)
	})

	t.Run("propagates webhook delivery error", func(t *testing.T) {
		wantErr := errors.New("upstream 500")
		cfg := Config{
			APIKey:       "secret-api-key",
			LineNumber:   "+983000505",
			Recipients:   "+989120000001",
			NumberFormat: "persian",
			Title:        "Down",
			Message:      "Service unreachable",
		}
		alerts := []*types.Alert{
			{
				Alert: model.Alert{
					Labels: model.LabelSet{"alertname": "ServiceDown"},
				},
			},
		}

		n := New(cfg, receivers.Metadata{Name: "farazsms-test"}, tmpl, failingWebhookSender{err: wantErr}, log.NewNopLogger())
		ctx := notify.WithGroupKey(context.Background(), "group-1")
		ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": "ServiceDown"})

		ok, err := n.Notify(ctx, alerts...)
		require.ErrorIs(t, err, wantErr)
		require.False(t, ok)
	})
}
