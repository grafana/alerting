package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-kit/log"
	"github.com/go-kit/log/level"
	"github.com/prometheus/alertmanager/notify"
	"github.com/prometheus/alertmanager/types"
	"golang.org/x/net/html"
	"gopkg.in/telebot.v3"

	"github.com/grafana/alerting/images"
	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/templates"
)

var (
	// APIURL of where the notification payload is sent. It is public to be overridable in integration tests.
	APIURL = "https://api.telegram.org/bot%s/%s"
)

// Telegram supports 4096 chars max - from https://limits.tginfo.me/en.
const telegramMaxMessageLenRunes = 4096
const telegramMaxCaptionLenRunes = 1024

// Notifier is responsible for sending
// alert notifications to Telegram.
// It uses two API endpoints
// - https://core.telegram.org/bots/api#sendphoto for sending images (only if alerts contain references to them)
// - https://core.telegram.org/bots/api#sendmessage for sending text message
type Notifier struct {
	*receivers.Base
	images   images.Provider
	ns       receivers.WebhookSender
	tmpl     *templates.Template
	settings Config
}

// New is the constructor for the Telegram notifier
func New(cfg Config, meta receivers.Metadata, template *templates.Template, sender receivers.WebhookSender, images images.Provider, logger log.Logger) *Notifier {
	return &Notifier{
		Base:     receivers.NewBase(meta, logger),
		tmpl:     template,
		images:   images,
		ns:       sender,
		settings: cfg,
	}
}

// Notify send an alert notification to Telegram.
func (tn *Notifier) Notify(ctx context.Context, as ...*types.Alert) (bool, error) {
	l := tn.GetLogger(ctx)

	if tn.settings.SendMessageAsCaption {
		return tn.notifyWithCaption(ctx, l, as)
	}

	// Create the cmd for sendMessage
	cmd, err := tn.newWebhookSyncCmd("sendMessage", func(w *multipart.Writer) error {
		msg, err := tn.buildTelegramMessage(ctx, as, l, telegramMaxMessageLenRunes)
		if err != nil {
			return fmt.Errorf("failed to build message: %w", err)
		}
		for k, v := range msg {
			if err := w.WriteField(k, v); err != nil {
				return fmt.Errorf("failed to create form field: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("failed to create telegram message: %w", err)
	}
	if err := tn.ns.SendWebhook(ctx, l, cmd); err != nil {
		return false, fmt.Errorf("failed to send telegram message: %w", err)
	}

	// Create the cmd to upload each image
	uploadedImages := make(map[string]struct{})
	_ = images.WithStoredImages(ctx, l, tn.images, func(_ int, image images.Image) error {
		if _, ok := uploadedImages[image.ID]; ok && image.ID != "" { // Do not deduplicate if ID is not specified.
			return nil
		}
		cmd, err = tn.newWebhookSyncCmd("sendPhoto", func(w *multipart.Writer) error {
			return tn.writeTelegramImage(ctx, w, image)
		})
		if err != nil {
			return fmt.Errorf("failed to create image: %w", err)
		}
		if err := tn.ns.SendWebhook(ctx, l, cmd); err != nil {
			return fmt.Errorf("failed to upload image to telegram: %w", err)
		}
		uploadedImages[image.ID] = struct{}{}
		return nil
	}, as...)

	return true, nil
}

func (tn *Notifier) notifyWithCaption(ctx context.Context, l log.Logger, alerts []*types.Alert) (bool, error) {
	type attachment struct {
		image   images.Image
		indices []int
	}
	var attachments []attachment
	var textOnly []int
	byID := make(map[string]int)
	for i, alert := range alerts {
		found := false
		// Isolate lookups so an unavailable image cannot hide later screenshots.
		_ = images.WithStoredImages(ctx, l, tn.images, func(_ int, image images.Image) error {
			found = true
			if index, exists := byID[image.ID]; exists && image.ID != "" {
				attachments[index].indices = append(attachments[index].indices, i)
				return nil
			}
			byID[image.ID] = len(attachments)
			attachments = append(attachments, attachment{image: image, indices: []int{i}})
			return nil
		}, alert)
		if !found {
			textOnly = append(textOnly, i)
		}
	}

	for index, attachment := range attachments {
		captionCtx, captionAlerts := selectAlerts(ctx, alerts, attachment.indices)
		msg, err := tn.buildTelegramMessage(captionCtx, captionAlerts, l, 0)
		if err != nil {
			return false, err
		}
		caption := msg["text"]
		if len(attachments) > 1 {
			caption = fmt.Sprintf("Screenshot %d of %d\n%s", index+1, len(attachments), caption)
		}
		parseMode := msg["parse_mode"]
		if isMarkdown(parseMode) && len(caption) <= 32768 {
			err = tn.sendCaptionedPhoto(ctx, l, attachment.image, caption, parseMode, msg["protect_content"])
			if isCaptionFormattingRejected(err) {
				caption, parseMode = shortenCaption(caption, parseMode, captionAlerts)
				err = tn.sendCaptionedPhoto(ctx, l, attachment.image, caption, parseMode, msg["protect_content"])
			}
		} else {
			caption, parseMode = shortenCaption(caption, parseMode, captionAlerts)
			err = tn.sendCaptionedPhoto(ctx, l, attachment.image, caption, parseMode, msg["protect_content"])
		}
		if err != nil {
			_ = level.Warn(l).Log("msg", "Telegram photo failed; sending alert text", "error", err)
			textOnly = append(textOnly, attachment.indices...)
		}
	}

	if len(attachments) == 0 {
		err := tn.sendAlertText(ctx, l, alerts)
		return err == nil, err
	}
	if len(textOnly) > 0 {
		slices.Sort(textOnly)
		textCtx, textAlerts := selectAlerts(ctx, alerts, textOnly)
		err := tn.sendAlertText(textCtx, l, textAlerts)
		return err == nil, err
	}
	return true, nil
}

// selectAlerts keeps the enrichment slice aligned with the selected alerts.
func selectAlerts(ctx context.Context, alerts []*types.Alert, indices []int) (context.Context, []*types.Alert) {
	selected := make([]*types.Alert, len(indices))
	extra, ok := receivers.GetExtraDataFromContext(ctx)
	var selectedExtra []json.RawMessage
	if ok && len(extra) == len(alerts) {
		selectedExtra = make([]json.RawMessage, len(indices))
	}
	for i, index := range indices {
		selected[i] = alerts[index]
		if selectedExtra != nil {
			selectedExtra[i] = extra[index]
		}
	}
	// Also mask invalid input: its length could match the subset by coincidence.
	return context.WithValue(ctx, receivers.ExtraDataKey, selectedExtra), selected
}

func isMarkdown(parseMode telebot.ParseMode) bool {
	return parseMode == telebot.ModeMarkdown || parseMode == telebot.ModeMarkdownV2
}

func telegramBadRequestDescription(err error) string {
	var response *receivers.WebhookResponseError
	if !errors.As(err, &response) || response.StatusCode != http.StatusBadRequest {
		return ""
	}
	var telegramError struct {
		Description string `json:"description"`
	}
	if json.Unmarshal([]byte(response.Body), &telegramError) != nil {
		return ""
	}
	return strings.ToLower(telegramError.Description)
}

func isCaptionFormattingRejected(err error) bool {
	description := telegramBadRequestDescription(err)
	return strings.Contains(description, "caption is too long") || strings.Contains(description, "can't parse entities")
}

func (tn *Notifier) sendCaptionedPhoto(ctx context.Context, l log.Logger, image images.Image, caption, parseMode, protectContent string) error {
	if strings.TrimSpace(caption) == "" {
		caption = "Grafana alert"
	}
	cmd, err := tn.newWebhookSyncCmd("sendPhoto", func(w *multipart.Writer) error {
		if err := tn.writeTelegramImage(ctx, w, image); err != nil {
			return err
		}
		if err := w.WriteField("caption", caption); err != nil {
			return err
		}
		if parseMode != "" {
			if err := w.WriteField("parse_mode", parseMode); err != nil {
				return err
			}
		}
		if protectContent != "" {
			return w.WriteField("protect_content", protectContent)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return tn.ns.SendWebhook(ctx, l, cmd)
}

// Telegram measures the caption in Unicode code points after parsing entities.
func shortenCaption(caption, parseMode string, alerts []*types.Alert) (string, string) {
	if !isMarkdown(parseMode) && utf8.RuneCountInString(caption) <= telegramMaxCaptionLenRunes {
		return caption, parseMode
	}
	switch parseMode {
	case telebot.ModeHTML:
		var text strings.Builder
		tokens := html.NewTokenizer(strings.NewReader(caption))
		for {
			token := tokens.Next()
			if token == html.ErrorToken {
				break
			}
			if token == html.TextToken {
				text.Write(tokens.Text())
			}
		}
		if utf8.RuneCountInString(text.String()) <= telegramMaxCaptionLenRunes && len(caption) <= 32768 {
			return caption, parseMode
		}
		caption = text.String()
	case telebot.ModeMarkdown, telebot.ModeMarkdownV2:
		var text strings.Builder
		if prefix, _, ok := strings.Cut(caption, "\n"); ok && strings.HasPrefix(prefix, "Screenshot ") {
			fmt.Fprintln(&text, prefix)
		}
		text.WriteString(plainAlertSummary(alerts))
		caption = text.String()
	}
	caption, _ = receivers.TruncateInRunes(caption, telegramMaxCaptionLenRunes)
	return caption, ""
}

func plainAlertSummary(alerts []*types.Alert) string {
	var text strings.Builder
	for _, alert := range alerts {
		fmt.Fprintf(&text, "%s · %s\n", alert.Status(), alert.Name())
		for _, detail := range []string{
			string(alert.Annotations["summary"]), string(alert.Annotations["value"]), alert.GeneratorURL,
		} {
			if detail != "" {
				fmt.Fprintln(&text, detail)
			}
		}
	}
	return text.String()
}

func (tn *Notifier) sendAlertText(ctx context.Context, l log.Logger, alerts []*types.Alert) error {
	msg, err := tn.buildTelegramMessage(ctx, alerts, l, telegramMaxMessageLenRunes)
	if err != nil {
		return err
	}
	err = tn.sendTextMessage(ctx, l, msg)
	if msg["parse_mode"] == "" || !strings.Contains(telegramBadRequestDescription(err), "can't parse entities") {
		return err
	}
	msg["text"], _ = receivers.TruncateInRunes(plainAlertSummary(alerts), telegramMaxMessageLenRunes)
	delete(msg, "parse_mode")
	return tn.sendTextMessage(ctx, l, msg)
}

func (tn *Notifier) sendTextMessage(ctx context.Context, l log.Logger, msg map[string]string) error {
	cmd, err := tn.newWebhookSyncCmd("sendMessage", func(w *multipart.Writer) error {
		for key, value := range msg {
			if err := w.WriteField(key, value); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return tn.ns.SendWebhook(ctx, l, cmd)
}

func (tn *Notifier) writeTelegramImage(ctx context.Context, w *multipart.Writer, image images.Image) error {
	f, err := image.RawData(ctx)
	if err != nil {
		return fmt.Errorf("failed to open image: %w", err)
	}
	fw, err := w.CreateFormFile("photo", f.Name)
	if err != nil {
		return fmt.Errorf("failed to create form file: %w", err)
	}
	if _, err := fw.Write(f.Content); err != nil {
		return fmt.Errorf("failed to write to form file: %w", err)
	}
	return nil
}

func (tn *Notifier) buildTelegramMessage(ctx context.Context, as []*types.Alert, l log.Logger, maxRunes int) (map[string]string, error) {
	var tmplErr error
	defer func() {
		if tmplErr != nil {
			level.Warn(l).Log("msg", "failed to template Telegram message", "err", tmplErr)
		}
	}()

	tmpl, data := templates.TmplText(ctx, tn.tmpl, as, l, &tmplErr)

	receivers.ApplyExtraData(ctx, data.Alerts)
	// Telegram supports 4096 chars max
	messageText := tmpl(tn.settings.Message)
	var truncated bool
	if maxRunes > 0 {
		messageText, truncated = receivers.TruncateInRunes(messageText, maxRunes)
	}
	if truncated {
		key, err := notify.ExtractGroupKey(ctx)
		if err != nil {
			return nil, err
		}
		level.Warn(l).Log("msg", "Truncated message", "alert", key, "max_runes", telegramMaxMessageLenRunes)
	}

	m := make(map[string]string)
	m["text"] = messageText
	if tn.settings.ParseMode != "" {
		m["parse_mode"] = tn.settings.ParseMode
	}
	if tn.settings.DisableWebPagePreview {
		m["disable_web_page_preview"] = "true"
	}
	if tn.settings.ProtectContent {
		m["protect_content"] = "true"
	}
	return m, nil
}

func (tn *Notifier) newWebhookSyncCmd(action string, fn func(writer *multipart.Writer) error) (*receivers.SendWebhookSettings, error) {
	b := bytes.Buffer{}
	w := multipart.NewWriter(&b)

	boundary := receivers.GetBoundary()
	if boundary != "" {
		if err := w.SetBoundary(boundary); err != nil {
			return nil, err
		}
	}

	if err := w.WriteField("chat_id", tn.settings.ChatID); err != nil {
		return nil, err
	}
	if tn.settings.MessageThreadID != "" {
		if err := w.WriteField("message_thread_id", tn.settings.MessageThreadID); err != nil {
			return nil, err
		}
	}
	if tn.settings.DisableNotifications {
		if err := w.WriteField("disable_notification", "true"); err != nil {
			return nil, err
		}
	}

	if err := fn(w); err != nil {
		return nil, err
	}

	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("failed to close multipart: %w", err)
	}

	requestURL := fmt.Sprintf(APIURL, tn.settings.BotToken, action)
	if tn.settings.APIURL != "" {
		requestURL = fmt.Sprintf("%s/bot%s/%s", strings.TrimRight(tn.settings.APIURL, "/"), tn.settings.BotToken, action)
	}

	cmd := &receivers.SendWebhookSettings{
		URL:        requestURL,
		Body:       b.String(),
		HTTPMethod: "POST",
		HTTPHeader: map[string]string{
			"Content-Type": w.FormDataContentType(),
		},
	}
	return cmd, nil
}

func (tn *Notifier) SendResolved() bool {
	return !tn.GetDisableResolveMessage()
}
