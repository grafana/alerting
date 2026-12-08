// Copyright 2019 Prometheus Team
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
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/prometheus/common/model"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/receivers/schema"
)

const (
	Type    = schema.PagerDutyType
	Version = schema.V0mimir1
)

// DefaultPagerdutyDetails defines the default values for PagerDuty details.
var DefaultPagerdutyDetails = map[string]any{
	"firing":       `{{ template "pagerduty.default.instances" .Alerts.Firing }}`,
	"resolved":     `{{ template "pagerduty.default.instances" .Alerts.Resolved }}`,
	"num_firing":   `{{ .Alerts.Firing | len }}`,
	"num_resolved": `{{ .Alerts.Resolved | len }}`,
}

// DefaultConfig defines default values for PagerDuty configurations.
var DefaultConfig = Config{
	NotifierConfig: receivers.NotifierConfig{
		VSendResolved: true,
	},
	Description: `{{ template "pagerduty.default.description" .}}`,
	Client:      `{{ template "pagerduty.default.client" . }}`,
	ClientURL:   `{{ template "pagerduty.default.clientURL" . }}`,
}

// Config configures notifications via PagerDuty.
type Config struct {
	receivers.NotifierConfig `yaml:",inline" json:",inline"`

	HTTPConfig *httpcfg.HTTPClientConfig `yaml:"http_config,omitempty" json:"http_config,omitempty"`

	ServiceKey  receivers.Secret `yaml:"service_key,omitempty" json:"service_key,omitempty"`
	RoutingKey  receivers.Secret `yaml:"routing_key,omitempty" json:"routing_key,omitempty"`
	URL         *receivers.URL   `yaml:"url,omitempty" json:"url,omitempty"`
	Client      string           `yaml:"client,omitempty" json:"client,omitempty"`
	ClientURL   string           `yaml:"client_url,omitempty" json:"client_url,omitempty"`
	Description string           `yaml:"description,omitempty" json:"description,omitempty"`
	Details     map[string]any   `yaml:"details,omitempty" json:"details,omitempty"`
	Images      []PagerdutyImage `yaml:"images,omitempty" json:"images,omitempty"`
	Links       []PagerdutyLink  `yaml:"links,omitempty" json:"links,omitempty"`
	Source      string           `yaml:"source,omitempty" json:"source,omitempty"`
	Severity    string           `yaml:"severity,omitempty" json:"severity,omitempty"`
	Class       string           `yaml:"class,omitempty" json:"class,omitempty"`
	Component   string           `yaml:"component,omitempty" json:"component,omitempty"`
	Group       string           `yaml:"group,omitempty" json:"group,omitempty"`
	// Timeout is the maximum time allowed to invoke the pagerduty. Setting this to 0
	// does not impose a timeout.
	Timeout model.Duration `yaml:"timeout" json:"timeout,omitempty"`
}

// UnmarshalYAML implements the yaml.Unmarshaler interface.
func (c *Config) UnmarshalYAML(unmarshal func(any) error) error {
	*c = DefaultConfig
	type plain Config
	if err := unmarshal((*plain)(c)); err != nil {
		return err
	}
	if err := c.validate(); err != nil {
		return err
	}
	details, err := NormalizeYAMLDetails(c.Details)
	if err != nil {
		return err
	}
	c.Details = details
	if c.Details == nil {
		c.Details = make(map[string]any)
	}
	if c.Source == "" {
		c.Source = c.Client
	}
	for k, v := range DefaultPagerdutyDetails {
		if _, ok := c.Details[k]; !ok {
			c.Details[k] = v
		}
	}
	return nil
}

// NewConfig creates a Config from raw JSON and a decrypt function for secure fields.
func NewConfig(jsonData json.RawMessage, decrypt receivers.DecryptFunc) (Config, error) {
	settings := DefaultConfig
	// Decode accepts a stream. Check the whole input first and keep the same
	// syntax errors as json.Unmarshal, including errors for trailing input.
	if !json.Valid(jsonData) {
		return Config{}, fmt.Errorf("failed to unmarshal settings: %w", json.Unmarshal(jsonData, &settings))
	}
	dec := json.NewDecoder(bytes.NewReader(jsonData))
	// By default, decoding into any uses float64 and can round large detail
	// integers before normalizeJSONDetailNumbers can read them exactly.
	dec.UseNumber()
	if err := dec.Decode(&settings); err != nil {
		return Config{}, fmt.Errorf("failed to unmarshal settings: %w", err)
	}
	// The stored settings load is the only path that decodes json.Number.
	normalizeJSONDetailNumbers(settings.Details)
	var err error
	if decrypted, ok := decrypt.DecryptSecret("routing_key"); ok {
		settings.RoutingKey = decrypted
	}
	if decrypted, ok := decrypt.DecryptSecret("service_key"); ok {
		settings.ServiceKey = decrypted
	}
	settings.HTTPConfig, err = httpcfg.DecryptHTTPConfig("http_config", settings.HTTPConfig, decrypt)
	if err != nil {
		return Config{}, fmt.Errorf("failed to decrypt http_config: %w", err)
	}
	// Apply the same normalization as UnmarshalYAML.
	if settings.Details == nil {
		settings.Details = make(map[string]any)
	}
	if settings.Source == "" {
		settings.Source = settings.Client
	}
	for k, v := range DefaultPagerdutyDetails {
		if _, ok := settings.Details[k]; !ok {
			settings.Details[k] = v
		}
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
	if c.URL == nil {
		return errors.New("missing url in PagerDuty config")
	}
	if _, err := NormalizeYAMLDetails(c.Details); err != nil {
		return err
	}
	if c.HTTPConfig != nil {
		if err := c.HTTPConfig.Validate(); err != nil {
			return fmt.Errorf("invalid http_config: %w", err)
		}
	}
	return nil
}

func (c *Config) validate() error {
	if c.RoutingKey == "" && c.ServiceKey == "" {
		return errors.New("missing service or routing key in PagerDuty config")
	}
	return nil
}

var Schema = schema.NewIntegrationSchemaVersion(schema.IntegrationSchemaVersion{
	Version:   Version,
	CanCreate: false,
	Options: []schema.Field{
		{
			Label:        "URL",
			Description:  "The URL to send API requests to",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "url",
			Required:     true,
		},
		{
			Label:        "Routing key",
			Description:  "The PagerDuty integration key (when using PagerDuty integration type `Events API v2`)",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "routing_key",
			Secure:       true,
			Required:     true,
		},
		{
			Label:        "Service key",
			Description:  "The PagerDuty integration key (when using PagerDuty integration type `Prometheus`).",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "service_key",
			Secure:       true,
			Required:     true,
		},
		{
			Label:        "Client",
			Description:  "The client identification of the Alertmanager.",
			Placeholder:  DefaultConfig.Client,
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "client",
		},
		{
			Label:        "Client URL",
			Description:  "A backlink to the sender of the notification.",
			Placeholder:  DefaultConfig.ClientURL,
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "client_url",
		},
		{
			Label:        "Description",
			Description:  "A description of the incident.",
			Placeholder:  DefaultConfig.Description,
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "description",
		},
		{
			Label:        "Details",
			Description:  "Additional incident details. Use the API or import to set nested values. The editor does not support editing nested values.",
			Element:      schema.ElementTypeKeyValueMap,
			PropertyName: "details",
		},
		{
			Label:        "Images",
			Description:  "Images to attach to the incident.",
			Element:      schema.ElementSubformArray,
			PropertyName: "images",
			SubformOptions: []schema.Field{
				{
					Label:        "URL",
					Element:      schema.ElementTypeInput,
					InputType:    schema.InputTypeText,
					PropertyName: "href",
				},
				{
					Label:        "Source",
					Element:      schema.ElementTypeInput,
					InputType:    schema.InputTypeText,
					PropertyName: "src",
				},
				{
					Label:        "Alt",
					Element:      schema.ElementTypeInput,
					InputType:    schema.InputTypeText,
					PropertyName: "alt",
				},
			},
		},
		{
			Label:        "Links",
			Description:  "Links to attach to the incident.",
			Element:      schema.ElementSubformArray,
			PropertyName: "links",
			SubformOptions: []schema.Field{
				{
					Label:        "URL",
					Element:      schema.ElementTypeInput,
					InputType:    schema.InputTypeText,
					PropertyName: "href",
				},
				{
					Label:        "Text",
					Element:      schema.ElementTypeInput,
					InputType:    schema.InputTypeText,
					PropertyName: "text",
				},
			},
		},
		{
			Label:        "Source",
			Description:  "Unique location of the affected system.",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "source",
		},
		{
			Label:        "Severity",
			Description:  "Severity of the incident.",
			Placeholder:  "error",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "severity",
		},
		{
			Label:        "Class",
			Description:  "The class/type of the event.",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "class",
		},
		{
			Label:        "Component",
			Description:  "The part or component of the affected system that is broken.",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "component",
		},
		{
			Label:        "Group",
			Description:  "A cluster or grouping of sources.",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "group",
		},
		{
			Label:        "Timeout",
			Description:  "The maximum time to wait for a PagerDuty request. Use 0s for no additional timeout.",
			Placeholder:  "Use duration format, for example: 1s200ms, 100ms",
			Element:      schema.ElementTypeInput,
			InputType:    schema.InputTypeText,
			PropertyName: "timeout",
		},
		httpcfg.V0HttpConfigOption(),
	},
})

var Factory = receivers.NewIntegrationVersionFactory(
	Type, Version, NewConfig,
	func(cfg Config, m receivers.Metadata, opts receivers.NotifierOpts) (receivers.NotificationChannel, error) {
		return New(&cfg, opts.Template.Template, opts.Logger, opts.HttpOpts...)
	},
)

// PagerdutyLink is used to add link to an incident.
type PagerdutyLink struct {
	Href string `yaml:"href,omitempty" json:"href,omitempty"`
	Text string `yaml:"text,omitempty" json:"text,omitempty"`
}

// PagerdutyImage is an image attached to an incident.
type PagerdutyImage struct {
	Src  string `yaml:"src,omitempty" json:"src,omitempty"`
	Alt  string `yaml:"alt,omitempty" json:"alt,omitempty"`
	Href string `yaml:"href,omitempty" json:"href,omitempty"`
}
