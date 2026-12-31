package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-kit/log"
	"github.com/go-kit/log/level"
	"github.com/prometheus/alertmanager/types"

	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/templates"
)

var (
	// APIURL is the Faraz SMS simple SMS endpoint. Public so integration tests can override it.
	APIURL = "https://api.farazsms.com/ws/v1/sms/simple"
)

type smsPayload struct {
	LineNumber   string   `json:"line_number"`
	Text         string   `json:"text"`
	Recipients   []string `json:"recipients"`
	NumberFormat string   `json:"number_format"`
}

// Notifier sends alert notifications to Faraz SMS.
type Notifier struct {
	*receivers.Base
	ns       receivers.WebhookSender
	tmpl     *templates.Template
	settings Config
}

func New(cfg Config, meta receivers.Metadata, template *templates.Template, sender receivers.WebhookSender, logger log.Logger) *Notifier {
	return &Notifier{
		Base:     receivers.NewBase(meta, logger),
		ns:       sender,
		tmpl:     template,
		settings: cfg,
	}
}

// Notify sends an alert notification via Faraz SMS.
func (fn *Notifier) Notify(ctx context.Context, as ...*types.Alert) (bool, error) {
	l := fn.GetLogger(ctx)
	recipients := fn.settings.ParsedRecipients()
	level.Debug(l).Log("msg", "sending Faraz SMS alert notification", "line_number", fn.settings.LineNumber, "recipients_count", len(recipients))

	payload := smsPayload{
		LineNumber:   fn.settings.LineNumber,
		Text:         fn.buildMessage(ctx, l, as...),
		Recipients:   recipients,
		NumberFormat: fn.settings.NumberFormat,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return false, fmt.Errorf("failed to marshal Faraz SMS payload: %w", err)
	}

	cmd := &receivers.SendWebhookSettings{
		URL:        APIURL,
		Body:       string(body),
		HTTPMethod: "POST",
		HTTPHeader: map[string]string{
			"Content-Type": "application/json",
			"Api-Key":      fn.settings.APIKey,
		},
	}

	if err := fn.ns.SendWebhook(ctx, l, cmd); err != nil {
		level.Error(l).Log("msg", "failed to send Faraz SMS notification", "err", err)
		return false, err
	}

	return true, nil
}

func (fn *Notifier) SendResolved() bool {
	return !fn.GetDisableResolveMessage()
}

func (fn *Notifier) buildMessage(ctx context.Context, l log.Logger, as ...*types.Alert) string {
	var tmplErr error
	tmpl, data := templates.TmplText(ctx, fn.tmpl, as, l, &tmplErr)

	receivers.ApplyExtraData(ctx, data.Alerts)

	title := strings.TrimSpace(tmpl(fn.settings.Title))
	body := strings.TrimSpace(tmpl(fn.settings.Message))

	if tmplErr != nil {
		level.Warn(l).Log("msg", "failed to template Faraz SMS message", "err", tmplErr.Error())
	}

	if title != "" && body != "" {
		return title + "\n" + body
	}
	if title != "" {
		return title
	}
	return body
}
