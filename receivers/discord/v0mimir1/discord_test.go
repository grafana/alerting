// Copyright 2021 Prometheus Team
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package v0mimir1

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/notify/test"
	"github.com/prometheus/alertmanager/types"
	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"

	"github.com/grafana/alerting/receivers"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
)

// This is a test URL that has been modified to not be valid.
var testWebhookURL, _ = url.Parse("https://discord.com/api/webhooks/971139602272503183/78ZWZ4V3xwZUBKRFF-G9m1nRtDtNTChl_WzW6Q4kxShjSB02oLSiPTPa8TS2tTGO9EYf")

func TestDiscordRetry(t *testing.T) {
	notifier, err := New(
		&Config{
			WebhookURL: &receivers.SecretURL{URL: testWebhookURL},
			HTTPConfig: &httpcfg.HTTPClientConfig{},
		},
		test.CreateTmpl(t),
		log.NewNopLogger(),
	)
	require.NoError(t, err)

	for statusCode, expected := range test.RetryTests(test.DefaultRetryCodes()) {
		actual, _ := notifier.retrier.Check(statusCode, nil)
		require.Equal(t, expected, actual, "retry - error on status %d", statusCode)
	}
}

func TestDiscordTemplating(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dec := json.NewDecoder(r.Body)
		out := make(map[string]any)
		err := dec.Decode(&out)
		if err != nil {
			panic(err)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	for _, tc := range []struct {
		title string
		cfg   *Config

		retry  bool
		errMsg string
	}{
		{
			title: "full-blown message",
			cfg: &Config{
				Title:   `{{ template "discord.default.title" . }}`,
				Message: `{{ template "discord.default.message" . }}`,
			},
			retry: false,
		},
		{
			title: "title with templating errors",
			cfg: &Config{
				Title: "{{ ",
			},
			errMsg: "template: :1: unclosed action",
		},
		{
			title: "message with templating errors",
			cfg: &Config{
				Title:   `{{ template "discord.default.title" . }}`,
				Message: "{{ ",
			},
			errMsg: "template: :1: unclosed action",
		},
	} {
		t.Run(tc.title, func(t *testing.T) {
			tc.cfg.WebhookURL = &receivers.SecretURL{URL: u}
			tc.cfg.HTTPConfig = &httpcfg.HTTPClientConfig{}
			pd, err := New(tc.cfg, test.CreateTmpl(t), log.NewNopLogger())
			require.NoError(t, err)

			ctx := notify.WithGroupKey(t.Context(), "1")

			ok, err := pd.Notify(ctx, []*types.Alert{
				{
					Alert: model.Alert{
						Labels: model.LabelSet{
							"lbl1": "val1",
						},
						StartsAt: time.Now(),
						EndsAt:   time.Now().Add(time.Hour),
					},
				},
			}...)
			if tc.errMsg == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), tc.errMsg)
			}
			require.Equal(t, tc.retry, ok)
		})
	}
}

func TestDiscordNotifyDoesNotSendMalformedContent(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)

	cfg := Config{
		WebhookURL: receivers.MustParseSecretURL(srv.URL),
		Content:    "{{ ",
	}
	notifier, err := New(&cfg, test.CreateTmpl(t), log.NewNopLogger())
	require.NoError(t, err)

	retry, err := notifier.Notify(notify.WithGroupKey(t.Context(), "1"))
	require.ErrorContains(t, err, "template: :1: unclosed action")
	require.False(t, retry)
	require.Zero(t, requests.Load())
}

func TestDiscordRedactedURL(t *testing.T) {
	ctx, u, fn := test.GetContextWithCancelingURL()
	defer fn()

	secret := "secret"
	notifier, err := New(
		&Config{
			WebhookURL: &receivers.SecretURL{URL: u},
			HTTPConfig: &httpcfg.HTTPClientConfig{},
		},
		test.CreateTmpl(t),
		log.NewNopLogger(),
	)
	require.NoError(t, err)

	test.AssertNotifyLeaksNoSecret(ctx, t, notifier, secret)
}

func TestDiscord_Notify(t *testing.T) {
	// Create a fake HTTP server to simulate the Discord webhook
	var resp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Read the request as a string
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "reading request body failed", http.StatusBadRequest)
			return
		}
		// Store the request body in the response
		resp = string(body)

		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	srvURL, err := url.Parse(srv.URL)
	require.NoError(t, err)

	cfg := &Config{
		WebhookURL: &receivers.SecretURL{URL: srvURL},
		HTTPConfig: &httpcfg.HTTPClientConfig{},
		Title:      "Test Title",
		Message:    "Test Message",
		Content:    "Test Content",
		Username:   "Test Username",
		AvatarURL:  "http://example.com/avatar.png",
	}

	// Create a new Discord notifier
	notifier, err := New(cfg, test.CreateTmpl(t), log.NewNopLogger())
	require.NoError(t, err)

	// Create a context and alerts
	ctx := notify.WithGroupKey(t.Context(), "1")
	alerts := []*types.Alert{
		{
			Alert: model.Alert{
				Labels: model.LabelSet{
					"lbl1": "val1",
				},
				StartsAt: time.Now(),
				EndsAt:   time.Now().Add(time.Hour),
			},
		},
	}

	// Call the Notify method
	ok, err := notifier.Notify(ctx, alerts...)
	require.NoError(t, err)
	require.False(t, ok)

	require.JSONEq(t, `{"content":"Test Content","embeds":[{"title":"Test Title","description":"Test Message","color":10038562}],"username":"Test Username","avatar_url":"http://example.com/avatar.png"}`, resp)
}

func TestDiscordNotifyTruncatesRenderedContent(t *testing.T) {
	for _, avatarURL := range []string{"", "://invalid", "avatar.png"} {
		t.Run("avatar URL="+avatarURL, func(t *testing.T) {
			var payload map[string]json.RawMessage
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					http.Error(w, "invalid JSON", http.StatusBadRequest)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			t.Cleanup(srv.Close)

			cfg := Config{
				WebhookURL: receivers.MustParseSecretURL(srv.URL),
				Content:    `{{ .CommonLabels.detail }}`,
				AvatarURL:  avatarURL,
			}
			notifier, err := New(&cfg, test.CreateTmpl(t), log.NewNopLogger())
			require.NoError(t, err)
			ctx := notify.WithGroupKey(t.Context(), "1")
			retry, err := notifier.Notify(ctx, &types.Alert{Alert: model.Alert{
				Labels: model.LabelSet{"detail": model.LabelValue(strings.Repeat("界", 2001))},
			}})
			require.NoError(t, err)
			require.False(t, retry)
			var content string
			require.NoError(t, json.Unmarshal(payload["content"], &content))
			require.Equal(t, strings.Repeat("界", 1999)+"…", content)
			require.NotContains(t, payload, "username")
			if avatarURL == "avatar.png" {
				require.JSONEq(t, `"avatar.png"`, string(payload["avatar_url"]))
			} else {
				require.NotContains(t, payload, "avatar_url")
			}
		})
	}
}

func TestDiscordNotifyWrapsHTTPFailureReason(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		reason string
		retry  bool
	}{
		{name: "client error", status: http.StatusUnauthorized, reason: "clientError"},
		{name: "rate limit", status: http.StatusTooManyRequests, reason: "clientError"},
		{name: "server error", status: http.StatusServiceUnavailable, reason: "serverError", retry: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
			}))
			t.Cleanup(srv.Close)
			cfg := Config{WebhookURL: receivers.MustParseSecretURL(srv.URL)}
			notifier, err := New(&cfg, test.CreateTmpl(t), log.NewNopLogger())
			require.NoError(t, err)
			retry, err := notifier.Notify(notify.WithGroupKey(t.Context(), "1"))
			var reason *notify.ErrorWithReason
			require.ErrorAs(t, err, &reason)
			require.Equal(t, tc.reason, reason.Reason.String())
			require.Equal(t, tc.retry, retry)
		})
	}
}
