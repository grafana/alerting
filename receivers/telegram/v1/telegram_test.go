package v1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/types"
	"github.com/prometheus/common/model"

	"github.com/go-kit/log"

	"github.com/grafana/alerting/images"
	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/templates"
)

func TestNotify(t *testing.T) {
	tmpl := templates.ForTests(t)
	provider := images.NewFakeProviderWithFile(t, 2)
	externalURL, err := url.Parse("http://localhost")
	require.NoError(t, err)
	tmpl.ExternalURL = externalURL
	image1Name := "test-image-1.jpg"
	image2Name := "test-image-2.jpg"

	cases := []struct {
		name        string
		settings    Config
		alerts      []*types.Alert
		expMsg      []map[string]string
		expMsgError error
		expImages   int
	}{
		{
			name: "A single alert with default template",
			settings: Config{
				BotToken:              "abcdefgh0123456789",
				ChatID:                "someid",
				MessageThreadID:       "threadid",
				Message:               templates.DefaultMessageEmbed,
				ParseMode:             "Markdown",
				DisableWebPagePreview: true,
				ProtectContent:        true,
				DisableNotifications:  true,
			},
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:       model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations:  model.LabelSet{"ann1": "annv1", "__dashboardUid__": "abcd", "__panelId__": "efgh", "__alertImageToken__": "test-image-1"},
						GeneratorURL: "a URL",
					},
				},
			},
			expMsg: []map[string]string{{
				"chat_id":                  "someid",
				"message_thread_id":        "threadid",
				"parse_mode":               "Markdown",
				"text":                     "**Firing**\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val1\nAnnotations:\n - ann1 = annv1\nSource: a URL\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval1\nDashboard: http://localhost/d/abcd\nPanel: http://localhost/d/abcd?viewPanel=efgh\n",
				"disable_web_page_preview": "true",
				"protect_content":          "true",
				"disable_notification":     "true",
			}, {
				"chat_id":              "someid",
				"message_thread_id":    "threadid",
				"disable_notification": "true",
				"photo":                image1Name,
			}},
			expMsgError: nil,
		}, {
			name: "Multiple alerts with same name and custom template",
			settings: Config{
				BotToken:  "abcdefgh0123456789",
				ChatID:    "someid",
				Message:   "__Custom Firing__\n{{len .Alerts.Firing}} Firing\n{{ template \"__text_alert_list\" .Alerts.Firing }}",
				ParseMode: DefaultTelegramParseMode,
			},
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:       model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations:  model.LabelSet{"ann1": "annv1", "__alertImageToken__": "test-image-1"},
						GeneratorURL: "a URL",
					},
				}, {
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1", "lbl1": "val2"},
						Annotations: model.LabelSet{"ann1": "annv2", "__alertImageToken__": "test-image-1"},
					},
				},
			},
			expMsg: []map[string]string{{
				"chat_id":    "someid",
				"parse_mode": "HTML",
				"text":       "__Custom Firing__\n2 Firing\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val1\nAnnotations:\n - ann1 = annv1\nSource: a URL\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval1\n\nValue: [no value]\nLabels:\n - alertname = alert1\n - lbl1 = val2\nAnnotations:\n - ann1 = annv2\nSilence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval2\n",
			}, {
				"chat_id": "someid",
				"photo":   image1Name,
			}},
			expMsgError: nil,
			expImages:   2,
		}, {
			name: "Multiple alerts with different name",
			settings: Config{
				BotToken:  "abcdefgh0123456789",
				ChatID:    "someid",
				Message:   templates.DefaultMessageEmbed,
				ParseMode: DefaultTelegramParseMode,
			},
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:       model.LabelSet{"alertname": "alert1", "lbl1": "val1"},
						Annotations:  model.LabelSet{"ann1": "annv1", "__alertImageToken__": "test-image-1"},
						GeneratorURL: "a URL",
					},
				}, {
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert2", "lbl1": "val2"},
						Annotations: model.LabelSet{"ann1": "annv2", "__alertImageToken__": "test-image-2"},
					},
				},
			},
			expMsg: []map[string]string{{
				"chat_id":    "someid",
				"parse_mode": "HTML",
				"text": `**Firing**

Value: [no value]
Labels:
 - alertname = alert1
 - lbl1 = val1
Annotations:
 - ann1 = annv1
Source: a URL
Silence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert1&matcher=lbl1%3Dval1

Value: [no value]
Labels:
 - alertname = alert2
 - lbl1 = val2
Annotations:
 - ann1 = annv2
Silence: http://localhost/alerting/silence/new?alertmanager=grafana&matcher=alertname%3Dalert2&matcher=lbl1%3Dval2
`,
			}, {
				"chat_id": "someid",
				"photo":   image1Name,
			}, {
				"chat_id": "someid",
				"photo":   image2Name,
			}},
			expMsgError: nil,
			expImages:   2,
		}, {
			name: "Truncate long message",
			settings: Config{
				BotToken:  "abcdefgh0123456789",
				ChatID:    "someid",
				Message:   "{{ .CommonLabels.alertname }}",
				ParseMode: DefaultTelegramParseMode,
			},
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels: model.LabelSet{"alertname": model.LabelValue(strings.Repeat("1", 4097))},
					},
				},
			},
			expMsg: []map[string]string{{
				"chat_id":    "someid",
				"parse_mode": "HTML",
				"text":       strings.Repeat("1", 4096-1) + "…",
			}},
			expMsgError: nil,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			notificationService := receivers.MockNotificationService()

			n := &Notifier{
				Base:     receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
				ns:       notificationService,
				tmpl:     tmpl,
				settings: c.settings,
				images:   provider,
			}

			ctx := notify.WithGroupKey(context.Background(), "alertname")
			ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": ""})
			recoverableErr, err := n.Notify(ctx, c.alerts...)
			if c.expMsgError != nil {
				assert.False(t, recoverableErr)
				require.Error(t, err)
				require.Equal(t, c.expMsgError.Error(), err.Error())
				return
			}
			require.NoError(t, err)

			require.NotEmpty(t, notificationService.WebhookCalls, "webhook expected to be called but it wasn't")
			require.Lenf(t, notificationService.WebhookCalls, len(c.expMsg), "expected %d requests to be made but got %d", len(c.expMsg), len(notificationService.WebhookCalls))

			t.Run("message should go first", func(t *testing.T) {
				msgCmd := notificationService.WebhookCalls[0]
				assert.Equal(t, "https://api.telegram.org/bot"+c.settings.BotToken+"/sendMessage", msgCmd.URL)
			})
			if len(c.expMsg) > 1 {
				t.Run("should send one request per image", func(t *testing.T) {
					for i, call := range notificationService.WebhookCalls[1:] {
						assert.Equalf(t, "https://api.telegram.org/bot"+c.settings.BotToken+"/sendPhoto", call.URL, "request at index %d was expected to be sendPhoto", i)
					}
				})
			}

			for i, call := range notificationService.WebhookCalls {
				if !assert.Containsf(t, call.HTTPHeader, "Content-Type", "request at index %d did not contain Content-Type header", i) {
					continue
				}
				mediaType, params, err := mime.ParseMediaType(call.HTTPHeader["Content-Type"])
				assert.NoError(t, err)
				assert.Equal(t, "multipart/form-data", mediaType)

				reader := multipart.NewReader(strings.NewReader(call.Body), params["boundary"])
				data := map[string]string{}
				for {
					p, err := reader.NextPart()
					if errors.Is(err, io.EOF) {
						break
					}
					require.NoError(t, err)
					slurp, err := io.ReadAll(p)
					require.NoError(t, err)
					fieldName := p.FormName()
					photoName := p.FileName()
					if assert.NotEmpty(t, fieldName) {
						if len(photoName) > 0 {
							assert.NotEmptyf(t, slurp, "Content of the photo %s at in request at index %d is empty but it should not", photoName, i)
							data[fieldName] = photoName
						} else {
							data[fieldName] = string(slurp)
						}
					}
				}
				assert.Equalf(t, c.expMsg[i], data, "form-data at index %d does not match expected one", i)
			}
		})
	}
}

func TestNotify_SendMessageAsCaption(t *testing.T) {
	tmpl := templates.ForTests(t)
	provider := images.NewFakeProviderWithFile(t, 1)
	notificationService := receivers.MockNotificationService()
	n := &Notifier{
		Base:   receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
		ns:     notificationService,
		tmpl:   tmpl,
		images: provider,
		settings: Config{
			BotToken:             "abcdefgh0123456789",
			ChatID:               "someid",
			MessageThreadID:      "threadid",
			Message:              "Alert with screenshot",
			ParseMode:            "HTML",
			ProtectContent:       true,
			DisableNotifications: true,
			SendMessageAsCaption: true,
		},
	}
	alerts := []*types.Alert{{
		Alert: model.Alert{
			Labels:      model.LabelSet{"alertname": "alert1"},
			Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
		},
	}}
	ctx := notify.WithGroupKey(context.Background(), "alertname")
	ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": ""})

	recoverable, err := n.Notify(ctx, alerts...)
	require.NoError(t, err)
	assert.True(t, recoverable)
	require.Len(t, notificationService.WebhookCalls, 1)

	call := notificationService.WebhookCalls[0]
	assert.Equal(t, "https://api.telegram.org/bot"+n.settings.BotToken+"/sendPhoto", call.URL)
	mediaType, params, err := mime.ParseMediaType(call.HTTPHeader["Content-Type"])
	require.NoError(t, err)
	require.Equal(t, "multipart/form-data", mediaType)

	reader := multipart.NewReader(strings.NewReader(call.Body), params["boundary"])
	data := map[string]string{}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		content, err := io.ReadAll(part)
		require.NoError(t, err)
		if part.FileName() != "" {
			data[part.FormName()] = part.FileName()
		} else {
			data[part.FormName()] = string(content)
		}
	}
	assert.Equal(t, map[string]string{
		"caption":              "Alert with screenshot",
		"chat_id":              "someid",
		"disable_notification": "true",
		"message_thread_id":    "threadid",
		"parse_mode":           "HTML",
		"photo":                "test-image-1.jpg",
		"protect_content":      "true",
	}, data)
}

func TestNotify_SendCaptionedPhotos(t *testing.T) {
	tmpl := templates.ForTests(t)
	provider := images.NewFakeProviderWithFile(t, 2)
	cases := []struct {
		name    string
		message string
		alerts  []*types.Alert
		calls   int
		photos  bool
	}{
		{
			name:    "default template keeps alert details when shortened",
			message: templates.DefaultMessageEmbed,
			alerts: []*types.Alert{{Alert: model.Alert{
				Labels:      model.LabelSet{"alertname": "alert1"},
				Annotations: model.LabelSet{"__alertImageToken__": "test-image-1", "summary": model.LabelValue(strings.Repeat("x", 1024))},
			}}},
			calls:  1,
			photos: true,
		},
		{
			name:    "message exceeds caption limit",
			message: strings.Repeat("🚨", telegramMaxCaptionLenRunes+1),
			alerts: []*types.Alert{{
				Alert: model.Alert{
					Labels:      model.LabelSet{"alertname": "alert1"},
					Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
				},
			}},
			calls:  1,
			photos: true,
		},
		{
			name:    "notification has multiple images",
			message: "{{ range .Alerts }}{{ .Labels.alertname }}{{ end }}",
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1"},
						Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
					},
				},
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert2"},
						Annotations: model.LabelSet{"__alertImageToken__": "test-image-2"},
					},
				},
			},
			calls:  2,
			photos: true,
		},
		{
			name:    "alerts share one screenshot",
			message: "{{ range .Alerts }}{{ .Labels.alertname }}{{ end }}",
			alerts: []*types.Alert{
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert1"},
						Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
					},
				},
				{
					Alert: model.Alert{
						Labels:      model.LabelSet{"alertname": "alert2"},
						Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
					},
				},
			},
			calls:  1,
			photos: true,
		},
		{
			name:    "notification has no image",
			message: "No screenshot",
			alerts: []*types.Alert{{
				Alert: model.Alert{Labels: model.LabelSet{"alertname": "alert1"}},
			}},
			calls: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			notificationService := receivers.MockNotificationService()
			n := &Notifier{
				Base:   receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
				ns:     notificationService,
				tmpl:   tmpl,
				images: provider,
				settings: Config{
					BotToken:             "abcdefgh0123456789",
					ChatID:               "someid",
					Message:              tc.message,
					ParseMode:            "HTML",
					SendMessageAsCaption: true,
				},
			}
			ctx := notify.WithGroupKey(context.Background(), "alertname")
			ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": ""})

			recoverable, err := n.Notify(ctx, tc.alerts...)
			require.NoError(t, err)
			assert.True(t, recoverable)
			require.Len(t, notificationService.WebhookCalls, tc.calls)
			for index, call := range notificationService.WebhookCalls {
				if !tc.photos {
					assert.True(t, strings.HasSuffix(call.URL, "/sendMessage"))
					continue
				}
				assert.True(t, strings.HasSuffix(call.URL, "/sendPhoto"))
				assert.Equal(t, 1, strings.Count(call.Body, `name="photo"; filename=`))
				assert.Contains(t, call.Body, `name="caption"`)
				if tc.message == templates.DefaultMessageEmbed {
					assert.Contains(t, call.Body, "alert1")
				}
				if tc.calls == 2 {
					assert.Contains(t, call.Body, fmt.Sprintf("Screenshot %d of 2\nalert%d", index+1, index+1))
				}
			}
		})
	}
}

func TestNotify_SendMessageAsCaptionFallsBackOnError(t *testing.T) {
	t.Run("when image data cannot be read", func(t *testing.T) {
		notificationService := receivers.MockNotificationService()
		notifier := &Notifier{
			Base: receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
			settings: Config{
				BotToken:             "token",
				ChatID:               "1234",
				Message:              "Alert with screenshot",
				SendMessageAsCaption: true,
			},
			images: images.NewFakeProvider(1),
			ns:     notificationService,
			tmpl:   templates.ForTests(t),
		}

		alerts := []*types.Alert{{
			Alert: model.Alert{
				Labels:      model.LabelSet{"alertname": "alert1"},
				Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
			},
		}}
		ctx := notify.WithGroupKey(context.Background(), "alertname")
		ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": ""})

		recoverable, err := notifier.Notify(ctx, alerts...)

		require.NoError(t, err)
		require.True(t, recoverable)
		require.Len(t, notificationService.WebhookCalls, 1)
		require.Equal(t, "https://api.telegram.org/bottoken/sendMessage", notificationService.WebhookCalls[0].URL)
	})

	t.Run("when sendPhoto fails", func(t *testing.T) {
		sender := receivers.NewMockWebhookSender()
		sender.SendWebhookFunc = func(_ context.Context, cmd *receivers.SendWebhookSettings) error {
			if strings.HasSuffix(cmd.URL, "/sendPhoto") && strings.Contains(cmd.Body, `filename="test-image-1.jpg"`) {
				return errors.New("sendPhoto failed")
			}
			return nil
		}
		notifier := &Notifier{
			Base: receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
			settings: Config{
				BotToken:             "token",
				ChatID:               "1234",
				Message:              `{{ range .Alerts }}{{ .Labels.alertname }}:{{ printf "%s" .ExtraData }} {{ end }}`,
				SendMessageAsCaption: true,
			},
			images: images.NewFakeProviderWithFile(t, 2),
			ns:     sender,
			tmpl:   templates.ForTests(t),
		}

		alerts := []*types.Alert{{
			Alert: model.Alert{
				Labels:      model.LabelSet{"alertname": "alert1"},
				Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
			},
		}, {
			Alert: model.Alert{
				Labels:      model.LabelSet{"alertname": "alert2"},
				Annotations: model.LabelSet{"__alertImageToken__": "test-image-2"},
			},
		}, {Alert: model.Alert{Labels: model.LabelSet{"alertname": "alert3"}}}}
		ctx := notify.WithGroupKey(context.Background(), "alertname")
		ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": ""})

		ctx = context.WithValue(ctx, receivers.ExtraDataKey, []json.RawMessage{json.RawMessage(`"one"`), json.RawMessage(`"two"`), json.RawMessage(`"three"`)})

		recoverable, err := notifier.Notify(ctx, alerts...)

		require.NoError(t, err)
		require.True(t, recoverable)
		require.Len(t, sender.Calls, 3)
		require.Equal(t, "https://api.telegram.org/bottoken/sendPhoto", sender.Calls[0].Args[2].(*receivers.SendWebhookSettings).URL)
		require.Equal(t, "https://api.telegram.org/bottoken/sendPhoto", sender.Calls[1].Args[2].(*receivers.SendWebhookSettings).URL)
		require.Equal(t, "https://api.telegram.org/bottoken/sendMessage", sender.Calls[2].Args[2].(*receivers.SendWebhookSettings).URL)
		assert.Contains(t, sender.Calls[1].Args[2].(*receivers.SendWebhookSettings).Body, `alert2:"two"`)
		assert.Contains(t, sender.Calls[2].Args[2].(*receivers.SendWebhookSettings).Body, `alert1:"one" alert3:"three"`)
	})
}

func TestNotify_ExtraData(t *testing.T) {
	tmpl := templates.ForTests(t)

	externalURL, err := url.Parse("http://localhost")
	require.NoError(t, err)
	tmpl.ExternalURL = externalURL

	settings := Config{
		BotToken: "abcdefgh0123456789",
		ChatID:   "someid",
		Message:  `{{ range $i, $a := .Alerts }}Alert {{ $i }}: {{ printf "%s" $a.ExtraData }} {{ end }}`,
	}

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

	notificationService := receivers.MockNotificationService()

	n := &Notifier{
		Base:     receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
		ns:       notificationService,
		tmpl:     tmpl,
		settings: settings,
		images:   &images.UnavailableProvider{},
	}

	// Create context with extra data
	ctx := notify.WithGroupKey(context.Background(), "alertname")
	ctx = notify.WithGroupLabels(ctx, model.LabelSet{"alertname": ""})
	ctx = context.WithValue(ctx, receivers.ExtraDataKey, extraDataSlice)

	// Call Notify
	ok, err := n.Notify(ctx, alerts...)
	require.NoError(t, err)
	require.True(t, ok)

	// Verify that extra data is present in the request body (message field)
	require.Contains(t, notificationService.Webhook.Body, "customField")
	require.Contains(t, notificationService.Webhook.Body, "customValue1")
	require.Contains(t, notificationService.Webhook.Body, "customValue2")
}

func TestShortenCaptionPreservesAlertDetails(t *testing.T) {
	header := "Firing\n\nAlert: Service down\nValue: 0\n"
	caption, mode := shortenCaption(header+strings.Repeat("x", 1024), "")
	assert.Contains(t, caption, "Alert: Service down\nValue: 0")
	assert.Empty(t, mode)

	formatted := `<b>Alert: Service down</b> <a href="https://example.com/` + strings.Repeat("x", 1024) + `">Details</a>`
	caption, mode = shortenCaption(formatted, "HTML")
	assert.Equal(t, formatted, caption)
	assert.Equal(t, "HTML", mode)

	caption, mode = shortenCaption("<b>Service &amp; health</b>"+strings.Repeat("x", 1024), "HTML")
	assert.Contains(t, caption, "Service & health")
	assert.NotContains(t, caption, "<b>")
	assert.Empty(t, mode)
}

func TestSelectAlertsPreservesEnrichment(t *testing.T) {
	alerts := []*types.Alert{{}, {}, {}}
	extra := []json.RawMessage{json.RawMessage(`"first"`), json.RawMessage(`"second"`), json.RawMessage(`"third"`)}
	ctx := context.WithValue(context.Background(), receivers.ExtraDataKey, extra)
	selectedCtx, selected := selectAlerts(ctx, alerts, []int{2, 0})
	require.Equal(t, []*types.Alert{alerts[2], alerts[0]}, selected)
	got, _ := receivers.GetExtraDataFromContext(selectedCtx)
	assert.Equal(t, []json.RawMessage{extra[2], extra[0]}, got)

	ctx = context.WithValue(context.Background(), receivers.ExtraDataKey, extra[:2])
	selectedCtx, _ = selectAlerts(ctx, alerts, []int{2, 0})
	got, _ = receivers.GetExtraDataFromContext(selectedCtx)
	assert.Empty(t, got)
}

func TestShortenCaptionCountsUnicodeCodePoints(t *testing.T) {
	limit := telegramMaxCaptionLenRunes
	for _, prefix := range []string{"", "Screenshot 1 of 2\n"} {
		for _, overflow := range []int{-1, 0, 1} {
			input := prefix + strings.Repeat("🚨", limit-len(prefix)+overflow)
			caption, mode := shortenCaption(input, "HTML")
			assert.Len(t, []rune(caption), min(limit, limit+overflow))
			assert.True(t, strings.HasPrefix(caption, prefix))
			if overflow <= 0 {
				assert.Equal(t, input, caption)
				assert.Equal(t, "HTML", mode)
			} else {
				assert.Empty(t, mode)
				assert.True(t, strings.HasSuffix(caption, "…"))
			}
		}
	}
}

func TestNotify_TruncatesOversizedMarkdownBeforeSending(t *testing.T) {
	for _, mode := range []string{"Markdown", "MarkdownV2"} {
		for _, tc := range []struct{ name, caption string }{
			{"plain", strings.Repeat("🚨", 1025)},
			{"underscore", "cpu_usage " + strings.Repeat("x", 1024)},
			{"long link", "[Details](https://example.com/" + strings.Repeat("x", 1024) + ")"},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				sender := receivers.NewMockWebhookSender()
				n := New(Config{
					BotToken: "token", ChatID: "1234", Message: tc.caption,
					ParseMode: mode, SendMessageAsCaption: true,
				}, receivers.Metadata{}, templates.ForTests(t), sender, images.NewFakeProviderWithFile(t, 1), log.NewNopLogger())
				ctx := notify.WithGroupLabels(notify.WithGroupKey(context.Background(), "key"), model.LabelSet{})
				ok, err := n.Notify(ctx, &types.Alert{Alert: model.Alert{
					Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
				}})
				require.NoError(t, err)
				require.True(t, ok)
				require.Len(t, sender.Calls, 1)
				photo := sender.Calls[0].Args[2].(*receivers.SendWebhookSettings)
				assert.True(t, strings.HasSuffix(photo.URL, "/sendPhoto"))
				assert.NotContains(t, photo.Body, `name="parse_mode"`)
				assert.Contains(t, photo.Body, string([]rune(tc.caption)[:1023])+"…")
			})
		}
	}
}

func TestNotify_CaptionRetries(t *testing.T) {
	longLink := `<a href="https://example.com/` + strings.Repeat("x", 1024) + `">Details</a>`
	details := strings.Repeat("🚨", 1024-len("Details & CPU high "))
	for _, input := range []struct {
		name, mode, caption, retry string
	}{
		{"Markdown", "Markdown", "*Custom alert*", "*Custom alert*"},
		{"MarkdownV2", "MarkdownV2", "*Custom alert*", "*Custom alert*"},
		{"short HTML", "HTML", "<b>CPU &amp; memory</b>", "CPU & memory"},
		{"long HTML link", "HTML", longLink + " &amp; <b>CPU high</b> " + details, "Details & CPU high " + details},
	} {
		for _, tc := range []struct {
			name       string
			err        error
			secondCall string
		}{
			{name: "formatted caption accepted"},
			{
				name:       "caption rejected for length",
				err:        &receivers.WebhookResponseError{StatusCode: 400, Body: `{"description":"Bad Request: message caption is too long"}`},
				secondCall: "/sendPhoto",
			},
			{
				name:       "caption rejected for invalid markup",
				err:        &receivers.WebhookResponseError{StatusCode: 400, Body: `{"description":"Bad Request: can't parse entities: Can't find end of the entity"}`},
				secondCall: "/sendPhoto",
			},
			{
				name:       "unrelated bad request",
				err:        &receivers.WebhookResponseError{StatusCode: 400, Body: `{"description":"Bad Request: chat not found"}`},
				secondCall: "/sendMessage",
			},
			{
				name:       "ambiguous network error",
				err:        errors.New("connection closed"),
				secondCall: "/sendMessage",
			},
		} {
			t.Run(input.name+"/"+tc.name, func(t *testing.T) {
				sender := receivers.NewMockWebhookSender()
				sender.SendWebhookFunc = func(_ context.Context, cmd *receivers.SendWebhookSettings) error {
					if strings.Contains(cmd.Body, `name="parse_mode"`) && strings.HasSuffix(cmd.URL, "/sendPhoto") {
						return tc.err
					}
					return nil
				}
				n := &Notifier{
					Base:     receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
					ns:       sender,
					tmpl:     templates.ForTests(t),
					images:   images.NewFakeProviderWithFile(t, 1),
					settings: Config{BotToken: "token", ChatID: "1234", Message: input.caption, ParseMode: input.mode, SendMessageAsCaption: true},
				}
				ctx := notify.WithGroupLabels(notify.WithGroupKey(context.Background(), "key"), model.LabelSet{})
				ok, err := n.Notify(ctx, &types.Alert{Alert: model.Alert{
					Labels:      model.LabelSet{"alertname": "alert1"},
					Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"},
				}})
				require.NoError(t, err)
				require.True(t, ok)
				require.NotEmpty(t, sender.Calls)
				first := sender.Calls[0].Args[2].(*receivers.SendWebhookSettings)
				assert.True(t, strings.HasSuffix(first.URL, "/sendPhoto"))
				assert.Contains(t, first.Body, input.caption)
				assert.Contains(t, first.Body, `name="parse_mode"`+"\r\n\r\n"+input.mode)
				if tc.secondCall == "" {
					require.Len(t, sender.Calls, 1)
					return
				}
				require.Len(t, sender.Calls, 2)
				second := sender.Calls[1].Args[2].(*receivers.SendWebhookSettings)
				assert.True(t, strings.HasSuffix(second.URL, tc.secondCall))
				if tc.secondCall == "/sendPhoto" {
					assert.NotContains(t, second.Body, `name="parse_mode"`)
					assert.Contains(t, second.Body, `name="caption"`+"\r\n\r\n"+input.retry+"\r\n")
					assert.NotContains(t, second.Body, "alert1")
				}
			})
		}
	}
}

func TestNotify_MarkdownParseErrorRecoversPhotoAndGroupedText(t *testing.T) {
	sender := receivers.NewMockWebhookSender()
	rejection := &receivers.WebhookResponseError{
		StatusCode: 400,
		Body:       `{"description":"Bad Request: can't parse entities: unclosed markup"}`,
	}
	sender.SendWebhookFunc = func(_ context.Context, cmd *receivers.SendWebhookSettings) error {
		if strings.Contains(cmd.Body, `name="parse_mode"`) {
			return rejection
		}
		return nil
	}
	n := &Notifier{
		Base:   receivers.NewBase(receivers.Metadata{}, log.NewNopLogger()),
		ns:     sender,
		tmpl:   templates.ForTests(t),
		images: images.NewFakeProviderWithFile(t, 1),
		settings: Config{
			BotToken:              "token",
			ChatID:                "1234",
			Message:               `*Custom{{ range .Alerts }} {{ .Labels.alertname }}{{ end }}`,
			ParseMode:             "MarkdownV2",
			ProtectContent:        true,
			DisableWebPagePreview: true,
			SendMessageAsCaption:  true,
		},
	}
	ctx := notify.WithGroupLabels(notify.WithGroupKey(context.Background(), "key"), model.LabelSet{})
	ok, err := n.Notify(ctx,
		&types.Alert{Alert: model.Alert{Labels: model.LabelSet{"alertname": "photo-alert"}, Annotations: model.LabelSet{"__alertImageToken__": "test-image-1"}}},
		&types.Alert{Alert: model.Alert{Labels: model.LabelSet{"alertname": "text-alert-one"}}},
		&types.Alert{Alert: model.Alert{Labels: model.LabelSet{"alertname": "text-alert-two"}}},
	)
	require.NoError(t, err)
	require.True(t, ok)
	require.Len(t, sender.Calls, 4)
	photo := sender.Calls[1].Args[2].(*receivers.SendWebhookSettings)
	assert.True(t, strings.HasSuffix(photo.URL, "/sendPhoto"))
	assert.NotContains(t, photo.Body, `name="parse_mode"`)
	assert.Contains(t, photo.Body, "*Custom photo-alert")
	assert.Contains(t, photo.Body, `name="protect_content"`)
	assert.NotContains(t, photo.Body, `name="disable_web_page_preview"`)
	fallback := sender.Calls[3].Args[2].(*receivers.SendWebhookSettings)
	assert.True(t, strings.HasSuffix(fallback.URL, "/sendMessage"))
	assert.NotContains(t, fallback.Body, `name="parse_mode"`)
	assert.NotContains(t, fallback.Body, "photo-alert")
	assert.Contains(t, fallback.Body, "*Custom text-alert-one text-alert-two")
	assert.Contains(t, fallback.Body, `name="protect_content"`)
	assert.Contains(t, fallback.Body, `name="disable_web_page_preview"`)
}
