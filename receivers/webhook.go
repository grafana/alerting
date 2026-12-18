package receivers

import (
	"context"
	"crypto/tls"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/notify"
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

// NewWebhookError classifies an HTTP failure for Alertmanager while preserving
// the original response or validation error for callers.
func NewWebhookError(statusCode int, err error) error {
	return webhookError{notify.NewErrorWithReason(notify.GetFailureReasonFromStatusCode(statusCode), err)}
}

type webhookError struct {
	*notify.ErrorWithReason
}

// ErrorWithReason does not unwrap its cause. Expose both to errors.Is and errors.As.
func (e webhookError) Unwrap() []error {
	return []error{e.ErrorWithReason, e.Err}
}
