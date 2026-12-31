package v1

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/receivers/schema"
	"github.com/grafana/alerting/templates"
)

const (
	Type    = schema.FarazSMSType
	Version = schema.V1
)

type Config struct {
	APIKey       string `json:"api_key,omitempty" yaml:"api_key,omitempty"`
	LineNumber   string `json:"line_number,omitempty" yaml:"line_number,omitempty"`
	Recipients   string `json:"recipients,omitempty" yaml:"recipients,omitempty"`
	NumberFormat string `json:"number_format,omitempty" yaml:"number_format,omitempty"`
	Title        string `json:"title,omitempty" yaml:"title,omitempty"`
	Message      string `json:"message,omitempty" yaml:"message,omitempty"`
}

func (c Config) ParsedRecipients() []string {
	parts := strings.Split(c.Recipients, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func NewConfig(jsonData json.RawMessage, decryptFn receivers.DecryptFunc) (Config, error) {
	settings := Config{}
	if err := json.Unmarshal(jsonData, &settings); err != nil {
		return settings, fmt.Errorf("failed to unmarshal settings: %w", err)
	}

	settings.APIKey = strings.TrimSpace(decryptFn.Get("api_key", settings.APIKey))
	if settings.APIKey == "" {
		return settings, errors.New("could not find Faraz SMS API key in settings")
	}

	settings.LineNumber = strings.TrimSpace(settings.LineNumber)
	if settings.LineNumber == "" {
		return settings, errors.New("could not find Faraz SMS line number in settings")
	}

	if len(settings.ParsedRecipients()) == 0 {
		return settings, errors.New("could not find Faraz SMS recipients in settings")
	}

	settings.NumberFormat = strings.TrimSpace(settings.NumberFormat)
	if settings.NumberFormat == "" {
		settings.NumberFormat = "english"
	} else if settings.NumberFormat != "english" && settings.NumberFormat != "persian" {
		return settings, fmt.Errorf(`invalid Faraz SMS number format %q: must be "english" or "persian"`, settings.NumberFormat)
	}

	if settings.Title == "" {
		settings.Title = templates.DefaultMessageTitleEmbed
	}
	if settings.Message == "" {
		settings.Message = templates.DefaultMessageEmbed
	}

	return settings, nil
}

var Schema = schema.NewIntegrationSchemaVersion(schema.IntegrationSchemaVersion{
	Version:   Version,
	CanCreate: true,
	Options: []schema.Field{
		{
			Label:        "API Key",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			Description:  "Your Faraz SMS API key sent in the Api-Key header.",
			PropertyName: "api_key",
			Required:     true,
			Secure:       true,
		},
		{
			Label:        "Line Number",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			Placeholder:  "+983000505",
			Description:  "Your Faraz SMS sender line number.",
			PropertyName: "line_number",
			Required:     true,
		},
		{
			Label:        "Recipients",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			Placeholder:  "+989120000000,+989120000001",
			Description:  "Comma-separated list of recipient mobile numbers.",
			PropertyName: "recipients",
			Required:     true,
		},
		{
			Label:        "Number Format",
			Element:      schema.ElementTypeSelect,
			Description:  "Digit format for the SMS payload.",
			PropertyName: "number_format",
			SelectOptions: []schema.SelectOption{
				{Value: "english", Label: "English"},
				{Value: "persian", Label: "Persian"},
			},
		},
		{
			Label:        "Title",
			Element:      schema.ElementTypeTextArea,
			InputType:    schema.InputTypeText,
			Description:  "Templated title of the SMS message.",
			PropertyName: "title",
			Placeholder:  templates.DefaultMessageTitleEmbed,
		},
		{
			Label:        "Message",
			Element:      schema.ElementTypeTextArea,
			InputType:    schema.InputTypeText,
			Description:  "Templated body of the SMS message.",
			PropertyName: "message",
			Placeholder:  templates.DefaultMessageEmbed,
		},
	},
})

var Factory = receivers.NewIntegrationVersionFactory(
	Type, Version, NewConfig,
	func(cfg Config, m receivers.Metadata, opts receivers.NotifierOpts) (receivers.NotificationChannel, error) {
		return New(cfg, m, opts.Template, opts.Sender, opts.Logger), nil
	},
)
