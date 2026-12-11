// Copyright 2022 Prometheus Team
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
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"

	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/notify/test"
	"github.com/prometheus/alertmanager/types"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
)

func TestTelegramClientAPIURL(t *testing.T) {
	for _, tc := range []struct {
		name string
		url  *receivers.URL
		want string
	}{
		{name: "default", want: "https://api.telegram.org"},
		{name: "custom", url: receivers.MustParseURL("https://telegram.example.org"), want: "https://telegram.example.org"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultConfig
			cfg.APIUrl = tc.url
			n, err := New(&cfg, test.CreateTmpl(t), log.NewNopLogger())
			require.NoError(t, err)
			require.Equal(t, tc.want, n.client.URL)
		})
	}
}

func TestTelegramRetry(t *testing.T) {
	// Fake url for testing purposes
	fakeURL := receivers.URL{
		URL: &url.URL{
			Scheme: "https",
			Host:   "FAKE_API",
		},
	}
	notifier, err := New(
		&Config{
			HTTPConfig: &httpcfg.HTTPClientConfig{},
			APIUrl:     &fakeURL,
		},
		test.CreateTmpl(t),
		log.NewNopLogger(),
	)
	require.NoError(t, err)

	for statusCode, expected := range test.RetryTests(test.DefaultRetryCodes()) {
		actual, _ := notifier.retrier.Check(statusCode, nil)
		require.Equal(t, expected, actual, "error on status %d", statusCode)
	}
}

func TestTelegramNotify_RedactsSendTimeout(t *testing.T) {
	client, err := createTelegramClient("https://telegram.invalid", "", &http.Client{
		Transport: telegramErrorTransport{err: context.DeadlineExceeded},
	})
	require.NoError(t, err)
	notifier := &Notifier{
		conf: &Config{
			BotToken: "fixture-token",
			ChatID:   1,
			Message:  "test notification",
		},
		tmpl:   test.CreateTmpl(t),
		logger: log.NewNopLogger(),
		client: client,
	}

	retry, err := notifier.Notify(notify.WithGroupKey(t.Context(), "1"))
	require.True(t, retry)
	require.EqualError(t, err, `Post "<redacted>": context deadline exceeded`)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	var urlErr *url.Error
	require.ErrorAs(t, err, &urlErr)
	require.Equal(t, "<redacted>", urlErr.URL)
	require.True(t, urlErr.Timeout())
}

type telegramErrorTransport struct {
	err error
}

func (t telegramErrorTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, t.err
}

func TestTelegramNotify(t *testing.T) {
	token := "secret"

	for _, tc := range []struct {
		name         string
		cfg          Config
		expText      string
		expParseMode string
		expThreadID  string
		expErr       string
	}{
		{
			name: "No escaping by default",
			cfg: Config{
				Message:    "<code>x < y</code>",
				HTTPConfig: &httpcfg.HTTPClientConfig{},
				BotToken:   receivers.Secret(token),
			},
			expText: "<code>x < y</code>",
		},
		{
			name: "Characters escaped in HTML mode",
			cfg: Config{
				ParseMode:       "HTML",
				Message:         "<code>x < y</code>",
				HTTPConfig:      &httpcfg.HTTPClientConfig{},
				BotToken:        receivers.Secret(token),
				MessageThreadID: 1357,
			},
			expText:      "<code>x &lt; y</code>",
			expParseMode: "HTML",
			expThreadID:  "1357",
		},
		{
			name: "HTML mode with too-large message",
			cfg: Config{
				ParseMode:  "HTML",
				Message:    strings.Repeat("x", 5000),
				HTTPConfig: &httpcfg.HTTPClientConfig{},
				BotToken:   receivers.Secret(token),
			},
			expText: `Alertmanager notification could not be sent: message length exceeds Telegram limits.
			Please check the template used for producing the message content.`,
			expParseMode: "HTML",
		},
		{
			name: "HTML mode at the multibyte rune limit",
			cfg: Config{
				ParseMode:  "HTML",
				Message:    strings.Repeat("é", 4096),
				HTTPConfig: &httpcfg.HTTPClientConfig{},
				BotToken:   receivers.Secret(token),
			},
			expText:      strings.Repeat("é", 4096),
			expParseMode: "HTML",
		},
		{
			name: "HTML mode above the multibyte rune limit",
			cfg: Config{
				ParseMode:  "HTML",
				Message:    strings.Repeat("é", 4097),
				HTTPConfig: &httpcfg.HTTPClientConfig{},
				BotToken:   receivers.Secret(token),
			},
			expText: `Alertmanager notification could not be sent: message length exceeds Telegram limits.
			Please check the template used for producing the message content.`,
			expParseMode: "HTML",
		},
		{
			name: "Default mode with too-large message",
			cfg: Config{
				Message:    strings.Repeat("y", 5000),
				HTTPConfig: &httpcfg.HTTPClientConfig{},
				BotToken:   receivers.Secret(token),
			},
			expText: strings.Repeat("y", 4095) + "…",
		},
		{
			name: "HTML mode with message smaller than limit",
			cfg: Config{
				ParseMode:  "HTML",
				Message:    strings.Repeat("a", 100),
				HTTPConfig: &httpcfg.HTTPClientConfig{},
				BotToken:   receivers.Secret(token),
			},
			expText:      strings.Repeat("a", 100),
			expParseMode: "HTML",
		},
		{
			name: "Default mode with message smaller than limit",
			cfg: Config{
				Message:    strings.Repeat("b", 100),
				HTTPConfig: &httpcfg.HTTPClientConfig{},
				BotToken:   receivers.Secret(token),
			},
			expText: strings.Repeat("b", 100),
		},
		{
			name: "HTML template error",
			cfg: Config{
				ParseMode: "HTML",
				Message:   `{{ .MissingField }}`,
				BotToken:  receivers.Secret(token),
			},
			expErr: "can't evaluate field MissingField",
		},
		{
			name: "Default template error",
			cfg: Config{
				Message:  `{{ .MissingField }}`,
				BotToken: receivers.Secret(token),
			},
			expErr: "can't evaluate field MissingField",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type request struct {
				path string
				body []byte
				err  error
			}
			requests := make(chan request, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				requests <- request{path: r.URL.Path, body: body, err: err}
				_, _ = w.Write([]byte(`{"ok":true,"result":{"chat":{}}}`))
			}))
			t.Cleanup(srv.Close)
			u, err := url.Parse(srv.URL)
			require.NoError(t, err)

			tc.cfg.APIUrl = &receivers.URL{URL: u}

			notifier, err := New(&tc.cfg, test.CreateTmpl(t), log.NewNopLogger())
			require.NoError(t, err)

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			ctx = notify.WithGroupKey(ctx, "1")

			retry, err := notifier.Notify(ctx, []*types.Alert{
				{
					Alert: model.Alert{
						Labels: model.LabelSet{
							"lbl1": "val1",
							"lbl3": "val3",
						},
						StartsAt: time.Now(),
						EndsAt:   time.Now().Add(time.Hour),
					},
				},
			}...)

			require.False(t, retry)
			if tc.expErr != "" {
				require.ErrorContains(t, err, tc.expErr)
				require.Empty(t, requests)
				return
			}
			require.NoError(t, err)
			require.Len(t, requests, 1)
			req := <-requests
			require.NoError(t, req.err)
			require.Equal(t, "/bot"+token+"/sendMessage", req.path)

			var params map[string]string
			require.NoError(t, json.Unmarshal(req.body, &params))
			require.Equal(t, tc.expText, params["text"])
			if tc.expParseMode == "" {
				require.NotContains(t, params, "parse_mode")
			} else {
				require.Equal(t, tc.expParseMode, params["parse_mode"])
			}
			if tc.expThreadID == "" {
				require.NotContains(t, params, "message_thread_id")
			} else {
				require.Equal(t, tc.expThreadID, params["message_thread_id"])
			}
		})
	}
}
