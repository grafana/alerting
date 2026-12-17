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
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	"github.com/grafana/alerting/templates"
)

func TestWebexFactoryNotify(t *testing.T) {
	cases := []struct {
		status int
		retry  bool
		reason string
	}{
		{status: http.StatusOK},
		{status: http.StatusUnauthorized, reason: "clientError"},
		{status: http.StatusForbidden, reason: "clientError"},
		{status: http.StatusTooManyRequests, reason: "clientError"},
		{status: http.StatusServiceUnavailable, retry: true, reason: "serverError"},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			type request struct {
				method string
				auth   string
				body   webhook
				err    error
			}
			requests := make(chan request, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				got := request{method: r.Method, auth: r.Header.Get("Authorization")}
				got.err = json.NewDecoder(r.Body).Decode(&got.body)
				requests <- got
				w.WriteHeader(tc.status)
			}))
			t.Cleanup(srv.Close)

			settings := fmt.Appendf(nil, `{"api_url":%q,"room_id":"my-room-id"}`, srv.URL)
			decrypt := receiversTesting.DecryptForTesting(map[string][]byte{
				"http_config.authorization.credentials": []byte("test-token"),
			})
			n, err := Factory.NewNotifier(settings, decrypt, receivers.Metadata{}, receivers.NotifierOpts{
				Template: &templates.Template{Template: test.CreateTmpl(t)},
				Logger:   log.NewNopLogger(),
			})
			require.NoError(t, err)
			require.True(t, n.SendResolved())

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			ctx = notify.WithGroupKey(ctx, "test")
			retry, err := n.Notify(ctx)
			require.Equal(t, tc.retry, retry)
			if tc.reason == "" {
				require.NoError(t, err)
			} else {
				var reason *notify.ErrorWithReason
				require.ErrorAs(t, err, &reason)
				require.Equal(t, tc.reason, reason.Reason.String())
				require.EqualError(t, reason.Err, fmt.Sprintf("unexpected status code %d", tc.status))
			}

			select {
			case got := <-requests:
				require.NoError(t, got.err)
				require.Equal(t, http.MethodPost, got.method)
				require.Equal(t, "Bearer test-token", got.auth)
				require.Equal(t, "my-room-id", got.body.RoomID)
			default:
				t.Fatal("expected a Webex request")
			}
		})
	}
}

func TestWebexRetry(t *testing.T) {
	testWebhookURL, err := url.Parse("https://api.ciscospark.com/v1/message")
	require.NoError(t, err)

	notifier, err := New(
		&Config{
			HTTPConfig: &httpcfg.HTTPClientConfig{},
			APIURL:     &receivers.URL{URL: testWebhookURL},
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

func TestWebexTemplating(t *testing.T) {
	tc := []struct {
		name string

		cfg       *Config
		Message   string
		expJSON   string
		commonCfg *httpcfg.HTTPClientConfig

		retry     bool
		errMsg    string
		expHeader string
	}{
		{
			name: "with a valid message and a set http_config.authorization, it is formatted as expected",
			cfg: &Config{
				Message: `{{ template "webex.default.message" . }}`,
			},
			commonCfg: &httpcfg.HTTPClientConfig{
				Authorization: &httpcfg.Authorization{Type: "Bearer", Credentials: "anewsecret"},
			},

			expJSON:   `{"markdown":"\n\nAlerts Firing:\nLabels:\n - lbl1 = val1\n - lbl3 = val3\nAnnotations:\nSource: \nLabels:\n - lbl1 = val1\n - lbl2 = val2\nAnnotations:\nSource: \n\n\n\n"}`,
			retry:     false,
			expHeader: "Bearer anewsecret",
		},
		{
			name: "with message templating errors, it fails.",
			cfg: &Config{
				Message: "{{ ",
			},
			commonCfg: &httpcfg.HTTPClientConfig{},
			errMsg:    "template: :1: unclosed action",
		},
		{
			name: "with a valid roomID set, the roomID is used accordingly.",
			cfg: &Config{
				RoomID: "my-room-id",
			},
			commonCfg: &httpcfg.HTTPClientConfig{},
			expJSON:   `{"markdown":"", "roomId":"my-room-id"}`,
			retry:     false,
		},
		{
			name: "with a valid roomID template, the roomID is used accordingly.",
			cfg: &Config{
				RoomID: "{{.GroupLabels.webex_room_id}}",
			},
			commonCfg: &httpcfg.HTTPClientConfig{},
			expJSON:   `{"markdown":"", "roomId":"group-label-room-id"}`,
			retry:     false,
		},
		{
			name:      "malformed room template omits room ID",
			cfg:       &Config{RoomID: "{{ "},
			commonCfg: &httpcfg.HTTPClientConfig{},
			expJSON:   `{"markdown":""}`,
		},
		{
			name:      "missing group label omits room ID",
			cfg:       &Config{RoomID: "{{.GroupLabels.missing}}"},
			commonCfg: &httpcfg.HTTPClientConfig{},
			expJSON:   `{"markdown":""}`,
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			type request struct {
				body   []byte
				header http.Header
				err    error
			}
			requests := make(chan request, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				requests <- request{body: body, header: r.Header.Clone(), err: err}
			}))
			t.Cleanup(srv.Close)
			u, err := url.Parse(srv.URL)
			require.NoError(t, err)

			tt.cfg.APIURL = &receivers.URL{URL: u}
			tt.cfg.HTTPConfig = tt.commonCfg
			notifierWebex, err := New(tt.cfg, test.CreateTmpl(t), log.NewNopLogger())
			require.NoError(t, err)

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			ctx = notify.WithGroupKey(ctx, "1")
			ctx = notify.WithGroupLabels(ctx, model.LabelSet{"webex_room_id": "group-label-room-id"})

			ok, err := notifierWebex.Notify(ctx, []*types.Alert{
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
				{
					Alert: model.Alert{
						Labels: model.LabelSet{
							"lbl1": "val1",
							"lbl2": "val2",
						},
						StartsAt: time.Now(),
						EndsAt:   time.Now().Add(time.Hour),
					},
				},
			}...)

			if tt.errMsg == "" {
				require.NoError(t, err)
				select {
				case got := <-requests:
					require.NoError(t, got.err)
					require.Equal(t, tt.expHeader, got.header.Get("Authorization"))
					require.JSONEq(t, tt.expJSON, string(got.body))
				default:
					t.Fatal("expected a Webex request")
				}
			} else {
				require.Error(t, err)
				require.Contains(t, err.Error(), tt.errMsg)
			}

			require.Equal(t, tt.retry, ok)
		})
	}
}
