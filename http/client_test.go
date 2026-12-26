package http

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/notify"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/grafana/alerting/receivers"
)

func TestClient(t *testing.T) {
	t.Run("NewClient", func(t *testing.T) {
		client, err := NewClient(nil)
		require.NoError(t, err)
		require.NotNil(t, client)
		require.EqualValues(t, defaultMaxResponseDrain, client.cfg.transport.withDefaults().MaxResponseDrainBytes)
	})

	t.Run("WithTransportConfig", func(t *testing.T) {
		config := TransportConfig{
			MaxIdleConns:          8,
			MaxIdleConnsPerHost:   3,
			MaxConnsPerHost:       5,
			IdleConnTimeout:       12 * time.Second,
			MaxResponseDrainBytes: 24,
		}
		client, err := NewClient(nil, WithTransportConfig(config))
		require.NoError(t, err)
		transport := client.httpClient.Transport.(*http.Transport)
		require.Equal(t, 8, transport.MaxIdleConns)
		require.Equal(t, 3, transport.MaxIdleConnsPerHost)
		require.Equal(t, 5, transport.MaxConnsPerHost)
		require.Equal(t, 12*time.Second, transport.IdleConnTimeout)
		require.Equal(t, int64(24), client.cfg.transport.withDefaults().MaxResponseDrainBytes)

		tlsTransport := client.clientForTLSConfig(&tls.Config{ServerName: "example.test"}).Transport.(*http.Transport)
		require.Equal(t, 8, tlsTransport.MaxIdleConns)
		require.Equal(t, 3, tlsTransport.MaxIdleConnsPerHost)
		require.Equal(t, 5, tlsTransport.MaxConnsPerHost)
		require.Equal(t, 12*time.Second, tlsTransport.IdleConnTimeout)
	})

	t.Run("With invalid transport config", func(t *testing.T) {
		_, err := NewClient(nil, WithTransportConfig(TransportConfig{MaxResponseDrainBytes: -1}))
		require.Error(t, err)
	})

	t.Run("WithUserAgent", func(t *testing.T) {
		client, err := NewClient(nil, WithUserAgent("TEST"))
		require.NoError(t, err)
		require.Equal(t, "TEST", client.cfg.userAgent)
	})

	t.Run("WithDialer with timeout", func(t *testing.T) {
		dialer := net.Dialer{Timeout: 5 * time.Second}
		client, err := NewClient(nil, WithDialer(dialer))
		require.NoError(t, err)
		require.Equal(t, dialer, client.cfg.dialer)
	})

	t.Run("WithDialer missing timeout should use default", func(t *testing.T) {
		// Mostly defensive to ensure that some timeout is set.
		dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP("::")}}
		client, err := NewClient(nil, WithDialer(dialer))
		require.NoError(t, err)

		expectedDialer := dialer
		expectedDialer.Timeout = defaultDialTimeout
		require.Equal(t, expectedDialer, client.cfg.dialer)
	})

	t.Run("WithOAuth2", func(t *testing.T) {
		oauth2Config := &OAuth2Config{
			ClientID:     "test-client-id",
			ClientSecret: "test-client-secret",
			TokenURL:     "https://localhost:8080/oauth2/token",
		}
		client, err := NewClient(&HTTPClientConfig{
			OAuth2: oauth2Config,
		})
		require.NoError(t, err)

		require.NotNil(t, client.oauth2TokenSource)
	})

	t.Run("WithOAuth2 invalid TLS", func(t *testing.T) {
		oauth2Config := &OAuth2Config{
			ClientID:     "test-client-id",
			ClientSecret: "test-client-secret",
			TokenURL:     "https://localhost:8080/oauth2/token",
			TLSConfig: &receivers.TLSConfig{
				CACertificate: "invalid-ca-cert",
			},
		}
		_, err := NewClient(&HTTPClientConfig{
			OAuth2: oauth2Config,
		})
		require.ErrorIs(t, err, ErrOAuth2TLSConfigInvalid)
	})
}

func TestSendWebhook(t *testing.T) {
	var got *http.Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/error" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("Invalid routing key"))
			return
		}
		got = r
		w.WriteHeader(http.StatusOK)
	}))
	s, err := NewClient(nil, WithUserAgent("TEST"))
	require.NoError(t, err)

	// The method should be either POST or PUT.
	cmd := receivers.SendWebhookSettings{
		HTTPMethod: http.MethodGet,
		URL:        server.URL,
	}
	require.ErrorIs(t, s.SendWebhook(context.Background(), log.NewNopLogger(), &cmd), ErrInvalidMethod)

	// If the method is not specified, it should default to POST.
	// Content type should default to application/json.
	testHeaders := map[string]string{
		"test-header-1": "test-1",
		"test-header-2": "test-2",
		"test-header-3": "test-3",
	}
	cmd = receivers.SendWebhookSettings{
		URL:        server.URL,
		HTTPHeader: testHeaders,
	}
	require.NoError(t, s.SendWebhook(context.Background(), log.NewNopLogger(), &cmd))
	require.Equal(t, http.MethodPost, got.Method)
	require.Equal(t, "application/json", got.Header.Get("Content-Type"))

	// User agent should be correctly set.
	require.Equal(t, "TEST", got.Header.Get("User-Agent"))

	// No basic auth should be set if user and password are not provided.
	_, _, ok := got.BasicAuth()
	require.False(t, ok)

	// Request heders should be set.
	for k, v := range testHeaders {
		require.Equal(t, v, got.Header.Get(k))
	}

	// Basic auth should be correctly set.
	testUser := "test-user"
	testPassword := "test-password"
	cmd = receivers.SendWebhookSettings{
		URL:      server.URL,
		User:     testUser,
		Password: testPassword,
	}

	require.NoError(t, s.SendWebhook(context.Background(), log.NewNopLogger(), &cmd))
	user, password, ok := got.BasicAuth()
	require.True(t, ok)
	require.Equal(t, testUser, user)
	require.Equal(t, testPassword, password)

	// Validation errors should be returned.
	testErr := errors.New("test")
	cmd = receivers.SendWebhookSettings{
		URL:        server.URL,
		Validation: func([]byte, int) error { return testErr },
	}

	require.ErrorIs(t, s.SendWebhook(context.Background(), log.NewNopLogger(), &cmd), testErr)

	// A non-200 status code should cause an error that includes the response body.
	cmd = receivers.SendWebhookSettings{
		URL: server.URL + "/error",
	}
	err = s.SendWebhook(context.Background(), log.NewNopLogger(), &cmd)
	require.Error(t, err)
	require.ErrorContains(t, err, "400 Bad Request")
	require.ErrorContains(t, err, "Invalid routing key")
}

func TestSendWebhookReusesConnections(t *testing.T) {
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

	client, err := NewClient(nil)
	require.NoError(t, err)
	for range 3 {
		require.NoError(t, client.SendWebhook(context.Background(), log.NewNopLogger(), &receivers.SendWebhookSettings{
			URL: server.URL,
		}))
	}

	assert.EqualValues(t, 1, newConnections.Load(), "requests should reuse an idle connection")
}

func TestSendWebhookResponseDrainLimit(t *testing.T) {
	const (
		drainLimit   = int64(32)
		responseSize = 1 << 20
		requestCount = 2
	)

	for _, tc := range []struct {
		name              string
		responseSize      int
		expectedConnCount int32
	}{
		{name: "response within limit is drained and connection reused", responseSize: int(drainLimit) - 1, expectedConnCount: 1},
		{name: "response over limit discards connection", responseSize: responseSize, expectedConnCount: requestCount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var newConnections atomic.Int32
			var requests atomic.Int32
			body := make([]byte, tc.responseSize)
			for i := range body {
				body[i] = 'x'
			}
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				requests.Add(1)
				w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(body)
			}))
			server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
				if state == http.StateNew {
					newConnections.Add(1)
				}
			}
			server.Start()
			defer server.Close()

			client, err := NewClient(nil, WithTransportConfig(TransportConfig{MaxResponseDrainBytes: drainLimit}))
			require.NoError(t, err)
			for range requestCount {
				require.NoError(t, client.SendWebhook(context.Background(), log.NewNopLogger(), &receivers.SendWebhookSettings{
					URL: server.URL,
				}))
			}
			require.EqualValues(t, requestCount, requests.Load())
			assert.Equal(t, tc.expectedConnCount, newConnections.Load())
		})
	}
}

type trackingResponseBody struct {
	remaining []byte
	readErr   error
	closeErr  error
	read      int
	closed    bool
}

func (b *trackingResponseBody) Read(p []byte) (int, error) {
	if len(b.remaining) == 0 {
		if b.readErr != nil {
			return 0, b.readErr
		}
		return 0, io.EOF
	}
	n := copy(p, b.remaining)
	b.remaining = b.remaining[n:]
	b.read += n
	return n, nil
}

func (b *trackingResponseBody) Close() error {
	b.closed = true
	return b.closeErr
}

func TestDrainAndCloseResponseBody(t *testing.T) {
	t.Run("drains to EOF below the cap", func(t *testing.T) {
		body := &trackingResponseBody{remaining: []byte("small")}
		drainAndCloseResponseBody(body, 10, log.NewNopLogger())
		require.Equal(t, len("small"), body.read)
		require.True(t, body.closed)
	})

	t.Run("stops at the cap", func(t *testing.T) {
		body := &trackingResponseBody{remaining: []byte(strings.Repeat("x", 10))}
		drainAndCloseResponseBody(body, 4, log.NewNopLogger())
		require.Equal(t, 4, body.read)
		require.True(t, body.closed)
	})

	t.Run("logs read and close errors", func(t *testing.T) {
		body := &trackingResponseBody{
			readErr:  errors.New("read failed"),
			closeErr: errors.New("close failed"),
		}
		drainAndCloseResponseBody(body, 4, log.NewNopLogger())
		require.True(t, body.closed)
	})
}

func TestSendWebhookReusesConnectionsWithTLSConfig(t *testing.T) {
	var newConnections atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			newConnections.Add(1)
		}
	}
	server.StartTLS()
	defer server.Close()

	client, err := NewClient(nil)
	require.NoError(t, err)
	tlsConfig := &tls.Config{InsecureSkipVerify: true} // Test server uses a self-signed certificate.
	for range 3 {
		require.NoError(t, client.SendWebhook(context.Background(), log.NewNopLogger(), &receivers.SendWebhookSettings{
			URL:       server.URL,
			TLSConfig: tlsConfig,
		}))
	}

	assert.EqualValues(t, 1, newConnections.Load(), "requests with the same TLS config should reuse an idle connection")
}

func TestForkedSenderFailureReason(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	client, err := NewClient(nil)
	require.NoError(t, err)
	sender := NewForkedSender(client)
	validationErr := errors.New("unavailable")

	for _, tc := range []struct {
		name     string
		validate func([]byte, int) error
		want     string
	}{
		{"status", nil, "webhook response status 503 Service Unavailable"},
		{"validation", func([]byte, int) error { return validationErr }, "webhook failed validation: unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := sender.SendWebhook(t.Context(), log.NewNopLogger(), &receivers.SendWebhookSettings{
				URL: server.URL, HTTPMethod: http.MethodGet, Validation: tc.validate,
			})
			require.EqualError(t, err, tc.want)
			if tc.validate != nil {
				require.ErrorIs(t, err, validationErr)
			}
			var failure *notify.ErrorWithReason
			require.ErrorAs(t, err, &failure)
			require.Equal(t, notify.ServerErrorReason, failure.Reason)
		})
	}
}

func TestForkedSenderReusesConnections(t *testing.T) {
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

	client, err := NewClient(nil)
	require.NoError(t, err)
	sender := NewForkedSender(client)
	for range 3 {
		require.NoError(t, sender.SendWebhook(context.Background(), log.NewNopLogger(), &receivers.SendWebhookSettings{
			URL:        server.URL,
			HTTPMethod: http.MethodGet,
		}))
	}

	assert.EqualValues(t, 1, newConnections.Load(), "GET requests should reuse an idle connection")
}

func TestSendWebhookHMAC(t *testing.T) {
	var capturedRequest *http.Request

	initServer := func(serverType func(http.Handler) *httptest.Server) *httptest.Server {
		capturedRequest = nil
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			capturedRequest = r
			w.WriteHeader(http.StatusOK)
		})
		server := serverType(handler)
		return server
	}

	t.Run("with plain HTTP", func(t *testing.T) {
		server := initServer(httptest.NewServer)
		defer server.Close()

		client, err := NewClient(nil)
		require.NoError(t, err)
		webhook := &receivers.SendWebhookSettings{
			URL:        server.URL,
			Body:       "test-body",
			HTTPMethod: http.MethodPost,
			HMACConfig: &receivers.HMACConfig{
				Secret:          "test-secret",
				Header:          "X-Custom-HMAC",
				TimestampHeader: "X-Custom-Timestamp",
			},
		}

		err = client.SendWebhook(context.Background(), log.NewNopLogger(), webhook)
		require.NoError(t, err)

		require.NotNil(t, capturedRequest)
		require.NotEmpty(t, capturedRequest.Header.Get("X-Custom-HMAC"))
		timestamp := capturedRequest.Header.Get("X-Custom-Timestamp")
		require.NotEmpty(t, timestamp)
	})

	t.Run("with TLS", func(t *testing.T) {
		server := initServer(httptest.NewTLSServer)
		defer server.Close()

		tlsConfig := &receivers.TLSConfig{
			InsecureSkipVerify: true,
		}
		cfg, err := tlsConfig.ToCryptoTLSConfig()
		require.NoError(t, err)

		client, err := NewClient(nil)
		require.NoError(t, err)
		webhook := &receivers.SendWebhookSettings{
			URL:        server.URL,
			Body:       "test-body",
			HTTPMethod: http.MethodPost,
			TLSConfig:  cfg,
			HMACConfig: &receivers.HMACConfig{
				Secret:          "test-secret",
				Header:          "X-Custom-HMAC",
				TimestampHeader: "X-Custom-Timestamp",
			},
		}

		err = client.SendWebhook(context.Background(), log.NewNopLogger(), webhook)
		require.NoError(t, err)

		require.NotNil(t, capturedRequest)
		require.NotEmpty(t, capturedRequest.Header.Get("X-Custom-HMAC"))
		timestamp := capturedRequest.Header.Get("X-Custom-Timestamp")
		require.NotEmpty(t, timestamp)
	})
}

func TestSendWebhookOAuth2(t *testing.T) {
	type oauth2Response struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}

	customDialError := fmt.Errorf("custom dial function error")
	tcs := []struct {
		name            string
		oauth2Config    OAuth2Config // TokenURL is added dynamically in the test.
		otherClientOpts []ClientOption
		oauth2Response  oauth2Response

		expOAuth2AuthHeaders   http.Header
		expOAuth2RequestValues url.Values
		expClientError         error
		expOAuthError          error
		expProxyRequests       bool
	}{
		{
			name: "valid simple OAuth2 config",
			oauth2Config: OAuth2Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
			},
			oauth2Response: oauth2Response{
				AccessToken: "12345",
				TokenType:   "Bearer",
			},

			expOAuth2RequestValues: url.Values{
				"grant_type": []string{"client_credentials"},
			},
			expOAuth2AuthHeaders: http.Header{
				"Authorization": []string{GetBasicAuthHeader("test-client-id", "test-client-secret")},
			},
		},
		{
			name: "client with useragent should use in oauth2 request",
			oauth2Config: OAuth2Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
			},
			otherClientOpts: []ClientOption{WithUserAgent("TEST")},
			oauth2Response: oauth2Response{
				AccessToken: "12345",
				TokenType:   "Bearer",
			},

			expOAuth2RequestValues: url.Values{
				"grant_type": []string{"client_credentials"},
			},
			expOAuth2AuthHeaders: http.Header{
				"Authorization": []string{GetBasicAuthHeader("test-client-id", "test-client-secret")},
				"User-Agent":    []string{"TEST"},
			},
		},
		{
			name: "valid with scopes",
			oauth2Config: OAuth2Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				Scopes:       []string{"scope1", "scope2"},
			},
			oauth2Response: oauth2Response{
				AccessToken: "12345",
				TokenType:   "Bearer",
			},

			expOAuth2RequestValues: url.Values{
				"grant_type": []string{"client_credentials"},
				"scope":      []string{"scope1 scope2"},
			},
			expOAuth2AuthHeaders: http.Header{
				"Authorization": []string{GetBasicAuthHeader("test-client-id", "test-client-secret")},
			},
		},
		{
			name: "valid with endpoint params",
			oauth2Config: OAuth2Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				EndpointParams: map[string]string{
					"audience": "test-audience",
				},
			},
			oauth2Response: oauth2Response{
				AccessToken: "12345",
				TokenType:   "Bearer",
			},

			expOAuth2RequestValues: url.Values{
				"grant_type": []string{"client_credentials"},
				"audience":   []string{"test-audience"},
			},
			expOAuth2AuthHeaders: http.Header{
				"Authorization": []string{GetBasicAuthHeader("test-client-id", "test-client-secret")},
			},
		},
		{
			name: "valid with scopes and endpoint params",
			oauth2Config: OAuth2Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				Scopes:       []string{"scope1", "scope2"},
				EndpointParams: map[string]string{
					"audience": "test-audience",
				},
			},
			oauth2Response: oauth2Response{
				AccessToken: "12345",
				TokenType:   "Bearer",
			},

			expOAuth2RequestValues: url.Values{
				"grant_type": []string{"client_credentials"},
				"audience":   []string{"test-audience"},
				"scope":      []string{"scope1 scope2"},
			},
			expOAuth2AuthHeaders: http.Header{
				"Authorization": []string{GetBasicAuthHeader("test-client-id", "test-client-secret")},
			},
		},
		{
			name: "invalid OAuth2 - client id",
			oauth2Config: OAuth2Config{
				ClientSecret: "test-client-secret",
			},
			expClientError: ErrOAuth2ClientIDRequired,
		},
		{
			name: "invalid OAuth2 - client secret",
			oauth2Config: OAuth2Config{
				ClientID: "test-client-id",
			},
			expClientError: ErrOAuth2ClientSecretRequired,
		},
		{
			name: "invalid OAuth2 - tlsConfig",
			oauth2Config: OAuth2Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				TLSConfig: &receivers.TLSConfig{
					CACertificate: "invalid-ca-cert",
				},
			},
			expClientError: ErrOAuth2TLSConfigInvalid,
		},
		{
			name: "client with custom dialer should use in oauth2 request",
			oauth2Config: OAuth2Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
			},
			otherClientOpts: []ClientOption{
				WithDialer(net.Dialer{
					// Override the Resolver so that configurations with invalid hostnames also return
					// "custom dial function error" instead of "no such host".
					Resolver: &net.Resolver{
						Dial: func(_ context.Context, _, _ string) (net.Conn, error) {
							return nil, customDialError
						},
					},
					Control: func(_, _ string, _ syscall.RawConn) error {
						return customDialError
					},
				}),
			},
			oauth2Response: oauth2Response{
				AccessToken: "12345",
				TokenType:   "Bearer",
			},

			expOAuth2RequestValues: url.Values{
				"grant_type": []string{"client_credentials"},
			},
			expOAuth2AuthHeaders: http.Header{
				"Authorization": []string{GetBasicAuthHeader("test-client-id", "test-client-secret")},
			},
			expOAuthError: customDialError,
		},
		{
			name: "proxy in OAuth2 config",
			oauth2Config: OAuth2Config{
				ClientID:     "test-client-id",
				ClientSecret: "test-client-secret",
				ProxyConfig: &ProxyConfig{
					ProxyURL: MustURL("http://<server>.com"), // This will be replaced with the test server URL.
				},
			},
			oauth2Response: oauth2Response{
				AccessToken: "12345",
				TokenType:   "Bearer",
			},

			expOAuth2RequestValues: url.Values{
				"grant_type": []string{"client_credentials"},
			},
			expOAuth2AuthHeaders: http.Header{
				"Authorization": []string{GetBasicAuthHeader("test-client-id", "test-client-secret")},
			},
			expProxyRequests: true,
		},
	}
	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			oathRequestCnt := 0
			oauthHandler := func(w http.ResponseWriter, r *http.Request) {
				oathRequestCnt++

				for k := range tc.expOAuth2AuthHeaders {
					assert.Equalf(t, tc.expOAuth2AuthHeaders.Get(k), r.Header.Get(k), "expected OAuth2 request header %s to match, got: %v", k, r.Header.Get(k))
				}

				err := r.ParseForm()
				assert.NoError(t, err, "expected no error parsing form")

				assert.Equalf(t, tc.expOAuth2RequestValues, r.Form, "expected OAuth2 request values to match, got: %v", r.Form)

				res, _ := json.Marshal(tc.oauth2Response)
				w.Header().Add("Content-Type", "application/json")
				_, _ = w.Write(res)
			}

			oauth2Server := httptest.NewServer(http.HandlerFunc(oauthHandler))
			defer oauth2Server.Close()
			tokenURL := oauth2Server.URL + "/oauth2/token"

			proxyRequestCnt := 0
			proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				proxyRequestCnt++
				// Verify this is a proxy request.
				assert.Equal(t, tokenURL, r.RequestURI, "expected request to be sent to oauth server")

				// Simulate forwarding the request to the OAuth2 handler.
				oauthHandler(w, r)
			}))
			defer proxyServer.Close()

			webhookRequestCnt := 0
			webhookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				webhookRequestCnt++
				assert.Equalf(t, tc.oauth2Response.TokenType+" "+tc.oauth2Response.AccessToken, r.Header.Get("Authorization"),
					"expected Authorization header from Access Token to match, got: %s", r.Header.Get("Authorization"))
				w.WriteHeader(http.StatusOK)
			}))
			defer webhookServer.Close()

			oauthConfig := tc.oauth2Config
			oauthConfig.TokenURL = tokenURL

			if oauthConfig.ProxyConfig != nil {
				oauthConfig.ProxyConfig.ProxyURL = MustURL(proxyServer.URL)
			}
			expectedProxyRequestCnt := 0
			if tc.expProxyRequests {
				expectedProxyRequestCnt = 1
			}

			client, err := NewClient(&HTTPClientConfig{OAuth2: &oauthConfig}, tc.otherClientOpts...)
			if tc.expClientError != nil {
				assert.ErrorIs(t, err, tc.expClientError, "expected client creation error to match")
				return
			}
			require.NoError(t, err, "expected no error creating client")

			err = client.SendWebhook(context.Background(), log.NewNopLogger(), &receivers.SendWebhookSettings{
				URL:        webhookServer.URL,
				Body:       "test-body",
				HTTPMethod: http.MethodPost,
			})
			if tc.expOAuthError != nil {
				assert.Equal(t, 0, proxyRequestCnt, "expected %d Proxy request to be sent, got: %d", 0, oathRequestCnt)
				assert.Equal(t, 0, oathRequestCnt, "expected %d OAuth2 request to be sent, got: %d", 0, oathRequestCnt)
				assert.Equal(t, 0, webhookRequestCnt, "expected %d webhook request to be sent, got: %d", 0, webhookRequestCnt)
				assert.ErrorIs(t, err, tc.expOAuthError, "expected error to match")
				return
			}
			assert.Equal(t, expectedProxyRequestCnt, proxyRequestCnt, "expected %d proxy request to be sent, got: %d", expectedProxyRequestCnt, proxyRequestCnt)
			assert.Equal(t, 1, oathRequestCnt, "expected %d OAuth2 request to be sent, got: %d", 1, oathRequestCnt)
			assert.Equal(t, 1, webhookRequestCnt, "expected %d webhook request to be sent, got: %d", 1, webhookRequestCnt)
			assert.NoError(t, err, "expected no error")

			// Check that the OAuth2 request is sent only once, and the token is reused.
			_ = client.SendWebhook(context.Background(), log.NewNopLogger(), &receivers.SendWebhookSettings{
				URL:        webhookServer.URL,
				Body:       "test-body",
				HTTPMethod: http.MethodPost,
			})
			assert.Equal(t, expectedProxyRequestCnt, proxyRequestCnt, "expected %d proxy request to be sent, got: %d", expectedProxyRequestCnt, proxyRequestCnt)
			assert.Equal(t, 1, oathRequestCnt, "expected %d OAuth2 request to be sent, got: %d", 1, oathRequestCnt)
			assert.Equal(t, 2, webhookRequestCnt, "expected %d webhook request to be sent, got: %d", 2, webhookRequestCnt)
		})
	}
}

func TestToHTTPClientOption(t *testing.T) {
	// This test guards against adding fields without considering their support in the upstream conversion.
	t.Run("empty converts to empty", func(t *testing.T) {
		require.Empty(t, ToHTTPClientOption())
		require.Empty(t, ToHTTPClientOption(nil))
	})

	var f ClientOption = func(configuration *clientConfiguration) {
		configuration.userAgent = "test"
		configuration.dialer = net.Dialer{Timeout: 5 * time.Second}
		configuration.customDialer = true
	}
	actual := ToHTTPClientOption(f)
	require.Len(t, actual, 2)

	// Verify number of fields using reflection
	tp := reflect.TypeOf(clientConfiguration{})
	// transport is intentionally local to clients created by this package. The Prometheus HTTPClientOption API
	// does not expose the pool limits, so it cannot be propagated to upstream integrations.
	require.Equalf(t, 4, tp.NumField(), "Review support for every client configuration field in upstream integrations")
}

func TestRedactError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "nil error returns empty string",
			err:  nil,
			want: "",
		},
		{
			name: "url.Error redacts the whole URL, incl. path token",
			err:  &url.Error{Op: "Post", URL: "https://hooks.slack.com/services/T00/B00/XXXXTOKEN", Err: errors.New("dial tcp: i/o timeout")},
			want: `Post "<redacted>": dial tcp: i/o timeout`,
		},
		{
			name: "wrapped url.Error is redacted and keeps outer context",
			err:  fmt.Errorf("send failed: %w", &url.Error{Op: "Post", URL: "https://secret.example.com/x", Err: errors.New("EOF")}),
			want: `send failed: Post "<redacted>": EOF`,
		},
		{
			name: "non-url error passes through unchanged",
			err:  errors.New("connection refused"),
			want: "connection refused",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, RedactError(tc.err))
		})
	}
}

// TestRedactError_DoesNotMutate guards against regressing to a mutating
// implementation: the notification error is shared with concurrent readers, so
// RedactError must not modify the underlying *url.Error in place.
func TestRedactError_DoesNotMutate(t *testing.T) {
	const original = "https://hooks.slack.com/services/T00/B00/XXXXTOKEN"
	ue := &url.Error{Op: "Post", URL: original, Err: errors.New("EOF")}

	got := RedactError(ue)

	assert.Equal(t, `Post "<redacted>": EOF`, got)
	assert.Equal(t, original, ue.URL, "RedactError must not mutate the shared *url.Error")
}
