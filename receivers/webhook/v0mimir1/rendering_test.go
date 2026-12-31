package v0mimir1

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/notify/test"
	"github.com/stretchr/testify/require"

	receiverstesting "github.com/grafana/alerting/receivers/testing"
)

func TestWebhookRendering(t *testing.T) {
	const defaultBody = `{"receiver":"receiver","status":"resolved","alerts":[],"notification_reason":"unknown","groupLabels":{},"commonLabels":{},"commonAnnotations":{},"routeLabels":{},"externalURL":"http://am","version":"4","groupKey":"key","truncatedAlerts":0}` + "\n"
	for _, tc := range []struct {
		name, url                                    string
		payload                                      any
		standaloneURL, missingGroupKey, abortRequest bool
		wantPath, wantBody, wantError                string
	}{
		{name: "default payload", url: "/hook", wantPath: "/hook", wantBody: defaultBody},
		{name: "blank YAML defaults", url: "/hook", payload: " \n ", wantPath: "/hook", wantBody: defaultBody},
		{name: "explicit null defaults", url: "/hook", payload: "null", wantPath: "/hook", wantBody: defaultBody},
		{name: "empty string overrides default", url: "/hook", payload: `""`, wantPath: "/hook", wantBody: "null\n"},
		{name: "false overrides default", url: "/hook", payload: "false", wantPath: "/hook", wantBody: "false\n"},
		{name: "zero overrides default", url: "/hook", payload: "0", wantPath: "/hook", wantBody: "0\n"},
		{name: "renderer skips non-string keys", url: "/hook", payload: `{42: drop, "43": keep}`, wantPath: "/hook", wantBody: "{\"43\":\"keep\"}\n"},
		{name: "renders direct JSON object", url: "/hook", payload: json.RawMessage(`{"count":2,"status":"{{ .Status }}"}`), wantPath: "/hook", wantBody: `{"count":2,"status":"resolved"}` + "\n"},
		{
			name:     "renders URL and nested payload",
			url:      `/{{ .Status }}`,
			payload:  `{"{{ .Receiver }}":["{{ .Status }}",null,9007199254740993,18446744073709551615,-9223372036854775808]}`,
			wantPath: "/resolved",
			wantBody: `{"receiver":["resolved",null,9007199254740993,18446744073709551615,-9223372036854775808]}` + "\n",
		},
		{
			name:     "renders structured output without reinterpreting YAML-like strings",
			url:      "/hook",
			payload:  `"{{ $xs := list }}{{ $xs = append $xs (dict \"value\" \"true\") }}{{ toJson $xs }}"`,
			wantPath: "/hook",
			wantBody: `[{"value":"true"}]` + "\n",
		},
		{name: "empty rendered URL", url: `{{ "" }}`, standaloneURL: true, wantError: "webhook URL is empty after templating"},
		{name: "invalid rendered URL", url: `{{ ":" }}`, standaloneURL: true, wantError: "invalid webhook URL after templating"},
		{name: "URL template execution error", url: `/{{ .NotAField }}`, wantError: "failed to template webhook URL"},
		{name: "payload template execution error", url: "/hook", payload: `"{{ .NotAField }}"`, wantError: "failed to render custom payload"},
		{name: "missing group key stops delivery", url: "/hook", missingGroupKey: true, wantError: "group key"},
		{name: "rendered URL is redacted from request error", url: `/{{ "secret" }}`, abortRequest: true, wantPath: "/secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type request struct{ method, path, body string }
			requests := make(chan request, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				requests <- request{r.Method, r.URL.Path, string(body)}
				if tc.abortRequest {
					panic(http.ErrAbortHandler)
				}
				w.WriteHeader(http.StatusOK)
			}))
			t.Cleanup(server.Close)

			url := tc.url
			if !tc.standaloneURL {
				url = server.URL + url
			}
			wire := map[string]any{"url": url}
			if tc.payload != nil {
				wire["payload"] = tc.payload
			}
			settings, err := json.Marshal(wire)
			require.NoError(t, err)
			cfg, err := NewConfig(settings, receiverstesting.DecryptForTesting(nil))
			require.NoError(t, err)
			n, err := New(&cfg, test.CreateTmpl(t), log.NewNopLogger())
			require.NoError(t, err)
			ctx := notify.WithReceiverName(t.Context(), "receiver")
			if !tc.missingGroupKey {
				ctx = notify.WithGroupKey(ctx, "key")
			}
			retry, err := n.Notify(ctx)
			if tc.abortRequest {
				require.True(t, retry)
				require.ErrorContains(t, err, "<redacted>")
				require.NotContains(t, err.Error(), tc.wantPath)
				require.Len(t, requests, 1)
				require.Equal(t, tc.wantPath, (<-requests).path)
				return
			}
			require.False(t, retry)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				require.Empty(t, requests)
				return
			}
			require.NoError(t, err)
			require.Len(t, requests, 1)
			require.Equal(t, request{http.MethodPost, tc.wantPath, tc.wantBody}, <-requests)
		})
	}
}
