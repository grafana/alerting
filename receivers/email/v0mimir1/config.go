// Copyright 2015 Prometheus Team
// Modifications Copyright Grafana Labs, licensed under AGPL-3.0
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
	"errors"
	"fmt"
	"net/textproto"
	"slices"

	commoncfg "github.com/prometheus/common/config"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/receivers/schema"
)

const (
	Type    = schema.EmailType
	Version = schema.V0mimir1
)

// ImplicitTLSMode selects how the notifier uses implicit TLS.
type ImplicitTLSMode string

const (
	ImplicitTLSAuto ImplicitTLSMode = "auto"
	ImplicitTLSOn   ImplicitTLSMode = "on"
	ImplicitTLSOff  ImplicitTLSMode = "off"
)

// UnmarshalJSON validates each value before it can replace an earlier value.
func (m *ImplicitTLSMode) UnmarshalJSON(data []byte) error {
	var value *string
	if err := json.Unmarshal(data, &value); err != nil {
		return fmt.Errorf("force_implicit_tls: %w", err)
	}
	var mode ImplicitTLSMode
	if value != nil {
		mode = ImplicitTLSMode(*value)
	}
	if err := mode.validate(); err != nil {
		return err
	}
	*m = mode
	return nil
}

func (m ImplicitTLSMode) validate() error {
	switch m {
	case "", ImplicitTLSAuto, ImplicitTLSOn, ImplicitTLSOff:
		return nil
	default:
		return errors.New("force_implicit_tls must be 'auto', 'on', or 'off'")
	}
}

// DefaultEmailSubject defines the default Subject header of an Email.
var DefaultEmailSubject = `{{ template "email.default.subject" . }}`

// DefaultConfig defines default values for Email configurations.
var DefaultConfig = Config{
	NotifierConfig: receivers.NotifierConfig{
		VSendResolved: false,
	},
	HTML: `{{ template "email.default.html" . }}`,
	Text: ``,
}

// Config configures notifications via mail.
type Config struct {
	receivers.NotifierConfig `yaml:",inline" json:",inline"`

	// Email address to notify.
	To           string             `yaml:"to,omitempty" json:"to,omitempty"`
	From         string             `yaml:"from,omitempty" json:"from,omitempty"`
	Hello        string             `yaml:"hello,omitempty" json:"hello,omitempty"`
	Smarthost    receivers.HostPort `yaml:"smarthost,omitempty" json:"smarthost,omitempty"`
	AuthUsername string             `yaml:"auth_username,omitempty" json:"auth_username,omitempty"`
	AuthPassword receivers.Secret   `yaml:"auth_password,omitempty" json:"auth_password,omitempty"`
	AuthSecret   receivers.Secret   `yaml:"auth_secret,omitempty" json:"auth_secret,omitempty"`
	AuthIdentity string             `yaml:"auth_identity,omitempty" json:"auth_identity,omitempty"`
	Headers      map[string]string  `yaml:"headers,omitempty" json:"headers,omitempty"`
	HTML         string             `yaml:"html,omitempty" json:"html,omitempty"`
	Text         string             `yaml:"text,omitempty" json:"text,omitempty"`
	RequireTLS   *bool              `yaml:"require_tls,omitempty" json:"require_tls,omitempty"`
	TLSConfig    *httpcfg.TLSConfig `yaml:"tls_config,omitempty" json:"tls_config,omitempty"`
	// ForceImplicitTLS selects implicit TLS: on, off, or auto (also the empty value).
	// Auto uses implicit TLS only on port 465.
	ForceImplicitTLS ImplicitTLSMode  `yaml:"force_implicit_tls,omitempty" json:"force_implicit_tls,omitempty"`
	Threading        *ThreadingConfig `yaml:"threading,omitempty" json:"threading,omitempty"`
}

// ThreadingConfig configures mail threading.
type ThreadingConfig struct {
	Enabled      bool   `yaml:"enabled,omitempty" json:"enabled,omitempty"`
	ThreadByDate string `yaml:"thread_by_date,omitempty" json:"thread_by_date,omitempty"`
}

// UnmarshalYAML implements the yaml.Unmarshaler interface.
func (c *Config) UnmarshalYAML(unmarshal func(interface{}) error) error {
	*c = DefaultConfig
	type plain Config
	if err := unmarshal((*plain)(c)); err != nil {
		return err
	}
	return c.validate()
}

// NewConfig creates a Config from raw JSON and a decrypt function for secure fields.
func NewConfig(jsonData json.RawMessage, decrypt receivers.DecryptFunc) (Config, error) {
	settings := DefaultConfig
	if err := json.Unmarshal(jsonData, &settings); err != nil {
		return Config{}, fmt.Errorf("failed to unmarshal settings: %w", err)
	}
	if decrypted, ok := decrypt.DecryptSecret("auth_password"); ok {
		settings.AuthPassword = decrypted
	}
	if decrypted, ok := decrypt.DecryptSecret("auth_secret"); ok {
		settings.AuthSecret = decrypted
	}
	if decrypted, ok := decrypt.GetPath(schema.NewIntegrationFieldPath("tls_config", "key")); ok {
		if settings.TLSConfig == nil {
			settings.TLSConfig = &httpcfg.TLSConfig{}
		}
		settings.TLSConfig.Key = commoncfg.Secret(decrypted)
	}
	if err := settings.Validate(); err != nil {
		return Config{}, err
	}
	return settings, nil
}

func (c *Config) Validate() error {
	if err := c.validate(); err != nil {
		return err
	}
	if c.Smarthost.String() == "" {
		return errors.New("missing smarthost in email config")
	}
	if c.From == "" {
		return errors.New("missing from address in email config")
	}
	if c.TLSConfig != nil {
		if err := c.TLSConfig.Validate(); err != nil {
			return fmt.Errorf("invalid tls_config: %w", err)
		}
	}
	return nil
}

func (c *Config) validate() error {
	if c.To == "" {
		return errors.New("missing to address in email config")
	}
	if err := c.ForceImplicitTLS.validate(); err != nil {
		return err
	}
	// Header names are case-insensitive, check for collisions.
	normalizedHeaders := map[string]string{}
	for h, v := range c.Headers {
		normalized := textproto.CanonicalMIMEHeaderKey(h)
		if _, ok := normalizedHeaders[normalized]; ok {
			return fmt.Errorf("duplicate header %q in email config", normalized)
		}
		normalizedHeaders[normalized] = v
	}
	c.Headers = normalizedHeaders

	if c.Threading != nil && c.Threading.Enabled {
		if _, ok := normalizedHeaders["References"]; ok {
			return errors.New("conflicting configuration: threading.enabled conflicts with custom References header")
		}
		if _, ok := normalizedHeaders["In-Reply-To"]; ok {
			return errors.New("conflicting configuration: threading.enabled conflicts with custom In-Reply-To header")
		}
		if !slices.Contains([]string{"none", "daily"}, c.Threading.ThreadByDate) {
			return errors.New("threading.thread_by_date must be either 'none' or 'daily'")
		}
	}

	return nil
}

var Schema = schema.NewIntegrationSchemaVersion(schema.IntegrationSchemaVersion{
	Version:   Version,
	CanCreate: false,
	Options: []schema.Field{
		{
			Label:        "To",
			Description:  "The email address to send notifications to. You can enter multiple addresses using a \",\" separator. You can use templates to customize this field.",
			Element:      schema.ElementTypeTextArea,
			PropertyName: "to",
			Required:     true,
		},
		{
			Label:        "From",
			Description:  "The sender address.",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "from",
		},
		{
			Label:        "SMTP host",
			Description:  "The SMTP host and port through which emails are sent.",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "smarthost",
			Protected:    true,
		},
		{
			Label:        "Hello",
			Description:  "The hostname to identify to the SMTP server.",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "hello",
		},
		{
			Label:        "Username",
			Description:  "SMTP authentication information",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "auth_username",
		},
		{
			Label:        "Password",
			Description:  "SMTP authentication information",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypePassword,
			PropertyName: "auth_password",
			Secure:       true,
		},
		{
			Label:        "Secret",
			Description:  "SMTP authentication information",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypePassword,
			PropertyName: "auth_secret",
			Secure:       true,
		},
		{
			Label:        "Identity",
			Description:  "SMTP authentication information",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "auth_identity",
		},
		{
			Label:        "Require TLS",
			Description:  "The SMTP TLS requirement",
			Element:      schema.ElementTypeCheckbox,
			PropertyName: "require_tls",
		},
		{
			Label:        "Email HTML body",
			Description:  "The HTML body of the email notification.",
			Placeholder:  DefaultConfig.HTML,
			Element:      schema.ElementTypeTextArea,
			PropertyName: "html",
		},
		{
			Label:        "Email text body",
			Description:  "The text body of the email notification.",
			Placeholder:  DefaultConfig.Text,
			Element:      schema.ElementTypeTextArea,
			PropertyName: "text",
		},
		{
			Label:        "Headers",
			Description:  "Further headers email header key/value pairs. Overrides any headers previously set by the notification implementation.",
			Element:      schema.ElementTypeKeyValueMap,
			PropertyName: "headers",
		},
		httpcfg.V0TLSConfigOption("tls_config"),
		{
			Label:        "Force implicit TLS",
			Description:  "Auto (the default) uses implicit TLS only on port 465. On always uses implicit TLS. Off uses STARTTLS if required.",
			Element:      schema.ElementTypeSelect,
			PropertyName: "force_implicit_tls",
			SelectOptions: []schema.SelectOption{
				{Value: string(ImplicitTLSAuto), Label: "Auto"},
				{Value: string(ImplicitTLSOn), Label: "On"},
				{Value: string(ImplicitTLSOff), Label: "Off"},
			},
		},
		{
			Label:        "Email threading",
			Description:  "Group messages for the same alert group in an email thread.",
			Element:      schema.ElementTypeSubform,
			PropertyName: "threading",
			SubformOptions: []schema.Field{
				{
					Label:        "Enable threading",
					Element:      schema.ElementTypeCheckbox,
					PropertyName: "enabled",
				},
				{
					Label:        "Thread by date",
					Description:  "Select a date grouping when threading is enabled.",
					Element:      schema.ElementTypeSelect,
					PropertyName: "thread_by_date",
					SelectOptions: []schema.SelectOption{
						{Value: "none", Label: "No date grouping"},
						{Value: "daily", Label: "Daily"},
					},
				},
			},
		},
	},
})

var Factory = receivers.NewIntegrationVersionFactory(
	Type, Version, NewConfig,
	func(cfg Config, m receivers.Metadata, opts receivers.NotifierOpts) (receivers.NotificationChannel, error) {
		return New(&cfg, opts.Template.Template, opts.Logger), nil
	},
)
