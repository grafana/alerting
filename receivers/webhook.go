package receivers

import (
	"context"
	"crypto/tls"
	"fmt"

	"github.com/go-kit/log"
)

type SendWebhookSettings struct {
	URL         string
	User        string
	Password    string
	Body        string
	HTTPMethod  string
	HTTPHeader  map[string]string
	ContentType string

	// Validation is a function that will validate the response body and statusCode of the webhook. Any returned error will cause the webhook request to be considered failed.
	// This can be useful when a webhook service communicates failures in creative ways, such as using the response body instead of the status code.
	Validation func(body []byte, statusCode int) error
	TLSConfig  *tls.Config
	HMACConfig *HMACConfig
}

type WebhookSender interface {
	SendWebhook(ctx context.Context, l log.Logger, cmd *SendWebhookSettings) error
}

// WebhookStatusError is returned by SendWebhook when the response has a non-2xx status code,
// so that callers can decide from the status code and body whether to retry.
type WebhookStatusError struct {
	StatusCode int
	Status     string
	Body       []byte
}

func (e *WebhookStatusError) Error() string {
	return fmt.Sprintf("webhook response status %v: %s", e.Status, string(e.Body))
}
