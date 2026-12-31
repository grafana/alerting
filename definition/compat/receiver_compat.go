package compat

import (
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/prometheus/alertmanager/config"
	amcommoncfg "github.com/prometheus/alertmanager/config/common"
	"github.com/prometheus/alertmanager/notify/discord"
	"github.com/prometheus/alertmanager/notify/jira"
	"github.com/prometheus/alertmanager/notify/msteams"
	"github.com/prometheus/alertmanager/notify/msteamsv2"
	"github.com/prometheus/alertmanager/notify/opsgenie"
	"github.com/prometheus/alertmanager/notify/pagerduty"
	"github.com/prometheus/alertmanager/notify/telegram"
	"github.com/prometheus/alertmanager/notify/webhook"
	commonconfig "github.com/prometheus/common/config"
	"github.com/prometheus/common/model"

	httpcfg "github.com/grafana/alerting/http/v0mimir"
	"github.com/grafana/alerting/receivers"
	discord_v0mimir1 "github.com/grafana/alerting/receivers/discord/v0mimir1"
	email_v0mimir1 "github.com/grafana/alerting/receivers/email/v0mimir1"
	jira_v0mimir1 "github.com/grafana/alerting/receivers/jira/v0mimir1"
	opsgenie_v0mimir1 "github.com/grafana/alerting/receivers/opsgenie/v0mimir1"
	pagerduty_v0mimir1 "github.com/grafana/alerting/receivers/pagerduty/v0mimir1"
	pushover_v0mimir1 "github.com/grafana/alerting/receivers/pushover/v0mimir1"
	slack_v0mimir1 "github.com/grafana/alerting/receivers/slack/v0mimir1"
	sns_v0mimir1 "github.com/grafana/alerting/receivers/sns/v0mimir1"
	teams_v0mimir1 "github.com/grafana/alerting/receivers/teams/v0mimir1"
	teams_v0mimir2 "github.com/grafana/alerting/receivers/teams/v0mimir2"
	telegram_v0mimir1 "github.com/grafana/alerting/receivers/telegram/v0mimir1"
	victorops_v0mimir1 "github.com/grafana/alerting/receivers/victorops/v0mimir1"
	webex_v0mimir1 "github.com/grafana/alerting/receivers/webex/v0mimir1"
	webhook_v0mimir1 "github.com/grafana/alerting/receivers/webhook/v0mimir1"
	wechat_v0mimir1 "github.com/grafana/alerting/receivers/wechat/v0mimir1"
)

// Receiver configuration provides configuration on how to contact a legacy (Mimir/upstream) receiver.
type Receiver struct {
	// A unique identifier for this receiver.
	Name string `yaml:"name" json:"name"`

	DiscordConfigs   []*discord_v0mimir1.Config   `yaml:"discord_configs,omitempty" json:"discord_configs,omitempty"`
	EmailConfigs     []*email_v0mimir1.Config     `yaml:"email_configs,omitempty" json:"email_configs,omitempty"`
	PagerdutyConfigs []*pagerduty_v0mimir1.Config `yaml:"pagerduty_configs,omitempty" json:"pagerduty_configs,omitempty"`
	SlackConfigs     []*slack_v0mimir1.Config     `yaml:"slack_configs,omitempty" json:"slack_configs,omitempty"`
	WebhookConfigs   []*webhook_v0mimir1.Config   `yaml:"webhook_configs,omitempty" json:"webhook_configs,omitempty"`
	OpsGenieConfigs  []*opsgenie_v0mimir1.Config  `yaml:"opsgenie_configs,omitempty" json:"opsgenie_configs,omitempty"`
	WechatConfigs    []*wechat_v0mimir1.Config    `yaml:"wechat_configs,omitempty" json:"wechat_configs,omitempty"`
	PushoverConfigs  []*pushover_v0mimir1.Config  `yaml:"pushover_configs,omitempty" json:"pushover_configs,omitempty"`
	VictorOpsConfigs []*victorops_v0mimir1.Config `yaml:"victorops_configs,omitempty" json:"victorops_configs,omitempty"`
	SNSConfigs       []*sns_v0mimir1.Config       `yaml:"sns_configs,omitempty" json:"sns_configs,omitempty"`
	TelegramConfigs  []*telegram_v0mimir1.Config  `yaml:"telegram_configs,omitempty" json:"telegram_configs,omitempty"`
	WebexConfigs     []*webex_v0mimir1.Config     `yaml:"webex_configs,omitempty" json:"webex_configs,omitempty"`
	MSTeamsConfigs   []*teams_v0mimir1.Config     `yaml:"msteams_configs,omitempty" json:"msteams_configs,omitempty"`
	MSTeamsV2Configs []*teams_v0mimir2.Config     `yaml:"msteamsv2_configs,omitempty" json:"msteamsv2_configs,omitempty"`
	JiraConfigs      []*jira_v0mimir1.Config      `yaml:"jira_configs,omitempty" json:"jira_configs,omitempty"`
}

// UnmarshalYAML implements the yaml.Unmarshaler interface for Receiver.
func (c *Receiver) UnmarshalYAML(unmarshal func(interface{}) error) error {
	type plain Receiver
	if err := unmarshal((*plain)(c)); err != nil {
		return err
	}
	if c.Name == "" {
		return fmt.Errorf("missing name in receiver")
	}
	return nil
}

// Validate calls Validate on all integration configs and accumulates errors.
// Each error is annotated with the integration type (JSON tag) and index.
func (c *Receiver) Validate() error {
	var errs []error

	if c.Name == "" {
		errs = append(errs, errors.New("missing name in receiver"))
	}

	for i, cfg := range c.DiscordConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("discord [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.EmailConfigs {
		if cfg == nil {
			errs = append(errs, fmt.Errorf("email [%d]: missing config", i))
			continue
		}
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("email [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.PagerdutyConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("pagerduty [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.SlackConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("slack [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.WebhookConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("webhook [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.OpsGenieConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("opsgenie [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.WechatConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("wechat [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.PushoverConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("pushover [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.VictorOpsConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("victorops [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.SNSConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("sns [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.TelegramConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("telegram [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.WebexConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("webex [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.MSTeamsConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("msteams [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.MSTeamsV2Configs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("msteamsv2 [%d]: %w", i, err))
		}
	}
	for i, cfg := range c.JiraConfigs {
		if err := cfg.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("jira [%d]: %w", i, err))
		}
	}
	return errors.Join(errs...)
}

// UpstreamReceiverToDefinitionReceiver converts an upstream alertmanager config.Receiver to a Receiver.
func UpstreamReceiverToDefinitionReceiver(r config.Receiver) Receiver {
	def := Receiver{Name: r.Name}

	for _, c := range r.DiscordConfigs {
		def.DiscordConfigs = append(def.DiscordConfigs, &discord_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			WebhookURL:     (*receivers.SecretURL)(c.WebhookURL),
			Content:        c.Content,
			Title:          c.Title,
			Message:        c.Message,
			Username:       c.Username,
			AvatarURL:      c.AvatarURL,
		})
	}

	for _, c := range r.EmailConfigs {
		var tlsConfig *httpcfg.TLSConfig
		if c.TLSConfig != nil {
			tlsConfig = new(httpcfg.FromCommonTLSConfig(*c.TLSConfig))
		}
		var threading *email_v0mimir1.ThreadingConfig
		if c.Threading != (config.ThreadingConfig{}) {
			threading = new(email_v0mimir1.ThreadingConfig(c.Threading))
		}
		forceImplicitTLS := email_v0mimir1.ImplicitTLSAuto
		if c.ForceImplicitTLS != nil {
			forceImplicitTLS = email_v0mimir1.ImplicitTLSOff
			if *c.ForceImplicitTLS {
				forceImplicitTLS = email_v0mimir1.ImplicitTLSOn
			}
		}
		def.EmailConfigs = append(def.EmailConfigs, &email_v0mimir1.Config{
			NotifierConfig:   receivers.NotifierConfig(c.NotifierConfig),
			To:               c.To,
			From:             c.From,
			Hello:            c.Hello,
			Smarthost:        receivers.HostPort(c.Smarthost),
			AuthUsername:     c.AuthUsername,
			AuthPassword:     receivers.Secret(c.AuthPassword),
			AuthSecret:       receivers.Secret(c.AuthSecret),
			AuthIdentity:     c.AuthIdentity,
			Headers:          c.Headers,
			HTML:             c.HTML,
			Text:             c.Text,
			RequireTLS:       c.RequireTLS,
			TLSConfig:        tlsConfig,
			ForceImplicitTLS: forceImplicitTLS,
			Threading:        threading,
		})
	}

	for _, c := range r.PagerdutyConfigs {
		// Preserve unsupported keys for validation instead of dropping data in this converter.
		details, _ := pagerduty_v0mimir1.NormalizeYAMLDetails(c.Details)
		def.PagerdutyConfigs = append(def.PagerdutyConfigs, &pagerduty_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			ServiceKey:     receivers.Secret(c.ServiceKey),
			RoutingKey:     receivers.Secret(c.RoutingKey),
			URL:            (*receivers.URL)(c.URL),
			Client:         c.Client,
			ClientURL:      c.ClientURL,
			Description:    c.Description,
			Details:        details,
			Images:         pagerdutyImagesToLocal(c.Images),
			Links:          pagerdutyLinksToLocal(c.Links),
			Source:         c.Source,
			Severity:       c.Severity,
			Class:          c.Class,
			Component:      c.Component,
			Group:          c.Group,
			Timeout:        model.Duration(max(c.Timeout, 0)),
		})
	}

	for _, c := range r.SlackConfigs {
		def.SlackConfigs = append(def.SlackConfigs, &slack_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			APIURL:         (*receivers.SecretURL)(c.APIURL),
			Channel:        c.Channel,
			Username:       c.Username,
			Color:          c.Color,
			Title:          c.Title,
			TitleLink:      c.TitleLink,
			Pretext:        c.Pretext,
			Text:           c.Text,
			Fields:         slackFieldsToLocal(c.Fields),
			ShortFields:    c.ShortFields,
			Footer:         c.Footer,
			Fallback:       c.Fallback,
			CallbackID:     c.CallbackID,
			IconEmoji:      c.IconEmoji,
			IconURL:        c.IconURL,
			ImageURL:       c.ImageURL,
			ThumbURL:       c.ThumbURL,
			LinkNames:      c.LinkNames,
			MrkdwnIn:       c.MrkdwnIn,
			Actions:        slackActionsToLocal(c.Actions),
		})
	}

	for _, c := range r.WebhookConfigs {
		var url *receivers.SecretTemplateURL
		if c.URL != "" {
			url = new(receivers.SecretTemplateURL(c.URL))
		}
		var payload *webhook_v0mimir1.Payload
		if c.Payload != nil {
			payload = new(webhook_v0mimir1.Payload{Value: c.Payload})
		}
		def.WebhookConfigs = append(def.WebhookConfigs, &webhook_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			URL:            url,
			MaxAlerts:      c.MaxAlerts,
			Timeout:        model.Duration(max(c.Timeout, 0)),
			Payload:        payload,
		})
	}

	for _, c := range r.OpsGenieConfigs {
		responders := make([]opsgenie_v0mimir1.Responder, len(c.Responders))
		for i, r := range c.Responders {
			responders[i] = opsgenie_v0mimir1.Responder{
				ID:       r.ID,
				Name:     r.Name,
				Username: r.Username,
				Type:     r.Type,
			}
		}
		def.OpsGenieConfigs = append(def.OpsGenieConfigs, &opsgenie_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			APIKey:         receivers.Secret(c.APIKey),
			APIURL:         (*receivers.URL)(c.APIURL),
			Message:        c.Message,
			Description:    c.Description,
			Source:         c.Source,
			Details:        c.Details,
			Entity:         c.Entity,
			Responders:     responders,
			Actions:        c.Actions,
			Tags:           c.Tags,
			Note:           c.Note,
			Priority:       c.Priority,
			UpdateAlerts:   c.UpdateAlerts,
		})
	}

	for _, c := range r.WechatConfigs {
		def.WechatConfigs = append(def.WechatConfigs, &wechat_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			APISecret:      receivers.Secret(c.APISecret),
			CorpID:         c.CorpID,
			Message:        c.Message,
			APIURL:         (*receivers.URL)(c.APIURL),
			ToUser:         c.ToUser,
			ToParty:        c.ToParty,
			ToTag:          c.ToTag,
			AgentID:        c.AgentID,
			MessageType:    c.MessageType,
		})
	}

	for _, c := range r.PushoverConfigs {
		def.PushoverConfigs = append(def.PushoverConfigs, &pushover_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			UserKey:        receivers.Secret(c.UserKey),
			Token:          receivers.Secret(c.Token),
			Title:          c.Title,
			Message:        c.Message,
			URL:            c.URL,
			URLTitle:       c.URLTitle,
			Device:         c.Device,
			Sound:          c.Sound,
			Priority:       c.Priority,
			Retry:          pushover_v0mimir1.FractionalDuration(c.Retry),
			Expire:         pushover_v0mimir1.FractionalDuration(c.Expire),
			TTL:            pushover_v0mimir1.FractionalDuration(c.TTL),
			HTML:           c.HTML,
			Monospace:      c.Monospace,
		})
	}

	for _, c := range r.VictorOpsConfigs {
		def.VictorOpsConfigs = append(def.VictorOpsConfigs, &victorops_v0mimir1.Config{
			NotifierConfig:    receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:        httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			APIKey:            receivers.Secret(c.APIKey),
			APIURL:            (*receivers.URL)(c.APIURL),
			RoutingKey:        c.RoutingKey,
			MessageType:       c.MessageType,
			StateMessage:      c.StateMessage,
			EntityDisplayName: c.EntityDisplayName,
			MonitoringTool:    c.MonitoringTool,
			CustomFields:      c.CustomFields,
		})
	}

	for _, c := range r.SNSConfigs {
		def.SNSConfigs = append(def.SNSConfigs, &sns_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			APIUrl:         c.APIUrl,
			Sigv4: sns_v0mimir1.SigV4Config{
				Region:    c.Sigv4.Region,
				AccessKey: c.Sigv4.AccessKey,
				SecretKey: receivers.Secret(c.Sigv4.SecretKey),
				Profile:   c.Sigv4.Profile,
				RoleARN:   c.Sigv4.RoleARN,
			},
			TopicARN:    c.TopicARN,
			PhoneNumber: c.PhoneNumber,
			TargetARN:   c.TargetARN,
			Subject:     c.Subject,
			Message:     c.Message,
			Attributes:  c.Attributes,
		})
	}

	for _, c := range r.TelegramConfigs {
		def.TelegramConfigs = append(def.TelegramConfigs, &telegram_v0mimir1.Config{
			NotifierConfig:       receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:           httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			APIUrl:               (*receivers.URL)(c.APIUrl),
			BotToken:             receivers.Secret(c.BotToken),
			ChatID:               c.ChatID,
			MessageThreadID:      c.MessageThreadID,
			Message:              c.Message,
			DisableNotifications: c.DisableNotifications,
			ParseMode:            c.ParseMode,
		})
	}

	for _, c := range r.WebexConfigs {
		def.WebexConfigs = append(def.WebexConfigs, &webex_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			APIURL:         (*receivers.URL)(c.APIURL),
			Message:        c.Message,
			RoomID:         c.RoomID,
		})
	}

	for _, c := range r.MSTeamsConfigs {
		def.MSTeamsConfigs = append(def.MSTeamsConfigs, &teams_v0mimir1.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			WebhookURL:     (*receivers.SecretURL)(c.WebhookURL),
			Title:          c.Title,
			Summary:        c.Summary,
			Text:           c.Text,
		})
	}

	for _, c := range r.MSTeamsV2Configs {
		def.MSTeamsV2Configs = append(def.MSTeamsV2Configs, &teams_v0mimir2.Config{
			NotifierConfig: receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			WebhookURL:     (*receivers.SecretURL)(c.WebhookURL),
			Title:          c.Title,
			Text:           c.Text,
		})
	}

	for _, c := range r.JiraConfigs {
		def.JiraConfigs = append(def.JiraConfigs, &jira_v0mimir1.Config{
			NotifierConfig:    receivers.NotifierConfig(c.NotifierConfig),
			HTTPConfig:        httpcfg.FromCommonHTTPClientConfig(c.HTTPConfig),
			APIURL:            (*receivers.URL)(c.APIURL),
			APIType:           c.APIType,
			Project:           c.Project,
			Summary:           jira_v0mimir1.JiraFieldConfig{Template: c.Summary.Template, EnableUpdate: c.Summary.EnableUpdate},
			Description:       jira_v0mimir1.JiraFieldConfig{Template: c.Description.Template, EnableUpdate: c.Description.EnableUpdate},
			Labels:            c.Labels,
			Priority:          c.Priority,
			IssueType:         c.IssueType,
			ReopenTransition:  c.ReopenTransition,
			ResolveTransition: c.ResolveTransition,
			WontFixResolution: c.WontFixResolution,
			ReopenDuration:    c.ReopenDuration,
			Fields:            c.Fields,
		})
	}

	return def
}

// DefinitionReceiverToUpstreamReceiver converts a Receiver to an upstream alertmanager config.Receiver.
func DefinitionReceiverToUpstreamReceiver(r Receiver) config.Receiver {
	upstream := config.Receiver{Name: r.Name}

	for _, c := range r.DiscordConfigs {
		upstream.DiscordConfigs = append(upstream.DiscordConfigs, &discord.DiscordConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			WebhookURL:     (*amcommoncfg.SecretURL)(c.WebhookURL),
			Content:        c.Content,
			Title:          c.Title,
			Message:        c.Message,
			Username:       c.Username,
			AvatarURL:      c.AvatarURL,
		})
	}

	for _, c := range r.EmailConfigs {
		var threading config.ThreadingConfig
		if c.Threading != nil {
			threading = config.ThreadingConfig(*c.Threading)
		}
		var tlsConfig *commonconfig.TLSConfig
		if c.TLSConfig != nil {
			tlsConfig = new(httpcfg.ToCommonTLSConfig(*c.TLSConfig))
		}
		var forceImplicitTLS *bool
		switch c.ForceImplicitTLS {
		case email_v0mimir1.ImplicitTLSOn:
			forceImplicitTLS = new(true)
		case email_v0mimir1.ImplicitTLSOff:
			forceImplicitTLS = new(false)
		case "", email_v0mimir1.ImplicitTLSAuto:
			// Keep nil for port-based inference.
		}
		upstream.EmailConfigs = append(upstream.EmailConfigs, &config.EmailConfig{
			NotifierConfig:   amcommoncfg.NotifierConfig(c.NotifierConfig),
			To:               c.To,
			From:             c.From,
			Hello:            c.Hello,
			Smarthost:        config.HostPort(c.Smarthost),
			AuthUsername:     c.AuthUsername,
			AuthPassword:     commonconfig.Secret(c.AuthPassword),
			AuthSecret:       commonconfig.Secret(c.AuthSecret),
			AuthIdentity:     c.AuthIdentity,
			Headers:          c.Headers,
			HTML:             c.HTML,
			Text:             c.Text,
			RequireTLS:       c.RequireTLS,
			TLSConfig:        tlsConfig,
			ForceImplicitTLS: forceImplicitTLS,
			Threading:        threading,
		})
	}

	for _, c := range r.PagerdutyConfigs {
		upstream.PagerdutyConfigs = append(upstream.PagerdutyConfigs, &pagerduty.PagerdutyConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			ServiceKey:     commonconfig.Secret(c.ServiceKey),
			RoutingKey:     commonconfig.Secret(c.RoutingKey),
			URL:            (*amcommoncfg.URL)(c.URL),
			Client:         c.Client,
			ClientURL:      c.ClientURL,
			Description:    c.Description,
			Details:        c.Details,
			Images:         pagerdutyImagesToUpstream(c.Images),
			Links:          pagerdutyLinksToUpstream(c.Links),
			Source:         c.Source,
			Severity:       c.Severity,
			Class:          c.Class,
			Component:      c.Component,
			Group:          c.Group,
			Timeout:        time.Duration(c.Timeout),
		})
	}

	for _, c := range r.SlackConfigs {
		upstream.SlackConfigs = append(upstream.SlackConfigs, &config.SlackConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			APIURL:         (*amcommoncfg.SecretURL)(c.APIURL),
			Channel:        c.Channel,
			Username:       c.Username,
			Color:          c.Color,
			Title:          c.Title,
			TitleLink:      c.TitleLink,
			Pretext:        c.Pretext,
			Text:           c.Text,
			Fields:         slackFieldsToUpstream(c.Fields),
			ShortFields:    c.ShortFields,
			Footer:         c.Footer,
			Fallback:       c.Fallback,
			CallbackID:     c.CallbackID,
			IconEmoji:      c.IconEmoji,
			IconURL:        c.IconURL,
			ImageURL:       c.ImageURL,
			ThumbURL:       c.ThumbURL,
			LinkNames:      c.LinkNames,
			MrkdwnIn:       c.MrkdwnIn,
			Actions:        slackActionsToUpstream(c.Actions),
		})
	}

	for _, c := range r.WebhookConfigs {
		var url amcommoncfg.SecretTemplateURL
		if c.URL != nil {
			url = amcommoncfg.SecretTemplateURL(*c.URL)
		}
		var payload any
		if c.Payload != nil {
			payload = c.Payload.Value
		}
		cfg := &webhook.WebhookConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			URL:            url,
			MaxAlerts:      c.MaxAlerts,
			Timeout:        time.Duration(c.Timeout),
			Payload:        payload,
		}
		upstream.WebhookConfigs = append(upstream.WebhookConfigs, cfg)
	}

	for _, c := range r.OpsGenieConfigs {
		responders := make([]opsgenie.OpsGenieConfigResponder, len(c.Responders))
		for i, r := range c.Responders {
			responders[i] = opsgenie.OpsGenieConfigResponder{
				ID:       r.ID,
				Name:     r.Name,
				Username: r.Username,
				Type:     r.Type,
			}
		}
		upstream.OpsGenieConfigs = append(upstream.OpsGenieConfigs, &opsgenie.OpsGenieConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			APIKey:         commonconfig.Secret(c.APIKey),
			APIURL:         (*amcommoncfg.URL)(c.APIURL),
			Message:        c.Message,
			Description:    c.Description,
			Source:         c.Source,
			Details:        c.Details,
			Entity:         c.Entity,
			Responders:     responders,
			Actions:        c.Actions,
			Tags:           c.Tags,
			Note:           c.Note,
			Priority:       c.Priority,
			UpdateAlerts:   c.UpdateAlerts,
		})
	}

	for _, c := range r.WechatConfigs {
		upstream.WechatConfigs = append(upstream.WechatConfigs, &config.WechatConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			APISecret:      commonconfig.Secret(c.APISecret),
			CorpID:         c.CorpID,
			Message:        c.Message,
			APIURL:         (*amcommoncfg.URL)(c.APIURL),
			ToUser:         c.ToUser,
			ToParty:        c.ToParty,
			ToTag:          c.ToTag,
			AgentID:        c.AgentID,
			MessageType:    c.MessageType,
		})
	}

	for _, c := range r.PushoverConfigs {
		cfg := &config.PushoverConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			UserKey:        commonconfig.Secret(c.UserKey),
			Token:          commonconfig.Secret(c.Token),
			Title:          c.Title,
			Message:        c.Message,
			URL:            c.URL,
			URLTitle:       c.URLTitle,
			Device:         c.Device,
			Sound:          c.Sound,
			Priority:       c.Priority,
			HTML:           c.HTML,
			Monospace:      c.Monospace,
		}
		setConfigDuration(&cfg.Retry, c.Retry)
		setConfigDuration(&cfg.Expire, c.Expire)
		setConfigDuration(&cfg.TTL, c.TTL)
		upstream.PushoverConfigs = append(upstream.PushoverConfigs, cfg)
	}

	for _, c := range r.VictorOpsConfigs {
		upstream.VictorOpsConfigs = append(upstream.VictorOpsConfigs, &config.VictorOpsConfig{
			NotifierConfig:    amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:        c.HTTPConfig.ToCommonHTTPClientConfig(),
			APIKey:            commonconfig.Secret(c.APIKey),
			APIURL:            (*amcommoncfg.URL)(c.APIURL),
			RoutingKey:        c.RoutingKey,
			MessageType:       c.MessageType,
			StateMessage:      c.StateMessage,
			EntityDisplayName: c.EntityDisplayName,
			MonitoringTool:    c.MonitoringTool,
			CustomFields:      c.CustomFields,
		})
	}

	for _, c := range r.SNSConfigs {
		sns := &config.SNSConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			APIUrl:         c.APIUrl,
			TopicARN:       c.TopicARN,
			PhoneNumber:    c.PhoneNumber,
			TargetARN:      c.TargetARN,
			Subject:        c.Subject,
			Message:        c.Message,
			Attributes:     c.Attributes,
		}
		// Fields are set one by one so this does not name the SigV4Config type, which the
		// fork moved from prometheus/common/sigv4 to prometheus/sigv4.
		sns.Sigv4.Region = c.Sigv4.Region
		sns.Sigv4.AccessKey = c.Sigv4.AccessKey
		sns.Sigv4.SecretKey = commonconfig.Secret(c.Sigv4.SecretKey)
		sns.Sigv4.Profile = c.Sigv4.Profile
		sns.Sigv4.RoleARN = c.Sigv4.RoleARN
		upstream.SNSConfigs = append(upstream.SNSConfigs, sns)
	}

	for _, c := range r.TelegramConfigs {
		upstream.TelegramConfigs = append(upstream.TelegramConfigs, &telegram.TelegramConfig{
			NotifierConfig:       amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:           c.HTTPConfig.ToCommonHTTPClientConfig(),
			APIUrl:               (*amcommoncfg.URL)(c.APIUrl),
			BotToken:             commonconfig.Secret(c.BotToken),
			ChatID:               c.ChatID,
			MessageThreadID:      c.MessageThreadID,
			Message:              c.Message,
			DisableNotifications: c.DisableNotifications,
			ParseMode:            c.ParseMode,
		})
	}

	for _, c := range r.WebexConfigs {
		upstream.WebexConfigs = append(upstream.WebexConfigs, &config.WebexConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			APIURL:         (*amcommoncfg.URL)(c.APIURL),
			Message:        c.Message,
			RoomID:         c.RoomID,
		})
	}

	for _, c := range r.MSTeamsConfigs {
		upstream.MSTeamsConfigs = append(upstream.MSTeamsConfigs, &msteams.MSTeamsConfig{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			WebhookURL:     (*amcommoncfg.SecretURL)(c.WebhookURL),
			Title:          c.Title,
			Summary:        c.Summary,
			Text:           c.Text,
		})
	}

	for _, c := range r.MSTeamsV2Configs {
		upstream.MSTeamsV2Configs = append(upstream.MSTeamsV2Configs, &msteamsv2.MSTeamsV2Config{
			NotifierConfig: amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:     c.HTTPConfig.ToCommonHTTPClientConfig(),
			WebhookURL:     (*amcommoncfg.SecretURL)(c.WebhookURL),
			Title:          c.Title,
			Text:           c.Text,
		})
	}

	for _, c := range r.JiraConfigs {
		upstream.JiraConfigs = append(upstream.JiraConfigs, &jira.JiraConfig{
			NotifierConfig:    amcommoncfg.NotifierConfig(c.NotifierConfig),
			HTTPConfig:        c.HTTPConfig.ToCommonHTTPClientConfig(),
			APIURL:            (*amcommoncfg.URL)(c.APIURL),
			APIType:           c.APIType,
			Project:           c.Project,
			Summary:           jira.JiraFieldConfig{Template: c.Summary.Template, EnableUpdate: c.Summary.EnableUpdate},
			Description:       jira.JiraFieldConfig{Template: c.Description.Template, EnableUpdate: c.Description.EnableUpdate},
			Labels:            c.Labels,
			Priority:          c.Priority,
			IssueType:         c.IssueType,
			ReopenTransition:  c.ReopenTransition,
			ResolveTransition: c.ResolveTransition,
			WontFixResolution: c.WontFixResolution,
			ReopenDuration:    c.ReopenDuration,
			Fields:            c.Fields,
		})
	}

	return upstream
}

// setConfigDuration sets a duration field in an upstream alertmanager config struct via reflection.
// The upstream alertmanager defines an unexported 'duration' type (underlying type int64) that
// cannot be assigned to directly from outside the package.
func setConfigDuration(ptr any, d pushover_v0mimir1.FractionalDuration) {
	v := reflect.ValueOf(ptr)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		return
	}
	v.Elem().SetInt(int64(d))
}

func pagerdutyImagesToLocal(images []pagerduty.PagerdutyImage) []pagerduty_v0mimir1.PagerdutyImage {
	if images == nil {
		return nil
	}
	out := make([]pagerduty_v0mimir1.PagerdutyImage, len(images))
	for i, img := range images {
		out[i] = pagerduty_v0mimir1.PagerdutyImage(img)
	}
	return out
}

func pagerdutyLinksToLocal(links []pagerduty.PagerdutyLink) []pagerduty_v0mimir1.PagerdutyLink {
	if links == nil {
		return nil
	}
	out := make([]pagerduty_v0mimir1.PagerdutyLink, len(links))
	for i, link := range links {
		out[i] = pagerduty_v0mimir1.PagerdutyLink(link)
	}
	return out
}

func pagerdutyImagesToUpstream(images []pagerduty_v0mimir1.PagerdutyImage) []pagerduty.PagerdutyImage {
	if images == nil {
		return nil
	}
	out := make([]pagerduty.PagerdutyImage, len(images))
	for i, img := range images {
		out[i] = pagerduty.PagerdutyImage(img)
	}
	return out
}

func pagerdutyLinksToUpstream(links []pagerduty_v0mimir1.PagerdutyLink) []pagerduty.PagerdutyLink {
	if links == nil {
		return nil
	}
	out := make([]pagerduty.PagerdutyLink, len(links))
	for i, link := range links {
		out[i] = pagerduty.PagerdutyLink(link)
	}
	return out
}

func slackFieldsToLocal(fields []*config.SlackField) []*slack_v0mimir1.SlackField {
	if fields == nil {
		return nil
	}
	out := make([]*slack_v0mimir1.SlackField, len(fields))
	for i, f := range fields {
		out[i] = (*slack_v0mimir1.SlackField)(f)
	}
	return out
}

func slackFieldsToUpstream(fields []*slack_v0mimir1.SlackField) []*config.SlackField {
	if fields == nil {
		return nil
	}
	out := make([]*config.SlackField, len(fields))
	for i, f := range fields {
		out[i] = (*config.SlackField)(f)
	}
	return out
}

func slackActionsToLocal(actions []*config.SlackAction) []*slack_v0mimir1.SlackAction {
	if actions == nil {
		return nil
	}
	out := make([]*slack_v0mimir1.SlackAction, len(actions))
	for i, a := range actions {
		out[i] = &slack_v0mimir1.SlackAction{
			Type:         a.Type,
			Text:         a.Text,
			URL:          a.URL,
			Style:        a.Style,
			Name:         a.Name,
			Value:        a.Value,
			ConfirmField: (*slack_v0mimir1.SlackConfirmationField)(a.ConfirmField),
		}
	}
	return out
}

func slackActionsToUpstream(actions []*slack_v0mimir1.SlackAction) []*config.SlackAction {
	if actions == nil {
		return nil
	}
	out := make([]*config.SlackAction, len(actions))
	for i, a := range actions {
		out[i] = &config.SlackAction{
			Type:         a.Type,
			Text:         a.Text,
			URL:          a.URL,
			Style:        a.Style,
			Name:         a.Name,
			Value:        a.Value,
			ConfirmField: (*config.SlackConfirmationField)(a.ConfirmField),
		}
	}
	return out
}
