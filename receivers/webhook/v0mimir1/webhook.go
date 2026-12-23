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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-kit/log"
	commoncfg "github.com/prometheus/common/config"

	amcommoncfg "github.com/prometheus/alertmanager/config/common"
	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/template"
	"github.com/prometheus/alertmanager/tracing"
	"github.com/prometheus/alertmanager/types"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/logging"
)

// Notifier implements a Notifier for generic webhooks.
type Notifier struct {
	conf    *Config
	tmpl    *template.Template
	logger  log.Logger
	client  *http.Client
	retrier *notify.Retrier
}

// New returns a new Webhook.
func New(conf *Config, t *template.Template, l log.Logger, httpOpts ...commoncfg.HTTPClientOption) (*Notifier, error) {
	client, err := httpcfg.NewClientFromConfig(conf.HTTPConfig, "webhook", httpOpts...)
	if err != nil {
		return nil, err
	}

	// instrument for tracing
	client.Transport = tracing.Transport(client.Transport)

	return &Notifier{
		conf:   conf,
		tmpl:   t,
		logger: l,
		client: client,
		// Webhooks are assumed to respond with 2xx response codes on a successful
		// request and 5xx response codes are assumed to be recoverable.
		retrier: &notify.Retrier{},
	}, nil
}

// Message defines the JSON object send to webhook endpoints.
type Message struct {
	*template.Data

	// The protocol version.
	Version         string `json:"version"`
	GroupKey        string `json:"groupKey"`
	TruncatedAlerts uint64 `json:"truncatedAlerts"`
}

func truncateAlerts(maxAlerts uint64, alerts []*types.Alert) ([]*types.Alert, uint64) {
	if maxAlerts != 0 && uint64(len(alerts)) > maxAlerts {
		return alerts[:maxAlerts], uint64(len(alerts)) - maxAlerts
	}

	return alerts, 0
}

func (n *Notifier) SendResolved() bool { return n.conf.SendResolved() }

// Notify implements the Notifier interface.
func (n *Notifier) Notify(ctx context.Context, alerts ...*types.Alert) (bool, error) {
	alerts, numTruncated := truncateAlerts(n.conf.MaxAlerts, alerts)
	logger := logging.NewSlogLogger(n.logger)
	data := notify.GetTemplateData(ctx, n.tmpl, alerts, logger)

	groupKey, err := notify.ExtractGroupKey(ctx)
	if err != nil {
		return false, err
	}

	logger = logger.With("group_key", groupKey)
	logger.Debug("extracted group key")

	msg := &Message{
		Version:         "4",
		Data:            data,
		GroupKey:        groupKey.String(),
		TruncatedAlerts: numTruncated,
	}

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(msg); err != nil {
		return false, err
	}

	// Override the payload if a custom one is configured.
	if n.conf.Payload != nil && n.conf.Payload.Value != nil {
		buf, err = n.renderPayload(msg)
		if err != nil {
			return false, fmt.Errorf("failed to render custom payload: %w", err)
		}
	}

	url := n.conf.URL.String()
	if strings.Contains(url, "{{") {
		var tmplErr error
		tmpl := notify.TmplText(n.tmpl, data, &tmplErr)
		url = tmpl(url)
		if tmplErr != nil {
			return false, errors.New("failed to template webhook URL")
		}
		if url == "" {
			return false, errors.New("webhook URL is empty after templating")
		}
		if _, err := amcommoncfg.ParseURL(url); err != nil {
			return false, errors.New("invalid webhook URL after templating")
		}
	}

	if n.conf.Timeout > 0 {
		postCtx, cancel := context.WithTimeoutCause(ctx, time.Duration(n.conf.Timeout), fmt.Errorf("configured webhook timeout reached (%s)", n.conf.Timeout))
		defer cancel()
		ctx = postCtx
	}

	resp, err := notify.PostJSON(ctx, n.client, url, &buf) //nolint:bodyclose
	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("%w: %w", err, context.Cause(ctx))
		}
		return true, notify.RedactURL(err)
	}
	defer notify.Drain(resp)

	shouldRetry, err := n.retrier.Check(resp.StatusCode, resp.Body)
	if err != nil {
		return shouldRetry, notify.NewErrorWithReason(notify.GetFailureReasonFromStatusCode(resp.StatusCode), err)
	}
	return shouldRetry, err
}

func (n *Notifier) renderPayload(
	data *Message,
) (bytes.Buffer, error) {
	var (
		tmplTextErr  error
		tmplText     = notify.TmplText(n.tmpl, data.Data, &tmplTextErr)
		tmplTextFunc = func(tmpl string) (string, error) {
			return tmplText(tmpl), tmplTextErr
		}
	)
	var err error
	rendered, err := template.DeepCopyWithTemplate(n.conf.Payload.Value, tmplTextFunc)
	if err != nil {
		return bytes.Buffer{}, err
	}

	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(rendered); err != nil {
		return bytes.Buffer{}, err
	}
	return buf, nil
}
