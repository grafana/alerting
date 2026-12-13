package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/types"
	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"

	alertinghttp "github.com/grafana/alerting/http"
	images2 "github.com/grafana/alerting/images"
	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/templates"
)

func TestNotify(t *testing.T) {
	tmpl := templates.ForTests(t)

	images := images2.NewFakeProvider(2)

	externalURL, err := url.Parse("http://localhost")
	require.NoError(t, err)
	tmpl.ExternalURL = externalURL

	cases := []struct {
		name           string
		settings       Config
		alerts         []*types.Alert
		expURL, expMsg string
		expMsgError    error
		expUsername    string
		expPassword    string
		expHTTPHeader  map[string]string
	}{
		{
			name: "A single alert with image and custom description and details",
			settings: Config{
				Endpoint:       "http://localhost",
				Topic:          "sometopic",
				Description:    "customDescription",
				Details:        "customDetails",
				Username:       "",
				Password:       "",
				APIVersion:     apiVersionV2,
				KafkaClusterID: "",
			},
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1", "__dashboardUid__": "abcd", "__panelId__": "efgh", "__alertImageToken__": "test-image-1"},
					},
				},
			},
			expURL: "http://localhost/topics/sometopic",
			expMsg: `{
				  "records": [
					{
					  "value": {
						"alert_state": "alerting",
						"client": "Grafana",
						"client_url": "http://localhost/alerting/list",
						"contexts": [{"type": "image", "src": "https://www.example.com/test-image-1.jpg"}],
						"description": "customDescription",
						"details": "customDetails",
						"incident_key": "6e3538104c14b583da237e9693b76debbc17f0f8058ef20492e5853096cf8733"
					  }
					}
				  ]
				}`,
			expMsgError: nil,
			expUsername: "",
			expPassword: "",
			expHTTPHeader: map[string]string{
				"Content-Type": "application/vnd.kafka.json.v2+json",
				"Accept":       "application/vnd.kafka.v2+json",
			},
		}, {
			name: "A single alert with image and custom description and details with auth",
			settings: Config{
				Endpoint:       "http://localhost",
				Topic:          "sometopic",
				Description:    "customDescription",
				Details:        "customDetails",
				Username:       "batman",
				Password:       "BruceWayne",
				APIVersion:     apiVersionV2,
				KafkaClusterID: "",
			},
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1", "__dashboardUid__": "abcd", "__panelId__": "efgh", "__alertImageToken__": "test-image-1"},
					},
				},
			},
			expURL: "http://localhost/topics/sometopic",
			expMsg: `{
				  "records": [
					{
					  "value": {
						"alert_state": "alerting",
						"client": "Grafana",
						"client_url": "http://localhost/alerting/list",
						"contexts": [{"type": "image", "src": "https://www.example.com/test-image-1.jpg"}],
						"description": "customDescription",
						"details": "customDetails",
						"incident_key": "6e3538104c14b583da237e9693b76debbc17f0f8058ef20492e5853096cf8733"
					  }
					}
				  ]
				}`,
			expMsgError: nil,
			expUsername: "batman",
			expPassword: "BruceWayne",
			expHTTPHeader: map[string]string{
				"Content-Type": "application/vnd.kafka.json.v2+json",
				"Accept":       "application/vnd.kafka.v2+json",
			},
		}, {
			name: "Multiple alerts with images with default description and details",
			settings: Config{
				Endpoint:       "http://localhost",
				Topic:          "sometopic",
				Description:    templates.DefaultMessageTitleEmbed,
				Details:        templates.DefaultMessageEmbed,
				Username:       "",
				Password:       "",
				APIVersion:     apiVersionV2,
				KafkaClusterID: "",
			},
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1", "__alertImageToken__": "test-image-1"},
					},
				}, {
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val2"},
						Annotations: model.LabelSet{"ann1": "annv2", "__alertImageToken__": "test-image-2"},
					},
				},
			},
			expURL: "http://localhost/topics/sometopic",
			expMsg: `{
				  "records": [
					{
					  "value": {
						"alert_state": "alerting",
						"client": "Grafana",
						"client_url": "http://localhost/alerting/list",
						"contexts": [{"type": "image", "src": "https://www.example.com/test-image-1.jpg"}, {"type": "image", "src": "https://www.example.com/test-image-2.jpg"}],
						"description": "[FIRING:2]  ",
						"details": "**Firing**\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val1\nAnnotations:\n - ann1 = annv1\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval1\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val2\nAnnotations:\n - ann1 = annv2\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval2\n",
						"incident_key": "6e3538104c14b583da237e9693b76debbc17f0f8058ef20492e5853096cf8733"
					  }
					}
				  ]
				}`,
			expMsgError: nil,
		}, {
			name: "API v3 verify URL, description and details",
			settings: Config{
				Endpoint:       "http://localhost:882",
				Topic:          "myTopic",
				Description:    templates.DefaultMessageTitleEmbed,
				Details:        templates.DefaultMessageEmbed,
				Username:       "",
				Password:       "",
				APIVersion:     apiVersionV3,
				KafkaClusterID: "lkc-abcd",
			},
			expURL:      `http://localhost:882/v3/clusters/lkc-abcd/topics/myTopic/records`,
			expMsgError: nil,
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1", "__dashboardUid__": "abcd", "__panelId__": "efgh", "__alertImageToken__": "test-image-1"},
					},
				},
			},
			expMsg: `
			{
				"value": {
					"type": "JSON",
					"data": {
						"alert_state": "alerting",
						"client": "Grafana",
						"client_url": "http://localhost/alerting/list",
						"contexts": [{"type": "image", "src": "https://www.example.com/test-image-1.jpg"}],
						"description":"[FIRING:1]  (val1)",
						"details":"**Firing**\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val1\nAnnotations:\n - ann1 = annv1\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval1\nDashboard: http://localhost/d/abcd\nPanel: http://localhost/d/abcd?viewPanel=efgh\n",
						"incident_key": "6e3538104c14b583da237e9693b76debbc17f0f8058ef20492e5853096cf8733"
					}
				}
			}`,
		}, {
			name: "API v3 verify single alert with image and custom description and details",
			settings: Config{
				Endpoint:       "http://localhost:882",
				Topic:          "myTopic",
				Description:    "customDescription",
				Details:        "customDetails",
				Username:       "",
				Password:       "",
				APIVersion:     apiVersionV3,
				KafkaClusterID: "lkc-abcd",
			},
			expURL:      `http://localhost:882/v3/clusters/lkc-abcd/topics/myTopic/records`,
			expMsgError: nil,
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1", "__dashboardUid__": "abcd", "__panelId__": "efgh", "__alertImageToken__": "test-image-1"},
					},
				},
			},
			expMsg: `
			{
				"value": {
					"type": "JSON",
					"data": {
						"alert_state": "alerting",
						"client": "Grafana",
						"client_url": "http://localhost/alerting/list",
						"contexts": [{"type": "image", "src": "https://www.example.com/test-image-1.jpg"}],
						"description": "customDescription",
						"details": "customDetails",
						"incident_key": "6e3538104c14b583da237e9693b76debbc17f0f8058ef20492e5853096cf8733"
					}
				}
			}`,
		}, {
			name: "API v3 verify single alert with image and custom description and details with Confluent cloud kafka",
			settings: Config{
				Endpoint:       "http://localhost:882/kafka",
				Topic:          "myTopic",
				Description:    "customDescription",
				Details:        "customDetails",
				Username:       "",
				Password:       "",
				APIVersion:     apiVersionV3,
				KafkaClusterID: "lkc-abcd",
			},
			expURL:      `http://localhost:882/kafka/v3/clusters/lkc-abcd/topics/myTopic/records`,
			expMsgError: nil,
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1", "__dashboardUid__": "abcd", "__panelId__": "efgh", "__alertImageToken__": "test-image-1"},
					},
				},
			},
			expMsg: `
			{
				"value": {
					"type": "JSON",
					"data": {
						"alert_state": "alerting",
						"client": "Grafana",
						"client_url": "http://localhost/alerting/list",
						"contexts": [{"type": "image", "src": "https://www.example.com/test-image-1.jpg"}],
						"description": "customDescription",
						"details": "customDetails",
						"incident_key": "6e3538104c14b583da237e9693b76debbc17f0f8058ef20492e5853096cf8733"
					}
				}
			}`,
		}, {
			name: "API v3 multiple alerts with images with default description and details",
			settings: Config{
				Endpoint:       "http://localhost:882",
				Topic:          "myTopic",
				Description:    templates.DefaultMessageTitleEmbed,
				Details:        templates.DefaultMessageEmbed,
				Username:       "",
				Password:       "",
				APIVersion:     apiVersionV3,
				KafkaClusterID: "lkc-abcd",
			},
			expURL:      `http://localhost:882/v3/clusters/lkc-abcd/topics/myTopic/records`,
			expMsgError: nil,
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1", "__alertImageToken__": "test-image-1"},
					},
				}, {
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val2"},
						Annotations: model.LabelSet{"ann1": "annv2", "__alertImageToken__": "test-image-2"},
					},
				},
			},
			expMsg: `
			{
				"value": {
					"type": "JSON",
					"data": {
						"alert_state": "alerting",
						"client": "Grafana",
						"client_url": "http://localhost/alerting/list",
						"contexts": [{"type": "image", "src": "https://www.example.com/test-image-1.jpg"}, {"type": "image", "src": "https://www.example.com/test-image-2.jpg"}],
						"description": "[FIRING:2]  ",
						"details": "**Firing**\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val1\nAnnotations:\n - ann1 = annv1\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval1\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val2\nAnnotations:\n - ann1 = annv2\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval2\n",
						"incident_key": "6e3538104c14b583da237e9693b76debbc17f0f8058ef20492e5853096cf8733"
					}
				}
			}`,
			expHTTPHeader: map[string]string{
				"Content-Type": "application/json",
				"Accept":       "application/json",
			},
		},
		{
			name: "API v3 multiple alerts with images with default description and details and auth",
			settings: Config{
				Endpoint:       "http://localhost:882",
				Topic:          "myTopic",
				Description:    templates.DefaultMessageTitleEmbed,
				Details:        templates.DefaultMessageEmbed,
				Username:       "batman",
				Password:       "BruceWayne",
				APIVersion:     apiVersionV3,
				KafkaClusterID: "lkc-abcd",
			},
			expURL:      `http://localhost:882/v3/clusters/lkc-abcd/topics/myTopic/records`,
			expMsgError: nil,
			expUsername: "batman",
			expPassword: "BruceWayne",
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1", "__alertImageToken__": "test-image-1"},
					},
				}, {
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val2"},
						Annotations: model.LabelSet{"ann1": "annv2", "__alertImageToken__": "test-image-2"},
					},
				},
			},
			expMsg: `
			{
				"value": {
					"type": "JSON",
					"data": {
						"alert_state": "alerting",
						"client": "Grafana",
						"client_url": "http://localhost/alerting/list",
						"contexts": [{"type": "image", "src": "https://www.example.com/test-image-1.jpg"}, {"type": "image", "src": "https://www.example.com/test-image-2.jpg"}],
						"description": "[FIRING:2]  ",
						"details": "**Firing**\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val1\nAnnotations:\n - ann1 = annv1\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval1\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val2\nAnnotations:\n - ann1 = annv2\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval2\n",
						"incident_key": "6e3538104c14b583da237e9693b76debbc17f0f8058ef20492e5853096cf8733"
					}
				}
			}`,
			expHTTPHeader: map[string]string{
				"Content-Type": "application/json",
				"Accept":       "application/json",
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			webhookSender := receivers.MockNotificationService()
			pn := &Notifier{
				Base:     receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
				ns:       webhookSender,
				tmpl:     tmpl,
				settings: c.settings,
				images:   images,
			}

			ctx := notify.WithGroupKey(context.Background(), "alertname")
			ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": ""})

			ok, err := pn.Notify(ctx, c.alerts...)
			if c.expMsgError != nil {
				require.False(t, ok)
				require.Error(t, err)
				require.Equal(t, c.expMsgError.Error(), err.Error())
				return
			}
			require.NoError(t, err)
			require.True(t, ok)

			require.Equal(t, c.expURL, webhookSender.Webhook.URL)
			require.JSONEq(t, c.expMsg, webhookSender.Webhook.Body)
			require.Equal(t, c.expUsername, webhookSender.Webhook.User)
			require.Equal(t, c.expPassword, webhookSender.Webhook.Password)
			if c.expHTTPHeader != nil {
				// As of go 1.12 maps are printed in key-sorted order to ease testing
				// Ref: https://tip.golang.org/doc/go1.12#fmt
				require.Equal(t, fmt.Sprint(c.expHTTPHeader), fmt.Sprint(webhookSender.Webhook.HTTPHeader))
			}
		})
	}
}

func TestNotifyReusesHTTPConnections(t *testing.T) {
	var newConnections atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			newConnections.Add(1)
		}
	}
	server.Start()
	defer server.Close()

	tmpl := templates.ForTests(t)
	externalURL, err := url.Parse("http://localhost")
	require.NoError(t, err)
	tmpl.ExternalURL = externalURL
	images := images2.NewFakeProvider(2)
	sender, err := alertinghttp.NewClient(nil)
	require.NoError(t, err)
	notifier := New(Config{
		Endpoint:   server.URL,
		Topic:      "topic",
		APIVersion: apiVersionV2,
	}, receivers.Metadata{}, tmpl, sender, images, log.NewNopLogger())

	alert := &types.Alert{Alert: model.Alert{Labels: model.LabelSet{"alertname": "test"}}}
	ctx := notify.WithGroupKey(context.Background(), "alertname")
	ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": "test"})
	for range 3 {
		_, err = notifier.Notify(ctx, alert)
		require.NoError(t, err)
	}

	require.EqualValues(t, 1, newConnections.Load(), "Kafka notifications should reuse an idle HTTP connection")
}

func TestNotify_ExtraData(t *testing.T) {
	tmpl := templates.ForTests(t)

	externalURL, err := url.Parse("http://localhost")
	require.NoError(t, err)
	tmpl.ExternalURL = externalURL

	cases := []struct {
		name     string
		settings Config
	}{
		{
			name: "API version v2",
			settings: Config{
				Endpoint:    "http://localhost",
				Topic:       "sometopic",
				Description: `{{ range $i, $a := .Alerts }}Alert {{ $i }}: {{ printf "%s" $a.ExtraData }} {{ end }}`,
				APIVersion:  apiVersionV2,
			},
		},
		{
			name: "API version v3",
			settings: Config{
				Endpoint:       "http://localhost:882",
				Topic:          "myTopic",
				Description:    `{{ range $i, $a := .Alerts }}Alert {{ $i }}: {{ printf "%s" $a.ExtraData }} {{ end }}`,
				APIVersion:     apiVersionV3,
				KafkaClusterID: "lkc-abcd",
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Create test alerts
			alerts := []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations: model.LabelSet{"ann1": "annv1"},
					},
				},
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert2", "lbl1": "val2"},
						Annotations: model.LabelSet{"ann1": "annv2"},
					},
				},
			}

			// Create extra data that will be passed via context
			extraData1 := json.RawMessage(`{"customField": "customValue1", "priority": "high"}`)
			extraData2 := json.RawMessage(`{"customField": "customValue2", "priority": "medium"}`)
			extraDataSlice := []json.RawMessage{extraData1, extraData2}

			webhookSender := receivers.MockNotificationService()

			pn := &Notifier{
				Base:     receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
				ns:       webhookSender,
				tmpl:     tmpl,
				settings: c.settings,
				images:   &images2.UnavailableProvider{},
			}

			// Create context with extra data
			ctx := notify.WithGroupKey(context.Background(), "alertname")
			ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": ""})
			ctx = context.WithValue(ctx, receivers.ExtraDataKey, extraDataSlice)

			// Call Notify
			ok, err := pn.Notify(ctx, alerts...)
			require.NoError(t, err)
			require.True(t, ok)

			// Verify that extra data is present in the request body (description field)
			require.Contains(t, webhookSender.Webhook.Body, "customField")
			require.Contains(t, webhookSender.Webhook.Body, "customValue1")
			require.Contains(t, webhookSender.Webhook.Body, "customValue2")
		})
	}
}

func TestKafkaV3FailureReason(t *testing.T) {
	for _, code := range []int{400, 503} {
		body := []byte(fmt.Sprintf(`{"error_code":%d}`, code))
		err := validateKafkaV3Response(body, http.StatusOK)
		var failure *notify.ErrorWithReason
		require.ErrorAs(t, err, &failure)
		require.Equal(t, notify.GetFailureReasonFromStatusCode(code), failure.Reason)
	}
}
