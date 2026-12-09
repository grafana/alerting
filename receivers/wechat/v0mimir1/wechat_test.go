// Copyright 2019 Prometheus Team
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
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/notify/test"
	commoncfg "github.com/prometheus/common/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
)

func TestWechatKeepsCredentialsOutOfTraces(t *testing.T) {
	const (
		secret    = "synthetic-corp-secret"
		token     = "synthetic-access-token"
		headerKey = "synthetic-header-key"
	)
	var tokenRequests, messageRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, headerKey, r.Header.Get("X-API-Key"))
		switch r.URL.Path {
		case "/gettoken":
			tokenRequests.Add(1)
			assert.Equal(t, secret, r.URL.Query().Get("corpsecret"))
			_, _ = fmt.Fprintf(w, `{"access_token":%q}`, token)
		case "/message/send":
			messageRequests.Add(1)
			assert.Equal(t, token, r.URL.Query().Get("access_token"))
			_, _ = fmt.Fprint(w, `{"errcode":0}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	cfg := GetFullValidConfig()
	cfg.APIURL = receivers.MustParseURL(server.URL + "/")
	cfg.APISecret = secret
	cfg.HTTPConfig = &httpcfg.HTTPClientConfig{
		HTTPHeaders: httpcfg.Headers{"X-API-Key": {Secrets: []commoncfg.Secret{headerKey}}},
	}
	notifier, err := New(&cfg, test.CreateTmpl(t), log.NewNopLogger())
	require.NoError(t, err)

	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	ctx, span := provider.Tracer("wechat-test").Start(t.Context(), "notify")
	retry, err := notifier.Notify(notify.WithGroupKey(ctx, "test"))
	span.End()
	require.NoError(t, err)
	require.False(t, retry)
	require.EqualValues(t, 1, tokenRequests.Load())
	require.EqualValues(t, 1, messageRequests.Load())

	spans := recorder.Ended()
	require.NotEmpty(t, spans)
	data, err := json.Marshal(tracetest.SpanStubsFromReadOnlySpans(spans))
	require.NoError(t, err)
	assert.False(t, strings.Contains(string(data), secret), "trace contains the corporate secret")
	assert.False(t, strings.Contains(string(data), token), "trace contains the access token")
	assert.False(t, strings.Contains(string(data), headerKey), "trace contains the custom header secret")
}

func TestWechatRedactedURLOnInitialAuthentication(t *testing.T) {
	ctx, u, fn := test.GetContextWithCancelingURL()
	defer fn()

	secret := "secret_key"
	notifier, err := New(
		&Config{
			APIURL:     &receivers.URL{URL: u},
			HTTPConfig: &httpcfg.HTTPClientConfig{},
			CorpID:     "corpid",
			APISecret:  receivers.Secret(secret),
		},
		test.CreateTmpl(t),
		log.NewNopLogger(),
	)
	require.NoError(t, err)

	test.AssertNotifyLeaksNoSecret(ctx, t, notifier, secret)
}

func TestWechatRedactedURLOnNotify(t *testing.T) {
	secret, token := "secret", "token"
	ctx, u, fn := test.GetContextWithCancelingURL(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"access_token":"%s"}`, token)
	})
	defer fn()

	notifier, err := New(
		&Config{
			APIURL:     &receivers.URL{URL: u},
			HTTPConfig: &httpcfg.HTTPClientConfig{},
			CorpID:     "corpid",
			APISecret:  receivers.Secret(secret),
		},
		test.CreateTmpl(t),
		log.NewNopLogger(),
	)
	require.NoError(t, err)

	test.AssertNotifyLeaksNoSecret(ctx, t, notifier, secret, token)
}

func TestWechatMessageTypeSelector(t *testing.T) {
	secret, token := "secret", "token"
	ctx, u, fn := test.GetContextWithCancelingURL(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"access_token":"%s"}`, token)
	})
	defer fn()

	notifier, err := New(
		&Config{
			APIURL:      &receivers.URL{URL: u},
			HTTPConfig:  &httpcfg.HTTPClientConfig{},
			CorpID:      "corpid",
			APISecret:   receivers.Secret(secret),
			MessageType: "markdown",
		},
		test.CreateTmpl(t),
		log.NewNopLogger(),
	)
	require.NoError(t, err)

	test.AssertNotifyLeaksNoSecret(ctx, t, notifier, secret, token)
}
