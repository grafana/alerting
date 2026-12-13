package http

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/benbjohnson/clock"
	"github.com/go-kit/log"
	"github.com/go-kit/log/level"
	"golang.org/x/oauth2"

	commoncfg "github.com/prometheus/common/config"

	"github.com/grafana/alerting/receivers"
)

const maxErrorResponseSize = 1024

var ErrInvalidMethod = errors.New("webhook only supports HTTP methods PUT or POST")

type clientConfiguration struct {
	userAgent    string
	dialer       net.Dialer // We use Dialer here instead of DialContext as our mqtt client doesn't support DialContext.
	customDialer bool
	transport    TransportConfig
}

// defaultDialTimeout is the default timeout for the dialer, 30 seconds to match http.DefaultTransport.
const defaultDialTimeout = 30 * time.Second

type Client struct {
	cfg               clientConfiguration
	httpClient        *http.Client
	oauth2TokenSource oauth2.TokenSource
	tlsClientMu       sync.Mutex
	tlsClientConfig   *tls.Config
	tlsClient         *http.Client
}

func NewClient(httpClientConfig *HTTPClientConfig, opts ...ClientOption) (*Client, error) {
	cfg := clientConfiguration{
		userAgent: "Grafana",
		dialer:    net.Dialer{},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.dialer.Timeout == 0 {
		// Mostly defensive to ensure that timeout semantics don't change when given a custom dialer without a timeout.
		cfg.dialer.Timeout = defaultDialTimeout
	}
	if err := cfg.transport.Validate(); err != nil {
		return nil, err
	}

	client := &Client{
		cfg:        cfg,
		httpClient: NewTLSClient(nil, cfg.dialer.DialContext, cfg.transport),
	}

	if httpClientConfig != nil && httpClientConfig.OAuth2 != nil {
		if err := ValidateOAuth2Config(httpClientConfig.OAuth2); err != nil {
			return nil, fmt.Errorf("invalid OAuth2 configuration: %w", err)
		}
		// If the user has provided an OAuth2 config, we need to prepare the OAuth2 token source. This needs to
		// be stored outside of the request so that the token expiration/re-use will work as expected.
		tokenSource, err := NewOAuth2TokenSource(*httpClientConfig.OAuth2, cfg)
		if err != nil {
			return nil, err
		}
		client.oauth2TokenSource = tokenSource
	}

	return client, nil
}

// clientForTLSConfig returns a client whose transport can be reused across
// requests with the same TLS configuration. Custom TLS settings are scoped to
// this Client, which is created per integration.
func (c *Client) clientForTLSConfig(tlsConfig *tls.Config) *http.Client {
	if tlsConfig == nil {
		return c.httpClient
	}

	c.tlsClientMu.Lock()
	defer c.tlsClientMu.Unlock()

	if c.tlsClient != nil && c.tlsClientConfig == tlsConfig {
		return c.tlsClient
	}
	if c.tlsClient != nil {
		c.tlsClient.CloseIdleConnections()
	}
	c.tlsClientConfig = tlsConfig
	c.tlsClient = NewTLSClient(tlsConfig, c.cfg.dialer.DialContext, c.cfg.transport)
	return c.tlsClient
}

type ClientOption func(*clientConfiguration)

func WithUserAgent(userAgent string) ClientOption {
	return func(c *clientConfiguration) {
		c.userAgent = userAgent
	}
}

// WithTransportConfig configures connection pool limits for notifier HTTP clients.
func WithTransportConfig(config TransportConfig) ClientOption {
	return func(c *clientConfiguration) {
		c.transport = config
	}
}

func WithDialer(dialer net.Dialer) ClientOption {
	return func(c *clientConfiguration) {
		c.dialer = dialer
		c.customDialer = true
	}
}

func ToHTTPClientOption(option ...ClientOption) []commoncfg.HTTPClientOption {
	cfg := clientConfiguration{}
	for _, opt := range option {
		if opt == nil {
			continue
		}
		opt(&cfg)
	}
	result := make([]commoncfg.HTTPClientOption, 0, len(option))
	if cfg.userAgent != "" {
		result = append(result, commoncfg.WithUserAgent(cfg.userAgent))
	}
	if cfg.customDialer {
		result = append(result, commoncfg.WithDialContextFunc(cfg.dialer.DialContext))
	}
	return result
}

func (ns *Client) SendWebhook(ctx context.Context, l log.Logger, webhook *receivers.SendWebhookSettings) error {
	// This method was moved from https://github.com/grafana/grafana/blob/71d04a326be9578e2d678f23c1efa61768e0541f/pkg/services/notifications/webhook.go#L38
	if webhook.HTTPMethod == "" {
		webhook.HTTPMethod = http.MethodPost
	}
	level.Debug(l).Log("msg", "sending webhook", "url", webhook.URL, "http method", webhook.HTTPMethod)

	if webhook.HTTPMethod != http.MethodPost && webhook.HTTPMethod != http.MethodPut {
		return fmt.Errorf("%w: %s", ErrInvalidMethod, webhook.HTTPMethod)
	}

	request, err := http.NewRequestWithContext(ctx, webhook.HTTPMethod, webhook.URL, bytes.NewReader([]byte(webhook.Body)))
	if err != nil {
		return err
	}
	url, err := url.Parse(webhook.URL)
	if err != nil {
		// Should not be possible - NewRequestWithContext should also err if the URL is bad.
		return err
	}

	if webhook.ContentType == "" {
		webhook.ContentType = "application/json"
	}

	request.Header.Set("Content-Type", webhook.ContentType)
	request.Header.Set("User-Agent", ns.cfg.userAgent)

	if webhook.User != "" && webhook.Password != "" {
		request.Header.Set("Authorization", GetBasicAuthHeader(webhook.User, webhook.Password))
	}

	for k, v := range webhook.HTTPHeader {
		request.Header.Set(k, v)
	}

	client := ns.clientForTLSConfig(webhook.TLSConfig)
	transport := client.Transport

	// Wrapped first so that it runs last, after round trippers below have added their
	// credentials to the request. Ex. OAuth2 round tripper adds the header to every hop of a
	// redirect chain, so without this the access token would be sent to whatever host the webhook
	// redirects to.
	transport = newSensitiveHeaderStrippingRoundTripper(transport)

	if webhook.HMACConfig != nil {
		level.Debug(l).Log("msg", "Adding HMAC roundtripper to client")
		transport, err = NewHMACRoundTripper(
			transport,
			clock.New(),
			webhook.HMACConfig.Secret,
			webhook.HMACConfig.Header,
			webhook.HMACConfig.TimestampHeader,
		)
		if err != nil {
			level.Error(l).Log("msg", "Failed to add HMAC roundtripper to client", "err", err)
			return err
		}
	}

	if ns.oauth2TokenSource != nil {
		level.Debug(l).Log("msg", "Adding OAuth2 roundtripper to client")
		transport = NewOAuth2RoundTripper(ns.oauth2TokenSource, transport)
	}
	clientCopy := *client
	clientCopy.Transport = transport
	client = &clientCopy

	resp, err := client.Do(request)
	if err != nil {
		return RedactURL(err)
	}
	defer func() {
		drainAndCloseResponseBody(resp.Body, ns.cfg.transport.withDefaults().MaxResponseDrainBytes, l)
	}()

	if resp.StatusCode/100 == 2 {
		if webhook.Validation != nil {
			// Some integrations can return 2xx status codes but error responses.
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return err
			}
			if err := webhook.Validation(body, resp.StatusCode); err != nil {
				level.Debug(l).Log("msg", "Webhook failed validation", "url", url.Redacted(), "status_code", resp.Status, "body", string(body), "err", err)
				return fmt.Errorf("webhook failed validation: %w", err)
			}
		}
		level.Debug(l).Log("msg", "Webhook succeeded", "url", url.Redacted(), "status_code", resp.Status)
		return nil
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorResponseSize))
	if err != nil {
		return err
	}
	level.Debug(l).Log("msg", "Webhook failed", "url", url.Redacted(), "status_code", resp.Status, "body", string(body))
	err = fmt.Errorf("webhook response status %v: %s", resp.Status, string(body))
	return receivers.NewWebhookError(resp.StatusCode, err)
}

func drainAndCloseResponseBody(body io.ReadCloser, maxBytes int64, l log.Logger) {
	// Reading to EOF lets net/http reuse the connection; cap the discarded bytes so a large or endless
	// response from an external service cannot keep notification delivery busy indefinitely.
	if _, err := io.CopyN(io.Discard, body, maxBytes); err != nil && !errors.Is(err, io.EOF) {
		level.Warn(l).Log("msg", "Failed to drain response body", "err", err)
	}
	if err := body.Close(); err != nil {
		level.Warn(l).Log("msg", "Failed to close response body", "err", err)
	}
}

// RedactURL removes the URL part from an error of *url.Error type.
// It modifies and returns the first matching error, discarding outer wrappers.
func RedactURL(err error) error {
	var e *url.Error
	if !errors.As(err, &e) {
		return err
	}
	e.URL = "<redacted>"
	return e
}

// RedactError returns err as a string with any embedded request URL redacted,
// for persisting to notification history. It preserves any outer context
// wrapping an embedded *url.Error and does not mutate err, which may be shared
// with concurrent readers. Returns "" for nil.
func RedactError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) {
		redacted := *ue
		redacted.URL = "<redacted>"
		// Replace the url.Error's rendering within the full message so any
		// outer wrapper context is retained. If the wrapper renders the inner
		// error differently (e.g. quoted/escaped), fall back to redacting the
		// raw URL string to avoid leaking secrets.
		origMsg := msg
		origUE := ue.Error()
		msg = strings.Replace(msg, origUE, redacted.Error(), 1)
		if msg == origMsg && ue.URL != "" {
			msg = strings.ReplaceAll(origMsg, ue.URL, "<redacted>")
		}
	}
	return msg
}

func GetBasicAuthHeader(user string, password string) string {
	var userAndPass = user + ":" + password
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(userAndPass))
}
