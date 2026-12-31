package notify

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/receivers/alertmanager"
	"github.com/grafana/alerting/receivers/dingding"
	"github.com/grafana/alerting/receivers/discord"
	discordV0 "github.com/grafana/alerting/receivers/discord/v0mimir1"
	"github.com/grafana/alerting/receivers/email"
	emailV0 "github.com/grafana/alerting/receivers/email/v0mimir1"
	"github.com/grafana/alerting/receivers/farazsms"
	"github.com/grafana/alerting/receivers/googlechat"
	"github.com/grafana/alerting/receivers/jira"
	jiraV0 "github.com/grafana/alerting/receivers/jira/v0mimir1"
	"github.com/grafana/alerting/receivers/kafka"
	"github.com/grafana/alerting/receivers/line"
	"github.com/grafana/alerting/receivers/mqtt"
	"github.com/grafana/alerting/receivers/oncall"
	"github.com/grafana/alerting/receivers/opsgenie"
	opsgenieV0 "github.com/grafana/alerting/receivers/opsgenie/v0mimir1"
	"github.com/grafana/alerting/receivers/pagerduty"
	pagerdutyV0 "github.com/grafana/alerting/receivers/pagerduty/v0mimir1"
	"github.com/grafana/alerting/receivers/pushover"
	pushoverV0 "github.com/grafana/alerting/receivers/pushover/v0mimir1"
	"github.com/grafana/alerting/receivers/schema"
	"github.com/grafana/alerting/receivers/sensugo"
	"github.com/grafana/alerting/receivers/slack"
	slackV0 "github.com/grafana/alerting/receivers/slack/v0mimir1"
	"github.com/grafana/alerting/receivers/sns"
	snsV0 "github.com/grafana/alerting/receivers/sns/v0mimir1"
	"github.com/grafana/alerting/receivers/teams"
	msteamsV01 "github.com/grafana/alerting/receivers/teams/v0mimir1"
	msteamsV02 "github.com/grafana/alerting/receivers/teams/v0mimir2"
	"github.com/grafana/alerting/receivers/telegram"
	telegramV0 "github.com/grafana/alerting/receivers/telegram/v0mimir1"
	"github.com/grafana/alerting/receivers/threema"
	"github.com/grafana/alerting/receivers/victorops"
	victoropsV0 "github.com/grafana/alerting/receivers/victorops/v0mimir1"
	"github.com/grafana/alerting/receivers/webex"
	webexV0 "github.com/grafana/alerting/receivers/webex/v0mimir1"
	"github.com/grafana/alerting/receivers/webhook"
	webhookV0 "github.com/grafana/alerting/receivers/webhook/v0mimir1"
	"github.com/grafana/alerting/receivers/wechat"
	wechatV0 "github.com/grafana/alerting/receivers/wechat/v0mimir1"
	"github.com/grafana/alerting/receivers/wecom"
)

var (
	ErrUnknownIntegrationType = fmt.Errorf("unknown integration type")
)

// map of all known types including aliases and schema factories
var (
	allSchemas            map[schema.IntegrationType]receivers.Manifest
	aliasToType           map[schema.IntegrationType]schema.IntegrationType
	initSchemaOnce        sync.Once
	factoriesByConfigType map[reflect.Type]receivers.VersionFactory
)

func initSchemas() {
	allSchemas, aliasToType, factoriesByConfigType = buildSchemaRegistry()
}

// buildSchemaRegistry validates the manifests of all known integrations and builds the
// registry of schemas, aliases and factories used by initSchemas. Split out from
// initSchemas so it can be invoked directly in tests, independent of initSchemaOnce.
func buildSchemaRegistry() (map[schema.IntegrationType]receivers.Manifest, map[schema.IntegrationType]schema.IntegrationType, map[reflect.Type]receivers.VersionFactory) {
	all := []receivers.Manifest{
		alertmanager.Manifest,
		dingding.Manifest,
		discord.Manifest,
		email.Manifest,
		farazsms.Manifest,
		googlechat.Manifest,
		jira.Manifest,
		kafka.Manifest,
		line.Manifest,
		mqtt.Manifest,
		oncall.Manifest,
		opsgenie.Manifest,
		pagerduty.Manifest,
		pushover.Manifest,
		sensugo.Manifest,
		slack.Manifest,
		sns.Manifest,
		teams.Manifest,
		telegram.Manifest,
		threema.Manifest,
		victorops.Manifest,
		webex.Manifest,
		webhook.Manifest,
		wechat.Manifest,
		wecom.Manifest,
	}

	allSch := make(map[schema.IntegrationType]receivers.Manifest, len(all))
	aliases := make(map[schema.IntegrationType]schema.IntegrationType)
	factories := make(map[reflect.Type]receivers.VersionFactory)
	for _, sch := range all {
		if _, ok := allSch[sch.Type]; ok {
			// This panic will happen only if a new schema type or alias with duplicate name are defined. Should never happen.
			panic(fmt.Sprintf("duplicate schema type %s", sch.Type))
		}
		allSch[sch.Type] = sch
		for _, version := range sch.Versions {
			factory, ok := sch.GetFactoryForVersion(version.Version)
			if !ok {
				panic(fmt.Sprintf("missing factory for %s version %s", sch.Type, version.Version))
			}
			configType := factory.ConfigType()
			if _, ok := factories[configType]; ok {
				panic(fmt.Sprintf("duplicate factory config type %v", configType))
			}
			factories[configType] = factory
		}
		for _, t := range sch.GetAllTypes() {
			if t == sch.Type {
				continue
			}
			if _, ok := aliases[t]; ok {
				// This panic will happen only if a new schema type or alias with duplicate name are defined. Should never happen.
				panic(fmt.Sprintf("duplicate alias %s", t))
			}
			if _, ok := allSch[t]; ok {
				// This panic will happen only if a new schema type or alias with duplicate name are defined. Should never happen.
				panic(fmt.Sprintf("duplicate schema type %s", t))
			}
			aliases[t] = sch.Type
		}
	}
	return allSch, aliases, factories
}

// GetSchemaForAllIntegrations returns all known schema sorted by the main type.
func GetSchemaForAllIntegrations() []schema.IntegrationTypeSchema {
	initSchemaOnce.Do(initSchemas)

	seen := make(map[schema.IntegrationType]struct{}, len(allSchemas))
	result := make([]schema.IntegrationTypeSchema, 0, len(allSchemas))
	for t, sch := range allSchemas {
		if _, ok := seen[t]; ok {
			continue
		}
		result = append(result, sch.IntegrationTypeSchema)
		for _, t := range sch.GetAllTypes() {
			seen[t] = struct{}{}
		}
	}
	slices.SortFunc(result, func(a, b schema.IntegrationTypeSchema) int {
		return strings.Compare(string(a.Type), string(b.Type))
	})
	return result
}

// GetSchemaForIntegration returns the schema for a specific integration type of its alias.
func GetSchemaForIntegration(integrationType schema.IntegrationType) (schema.IntegrationTypeSchema, bool) {
	initSchemaOnce.Do(initSchemas)
	get := func(t schema.IntegrationType) (schema.IntegrationTypeSchema, bool) {
		sch, ok := allSchemas[t]
		if ok {
			return sch.IntegrationTypeSchema, true
		}
		original, ok := aliasToType[t]
		if ok {
			return allSchemas[original].IntegrationTypeSchema, true
		}
		return schema.IntegrationTypeSchema{}, false
	}

	result, ok := get(integrationType)
	if ok {
		return result, true
	}
	orig, err := IntegrationTypeFromString(string(integrationType))
	if err == nil {
		return get(orig)
	}
	return schema.IntegrationTypeSchema{}, false
}

// GetSchemaVersionForIntegration returns the schema version for a specific integration type and version.
func GetSchemaVersionForIntegration(integrationType schema.IntegrationType, version schema.Version) (schema.IntegrationSchemaVersion, bool) {
	sch, ok := GetSchemaForIntegration(integrationType)
	if !ok {
		return schema.IntegrationSchemaVersion{}, false
	}
	return sch.GetVersion(version)
}

// IsAliasType returns true if the integration type is an alias.
func IsAliasType(integrationType schema.IntegrationType) bool {
	initSchemaOnce.Do(initSchemas)
	_, ok := aliasToType[integrationType]
	if ok {
		return true
	}
	for k := range aliasToType {
		if strings.EqualFold(string(k), string(integrationType)) {
			return true
		}
	}
	return false
}

// OriginalTypeForAlias returns the original type for an alias. Returns true if argument is an original type
func OriginalTypeForAlias(integrationType schema.IntegrationType) (schema.IntegrationType, bool) {
	initSchemaOnce.Do(initSchemas)
	original, ok := aliasToType[integrationType]
	if ok {
		return original, true
	}
	for k, v := range aliasToType {
		if strings.EqualFold(string(k), string(integrationType)) {
			return v, true
		}
	}
	it, err := IntegrationTypeFromString(string(integrationType))
	return it, err == nil
}

// IsKnownIntegrationType returns true if the integration type is known.
func IsKnownIntegrationType(integrationType schema.IntegrationType) bool {
	_, err := IntegrationTypeFromString(string(integrationType))
	return err == nil
}

// IntegrationTypeFromString returns a valid integration type from string. If string represents an alias, the original type is returned.
func IntegrationTypeFromString(s string) (schema.IntegrationType, error) {
	initSchemaOnce.Do(initSchemas)
	t := schema.IntegrationType(s)
	_, ok := allSchemas[t]
	if ok {
		return t, nil
	}
	_, ok = aliasToType[t]
	if ok {
		return t, nil
	}
	// Case-insensitive search in case the input string uses incorrect case.
	for k := range allSchemas {
		if strings.EqualFold(string(k), s) {
			return k, nil
		}
	}
	for k := range aliasToType {
		if strings.EqualFold(string(k), s) {
			return k, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrUnknownIntegrationType, s)
}

// IntegrationTypeFromMimirType returns a valid integration type from a type.
// The argument could be a slice of configurations, e.g. Receiver.EmailConfigs or a struct or a pointer of config type, e.g. config.EmailConfig
// The returning type could be alias or original type.
func IntegrationTypeFromMimirType(t any) (schema.IntegrationType, error) {
	var configType = reflect.TypeOf(t)
	return IntegrationTypeFromMimirTypeReflect(configType)
}

// IntegrationTypeFromMimirTypeReflect returns a valid integration type from a reflect.Type.
// Can be type of compat.Receiver fields, e.g EmailConfigs or type a particular configuration
func IntegrationTypeFromMimirTypeReflect(t reflect.Type) (schema.IntegrationType, error) {
	if t == nil {
		return "", errors.New("nil type")
	}
	if t.Kind() == reflect.Struct {
		itype, ok := v0integrationTypeToIntegrationType[t]
		if !ok {
			return "", errors.New("not a v0mimir config type")
		}
		return itype, nil
	}
	if t.Kind() == reflect.Pointer {
		return IntegrationTypeFromMimirTypeReflect(t.Elem())
	}
	if t.Kind() == reflect.Slice {
		return IntegrationTypeFromMimirTypeReflect(t.Elem())
	}
	return "", errors.New("not a struct or slice")
}

// GetFactoryForIntegration returns the factory registered for the exact config type T.
// Each config type must have a unique factory. Pointer types and distinct named types
// are not interchangeable with their underlying config types.
func GetFactoryForIntegration[T any]() (receivers.IntegrationVersionFactory[T], error) {
	initSchemaOnce.Do(initSchemas)
	configType := reflect.TypeFor[T]()
	factory, ok := factoriesByConfigType[configType]
	if !ok {
		return receivers.IntegrationVersionFactory[T]{}, fmt.Errorf("no factory registered for config type %v", configType)
	}
	typed, ok := factory.(receivers.IntegrationVersionFactory[T])
	if !ok {
		return receivers.IntegrationVersionFactory[T]{}, fmt.Errorf("incompatible factory registered for config type %v", configType)
	}
	return typed, nil
}

func GetFactoryForIntegrationVersion(t schema.IntegrationType, v schema.Version) (receivers.VersionFactory, bool) {
	initSchemaOnce.Do(initSchemas)
	if canonical, ok := aliasToType[t]; ok {
		t = canonical
	}
	sch, ok := allSchemas[t]
	if !ok {
		return nil, false
	}
	return sch.GetFactoryForVersion(v)
}

// TODO make it more efficient and self maintained
var v0integrationTypeToIntegrationType = map[reflect.Type]schema.IntegrationType{
	reflect.TypeOf(discordV0.Config{}):   discord.Type,
	reflect.TypeOf(emailV0.Config{}):     email.Type,
	reflect.TypeOf(pagerdutyV0.Config{}): pagerduty.Type,
	reflect.TypeOf(slackV0.Config{}):     slack.Type,
	reflect.TypeOf(webhookV0.Config{}):   webhook.Type,
	reflect.TypeOf(opsgenieV0.Config{}):  opsgenie.Type,
	reflect.TypeOf(wechatV0.Config{}):    wechat.Type,
	reflect.TypeOf(pushoverV0.Config{}):  pushover.Type,
	reflect.TypeOf(victoropsV0.Config{}): victorops.Type,
	reflect.TypeOf(snsV0.Config{}):       sns.Type,
	reflect.TypeOf(telegramV0.Config{}):  telegram.Type,
	reflect.TypeOf(webexV0.Config{}):     webex.Type,
	reflect.TypeOf(msteamsV01.Config{}):  msteamsV01.TypeAlias,
	reflect.TypeOf(msteamsV02.Config{}):  msteamsV02.TypeAlias,
	reflect.TypeOf(jiraV0.Config{}):      jira.Type,
}
