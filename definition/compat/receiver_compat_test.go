package compat_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	jsoniter "github.com/json-iterator/go"
	"github.com/prometheus/alertmanager/config"
	"github.com/prometheus/alertmanager/notify/test"
	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"
	"gopkg.in/yaml.v2"

	"github.com/grafana/alerting/definition/compat"
	"github.com/grafana/alerting/notify"
	"github.com/grafana/alerting/notify/notifytest"
	"github.com/grafana/alerting/receivers"
	discord_v0mimir1 "github.com/grafana/alerting/receivers/discord/v0mimir1"
	jira_v0mimir1 "github.com/grafana/alerting/receivers/jira/v0mimir1"
	pagerduty_v0mimir1 "github.com/grafana/alerting/receivers/pagerduty/v0mimir1"
	pushover_v0mimir1 "github.com/grafana/alerting/receivers/pushover/v0mimir1"
	"github.com/grafana/alerting/receivers/schema"
	telegram_v0mimir1 "github.com/grafana/alerting/receivers/telegram/v0mimir1"
	receiversTesting "github.com/grafana/alerting/receivers/testing"
	victorops_v0mimir1 "github.com/grafana/alerting/receivers/victorops/v0mimir1"
	webhook_v0mimir1 "github.com/grafana/alerting/receivers/webhook/v0mimir1"
	"github.com/grafana/alerting/templates"
)

func TestRoundTrip_DefinitionToUpstreamToDefinition(t *testing.T) {
	original, err := notifytest.GetMimirReceiverWithAllIntegrations()
	require.NoError(t, err)

	upstream := compat.DefinitionReceiverToUpstreamReceiver(original)
	roundTripped := compat.UpstreamReceiverToDefinitionReceiver(upstream)

	// A missing legacy setting reimports as the explicit auto option.
	require.Empty(t, original.EmailConfigs[0].ForceImplicitTLS)
	original.EmailConfigs[0].ForceImplicitTLS = "auto"
	require.Equal(t, original, roundTripped)
}

func TestWebhookCompatGrafanaImport(t *testing.T) {
	const minimal = `
route:
  receiver: webhook
receivers:
- name: webhook
  webhook_configs:
  - url: 'http://localhost:8080/{{ .Status }}'
`
	const global = `global:
  http_config:
    follow_redirects: false
    authorization:
      credentials: test-webhook-credential
`
	const structured = global + minimal + `    max_alerts: 3
    timeout: 2s
    payload:
      entries:
      - value: '{{ .Receiver }}'
        empty: ''
        nil_value: null
        max: 18446744073709551615
`
	for _, parser := range []struct {
		name string
		load func(string) (*config.Config, error)
	}{
		{"fork loader", config.Load},
		{"Grafana strict YAML v3", func(input string) (*config.Config, error) {
			// Grafana ExtraConfiguration.parsePrometheusConfig uses this decoder
			// on the fork's config.Config, with KnownFields for new submissions.
			var cfg config.Config
			decoder := yamlv3.NewDecoder(strings.NewReader(input))
			decoder.KnownFields(true)
			return &cfg, decoder.Decode(&cfg)
		}},
	} {
		for _, tc := range []struct {
			name, input, timeoutJSON, storeErr string
			upstreamTimeout, reloadedTimeout   time.Duration
			structured, parseErr               bool
		}{
			{name: "URL only", input: minimal, timeoutJSON: `"0s"`},
			{name: "structured", input: structured, timeoutJSON: `"2s"`, upstreamTimeout: 2 * time.Second, reloadedTimeout: 2 * time.Second, structured: true},
			{name: "millisecond boundary", input: minimal + "    timeout: 1ms\n", timeoutJSON: `"1ms"`, upstreamTimeout: time.Millisecond, reloadedTimeout: time.Millisecond},
			{name: "below millisecond", input: minimal + "    timeout: 500us\n", timeoutJSON: `"0s"`, upstreamTimeout: 500 * time.Microsecond},
			{name: "fractional millisecond", input: minimal + "    timeout: 1500us\n", timeoutJSON: `"1ms"`, upstreamTimeout: 1500 * time.Microsecond, reloadedTimeout: time.Millisecond},
			{name: "negative", input: minimal + "    timeout: -1s\n", timeoutJSON: `"0s"`, upstreamTimeout: -time.Second},
			{name: "numeric and string key collision", input: minimal + "    payload: {0x2a: numeric, '42': string}\n", storeErr: `mapping key "42" already defined`},
			{name: "old fork day unit", input: minimal + "    timeout: 1d\n", parseErr: true},
		} {
			t.Run(parser.name+"/"+tc.name, func(t *testing.T) {
				upstream, err := parser.load(tc.input)
				if tc.parseErr {
					require.ErrorContains(t, err, "1d")
					return
				}
				require.NoError(t, err)
				require.Len(t, upstream.Receivers, 1)
				original := upstream.Receivers[0]
				require.Equal(t, tc.upstreamTimeout, original.WebhookConfigs[0].Timeout)
				local := compat.UpstreamReceiverToDefinitionReceiver(original)
				require.Equal(t, max(tc.upstreamTimeout, 0), time.Duration(local.WebhookConfigs[0].Timeout))
				// Match Grafana findUnsupportedReceiverFields' complete typed comparison.
				cmpOpts := cmp.Options{cmp.Exporter(func(reflect.Type) bool { return true }), cmpopts.EquateEmpty()}
				roundTripped := compat.DefinitionReceiverToUpstreamReceiver(local)
				if tc.upstreamTimeout < 0 {
					// Grafana rejects this difference before storage. Check Alerting storage separately below.
					require.Zero(t, roundTripped.WebhookConfigs[0].Timeout)
					require.Contains(t, cmp.Diff(original, roundTripped, cmpOpts), "Timeout")
					cmpOpts = append(cmpOpts, cmpopts.IgnoreFields(*original.WebhookConfigs[0], "Timeout"))
				}
				require.Empty(t, cmp.Diff(original, roundTripped, cmpOpts))

				integrations, err := notify.ConfigReceiverToMimirIntegrations(local)
				require.NoError(t, err)
				require.Len(t, integrations, 1)
				require.Equal(t, schema.V0mimir1, integrations[0].Schema.Version)
				settings, err := integrations[0].ConfigJSON()
				if tc.storeErr != "" {
					require.ErrorContains(t, err, tc.storeErr)
					require.Nil(t, settings)
					return
				}
				require.NoError(t, err)
				var wire struct {
					Timeout json.RawMessage `json:"timeout"`
					Payload json.RawMessage `json:"payload"`
				}
				require.NoError(t, json.Unmarshal(settings, &wire))
				require.Equal(t, tc.timeoutJSON, string(wire.Timeout))
				decrypt := receiversTesting.DecryptForTesting(nil)
				loaded, err := webhook_v0mimir1.NewConfig(settings, decrypt)
				require.NoError(t, err)
				require.Equal(t, `http://localhost:8080/{{ .Status }}`, loaded.URL.String())
				require.Equal(t, tc.reloadedTimeout, time.Duration(loaded.Timeout))
				n, err := webhook_v0mimir1.Factory.NewNotifier(settings, decrypt, receivers.Metadata{}, receivers.NotifierOpts{
					Template: &templates.Template{Template: test.CreateTmpl(t)}, Logger: log.NewNopLogger(),
				})
				require.NoError(t, err)
				require.True(t, n.SendResolved())
				if !tc.structured {
					require.Nil(t, wire.Payload)
					require.Nil(t, loaded.Payload)
					require.Zero(t, loaded.MaxAlerts)
					return
				}
				var source string
				require.NoError(t, json.Unmarshal(wire.Payload, &source))
				require.NotEmpty(t, source)
				require.EqualValues(t, 3, loaded.MaxAlerts)
				httpConfig := loaded.HTTPConfig.ToCommonHTTPClientConfig()
				require.False(t, httpConfig.FollowRedirects)
				require.NotNil(t, httpConfig.Authorization)
				require.Equal(t, "test-webhook-credential", string(httpConfig.Authorization.Credentials))
				local.WebhookConfigs[0] = &loaded
				reloaded := compat.DefinitionReceiverToUpstreamReceiver(local)
				require.Equal(t, map[string]any{"entries": []any{map[string]any{
					"value": `{{ .Receiver }}`, "empty": "", "nil_value": nil,
					"max": uint64(18446744073709551615),
				}}}, reloaded.WebhookConfigs[0].Payload)
				for _, marshal := range []func(any) ([]byte, error){yaml.Marshal, json.Marshal, jsoniter.ConfigCompatibleWithStandardLibrary.Marshal} {
					redacted, err := marshal(local)
					require.NoError(t, err)
					require.NotContains(t, string(redacted), "localhost:8080")
					require.NotContains(t, string(redacted), "test-webhook-credential")
				}
			})
		}
	}
}

func TestDiscordCompatGrafanaImport(t *testing.T) {
	const input = `
global:
  http_config:
    proxy_url: http://proxy.example.com:3128
route:
  receiver: discord
receivers:
- name: discord
  discord_configs:
  - webhook_url: https://example.com/webhook
    content: '{{ .Status }}'
    username: Alertmanager
    avatar_url: https://example.com/avatar.png
  - webhook_url: https://example.com/defaults
`
	var upstream config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&upstream))
	require.Len(t, upstream.Receivers, 1)
	original := upstream.Receivers[0]
	require.Len(t, original.DiscordConfigs, 2)
	rc := original.DiscordConfigs[0]
	require.Equal(t, "{{ .Status }}", rc.Content)
	require.Equal(t, "Alertmanager", rc.Username)
	require.Equal(t, "https://example.com/avatar.png", rc.AvatarURL)
	require.True(t, rc.VSendResolved)
	require.Equal(t, `{{ template "discord.default.title" . }}`, rc.Title)
	require.Equal(t, `{{ template "discord.default.message" . }}`, rc.Message)
	require.Same(t, upstream.Global.HTTPConfig, rc.HTTPConfig)
	require.Equal(t, "http://proxy.example.com:3128", rc.HTTPConfig.ProxyURL.String())

	local := compat.UpstreamReceiverToDefinitionReceiver(original)
	require.NoError(t, local.Validate())
	require.Equal(t, original, compat.DefinitionReceiverToUpstreamReceiver(local))

	converted, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
	require.NoError(t, err)
	require.Len(t, converted.GrafanaManagedReceivers, 2)
	for i, integration := range converted.GrafanaManagedReceivers {
		require.Equal(t, "discord", integration.Type)
		require.Equal(t, string(schema.V0mimir1), integration.Version)
		var settings map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(integration.Settings, &settings))
		if i == 0 {
			require.JSONEq(t, `"{{ .Status }}"`, string(settings["content"]))
			require.JSONEq(t, `"Alertmanager"`, string(settings["username"]))
			require.JSONEq(t, `"https://example.com/avatar.png"`, string(settings["avatar_url"]))
		} else {
			require.NotContains(t, settings, "content")
			require.NotContains(t, settings, "username")
			require.NotContains(t, settings, "avatar_url")
		}
		loaded, err := discord_v0mimir1.NewConfig(json.RawMessage(integration.Settings), receiversTesting.DecryptForTesting(nil))
		require.NoError(t, err)
		require.Equal(t, local.DiscordConfigs[i], &loaded)
	}
}

func TestDiscordCompatRejectsMissingConfigOnImport(t *testing.T) {
	const input = `
route:
  receiver: discord
receivers:
- name: discord
  discord_configs:
  -
`
	var upstream config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.ErrorContains(t, decoder.Decode(&upstream), "missing discord config")
}

func TestWeChatCompatPreservesScalarAPISecret(t *testing.T) {
	const input = `
global:
  wechat_api_url: https://example.com/wechat/
  wechat_api_corp_id: synthetic-corp
  wechat_api_secret: ' global secret '
route:
  receiver: wechat
receivers:
  - name: wechat
    wechat_configs:
      - to_user: inherited
      - to_user: override
        api_secret: ' receiver secret '
`
	var upstream config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&upstream))
	require.Len(t, upstream.Receivers, 1)
	original := upstream.Receivers[0]

	local := compat.UpstreamReceiverToDefinitionReceiver(original)
	require.Len(t, local.WechatConfigs, 2)
	require.Equal(t, " global secret ", string(local.WechatConfigs[0].APISecret))
	require.Equal(t, " receiver secret ", string(local.WechatConfigs[1].APISecret))
	require.NoError(t, local.Validate())
	require.Equal(t, original, compat.DefinitionReceiverToUpstreamReceiver(local))
}

func TestVictorOpsCompatPreservesScalarAPIKey(t *testing.T) {
	cfg := victorops_v0mimir1.GetFullValidConfig()
	original := compat.Receiver{VictorOpsConfigs: []*victorops_v0mimir1.Config{&cfg}}

	upstream := compat.DefinitionReceiverToUpstreamReceiver(original)
	require.Len(t, upstream.VictorOpsConfigs, 1)
	require.Equal(t, string(cfg.APIKey), string(upstream.VictorOpsConfigs[0].APIKey))
	require.Empty(t, upstream.VictorOpsConfigs[0].APIKeyFile)
	require.Equal(t, original, compat.UpstreamReceiverToDefinitionReceiver(upstream))
}

func TestVictorOpsCompatGrafanaImport(t *testing.T) {
	const input = `
global:
  victorops_api_url: https://example.com/victorops
  victorops_api_key: synthetic-global-key
route:
  receiver: victorops
receivers:
  - name: victorops
    victorops_configs:
      - routing_key: inherited
      - routing_key: override
        api_key: synthetic-receiver-key
`
	var upstream config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&upstream))
	require.Len(t, upstream.Receivers, 1)
	original := upstream.Receivers[0]

	converted := compat.UpstreamReceiverToDefinitionReceiver(original)
	require.Len(t, converted.VictorOpsConfigs, 2)
	require.Equal(t, "synthetic-global-key", string(converted.VictorOpsConfigs[0].APIKey))
	require.Equal(t, "synthetic-receiver-key", string(converted.VictorOpsConfigs[1].APIKey))
	require.Equal(t, original, compat.DefinitionReceiverToUpstreamReceiver(converted))
}

func TestTelegramCompatGrafanaImport(t *testing.T) {
	const input = `
global:
  telegram_bot_token: synthetic-global-token
route:
  receiver: telegram
receivers:
  - name: telegram
    telegram_configs:
      - chat_id: 1234
        message_thread_id: 1357
      - chat_id: 5678
`
	var upstream config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&upstream))
	require.Len(t, upstream.Receivers, 1)
	original := upstream.Receivers[0]
	require.Len(t, original.TelegramConfigs, 2)
	require.Equal(t, 1357, original.TelegramConfigs[0].MessageThreadID)
	require.Equal(t, "synthetic-global-token", string(original.TelegramConfigs[0].BotToken))

	local := compat.UpstreamReceiverToDefinitionReceiver(original)
	require.NoError(t, local.Validate())
	require.Len(t, local.TelegramConfigs, 2)
	require.Equal(t, 1357, local.TelegramConfigs[0].MessageThreadID)
	require.Equal(t, original, compat.DefinitionReceiverToUpstreamReceiver(local))

	converted, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
	require.NoError(t, err)
	require.Len(t, converted.GrafanaManagedReceivers, 2)
	for i, want := range []int{1357, 0} {
		integration := converted.GrafanaManagedReceivers[i]
		require.Equal(t, "telegram", integration.Type)
		require.Equal(t, string(schema.V0mimir1), integration.Version)
		var settings map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(integration.Settings, &settings))
		if want == 0 {
			require.NotContains(t, settings, "message_thread_id")
		} else {
			require.Equal(t, json.RawMessage(`1357`), settings["message_thread_id"])
		}
		loaded, err := telegram_v0mimir1.NewConfig(json.RawMessage(integration.Settings), receiversTesting.DecryptForTesting(nil))
		require.NoError(t, err)
		require.Equal(t, want, loaded.MessageThreadID)
	}
}

func TestPagerDutyCompatGrafanaImport(t *testing.T) {
	const input = `
global:
  pagerduty_url: https://example.org/pagerduty
  http_config:
    follow_redirects: false
    proxy_url: http://proxy.example.org
route:
  receiver: pagerduty
receivers:
  - name: pagerduty
    pagerduty_configs:
      - routing_key: test
        timeout: 1200ms
        details:
          flat: ''
          id: 18446744073709551615
          nested:
            blank: ''
            missing: null
            list: [true, 9007199254740993, '', null, {blank: '', missing: null, __id: user-value}]
`
	// Grafana's strict extra config decoder uses YAML v3, not config.Load's v2 decoder.
	var upstream config.Config
	decoder := yamlv3.NewDecoder(strings.NewReader(input))
	decoder.KnownFields(true)
	require.NoError(t, decoder.Decode(&upstream))
	require.Len(t, upstream.Receivers, 1)
	original := upstream.Receivers[0]
	local := compat.UpstreamReceiverToDefinitionReceiver(original)

	// Grafana compares the upstream receivers before it serializes settings.
	roundTripped := compat.DefinitionReceiverToUpstreamReceiver(local)
	require.Empty(t, cmp.Diff(original, roundTripped,
		cmp.Exporter(func(reflect.Type) bool { return true }), cmpopts.EquateEmpty()))

	const expectedDetails = `{
		"flat":"",
		"id":18446744073709551615,
		"nested":{"blank":"","missing":null,"list":[true,9007199254740993,"",null,{"blank":"","missing":null,"__id":"user-value"}]},
		"firing":"{{ .Alerts.Firing | toJson }}",
		"resolved":"{{ .Alerts.Resolved | toJson }}",
		"num_firing":"{{ .Alerts.Firing | len }}",
		"num_resolved":"{{ .Alerts.Resolved | len }}"
	}`

	// The API settings must preserve the imported values before any UI processing.
	require.NoError(t, local.Validate())
	apiReceiver, err := notify.PostableMimirReceiverToPostableGrafanaReceiver(local)
	require.NoError(t, err)
	require.Len(t, apiReceiver.GrafanaManagedReceivers, 1)
	settings := apiReceiver.GrafanaManagedReceivers[0].Settings
	var wire struct {
		RoutingKey string          `json:"routing_key"`
		Timeout    string          `json:"timeout"`
		Details    json.RawMessage `json:"details"`
	}
	require.NoError(t, json.Unmarshal(settings, &wire))
	require.Equal(t, "test", wire.RoutingKey)
	require.Equal(t, "1s200ms", wire.Timeout)
	require.JSONEq(t, expectedDetails, string(wire.Details))
	require.Contains(t, string(wire.Details), `[true,9007199254740993,`)
	require.Contains(t, string(wire.Details), `"id":18446744073709551615`)
}

func TestPagerDutyCompatConvertsStoredDetailsNumbers(t *testing.T) {
	const settings = `{
		"url":"https://example.org","routing_key":"test",
		"details":{"nested":{"items":[123,9007199254740993,18446744073709551615,0.123456789012345678901,1e400,null,""]}}
	}`
	cfg, err := pagerduty_v0mimir1.NewConfig(json.RawMessage(settings), receiversTesting.DecryptForTesting(nil))
	require.NoError(t, err)

	converted := compat.DefinitionReceiverToUpstreamReceiver(compat.Receiver{PagerdutyConfigs: []*pagerduty_v0mimir1.Config{&cfg}})
	require.Len(t, converted.PagerdutyConfigs, 1)
	upstream := converted.PagerdutyConfigs[0]
	encoded, err := json.Marshal(upstream.Details["nested"])
	require.NoError(t, err)
	require.Equal(t, `{"items":[123,9007199254740993,18446744073709551615,0.12345678901234568,"1e400",null,""]}`, string(encoded))
}

func TestPagerDutyCompatTimeout(t *testing.T) {
	for _, tc := range []struct {
		name      string
		yamlValue string
		upstream  time.Duration
		converted time.Duration
	}{
		{name: "negative maps to zero", yamlValue: "-1s", upstream: -time.Second},
		{name: "positive keeps sub-millisecond precision", yamlValue: "250µs", upstream: 250 * time.Microsecond, converted: 250 * time.Microsecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var original config.Receiver
			input := "name: pagerduty\npagerduty_configs:\n  - routing_key: test\n    timeout: " + tc.yamlValue + "\n"
			require.NoError(t, yamlv3.Unmarshal([]byte(input), &original))
			require.Equal(t, tc.upstream, original.PagerdutyConfigs[0].Timeout)

			local := compat.UpstreamReceiverToDefinitionReceiver(original)
			require.Equal(t, tc.converted, time.Duration(local.PagerdutyConfigs[0].Timeout))
			reversed := compat.DefinitionReceiverToUpstreamReceiver(local)
			require.Equal(t, tc.converted, reversed.PagerdutyConfigs[0].Timeout)
		})
	}
}

func TestPushoverCompatPreservesFormattingAndRedactsCredentials(t *testing.T) {
	testCases := []struct {
		name      string
		html      bool
		monospace bool
	}{
		{name: "HTML", html: true, monospace: false},
		{name: "monospace", html: false, monospace: true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			original := pushover_v0mimir1.GetFullValidConfig()
			original.HTML = tc.html
			original.Monospace = tc.monospace

			upstream := compat.DefinitionReceiverToUpstreamReceiver(compat.Receiver{PushoverConfigs: []*pushover_v0mimir1.Config{&original}})
			require.Len(t, upstream.PushoverConfigs, 1)
			cfg := upstream.PushoverConfigs[0]
			require.Equal(t, tc.html, cfg.HTML)
			require.Equal(t, tc.monospace, cfg.Monospace)

			roundTripped := compat.UpstreamReceiverToDefinitionReceiver(upstream)
			require.Len(t, roundTripped.PushoverConfigs, 1)
			require.Equal(t, original, *roundTripped.PushoverConfigs[0])

			for _, config := range []any{cfg, roundTripped.PushoverConfigs[0]} {
				for _, marshal := range []func(any) ([]byte, error){json.Marshal, yaml.Marshal} {
					encoded, err := marshal(config)
					require.NoError(t, err)
					require.NotContains(t, string(encoded), string(original.UserKey))
					require.NotContains(t, string(encoded), string(original.Token))
				}
			}
		})
	}
}

func TestJiraCompatPreservesFieldConfig(t *testing.T) {
	testCases := []struct {
		name string
		v    *bool
	}{
		{name: "nil"},
		{name: "false", v: new(false)},
		{name: "true", v: new(true)},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			original := jira_v0mimir1.GetFullValidConfig()
			original.APIType = "datacenter"
			original.Summary.EnableUpdate = tc.v
			original.Description.EnableUpdate = tc.v

			upstream := compat.DefinitionReceiverToUpstreamReceiver(compat.Receiver{JiraConfigs: []*jira_v0mimir1.Config{&original}})
			roundTripped := compat.UpstreamReceiverToDefinitionReceiver(upstream)
			require.Equal(t, original, *roundTripped.JiraConfigs[0])
		})
	}
}
