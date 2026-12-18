package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net"
	"syscall"
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/stretchr/testify/require"

	"github.com/prometheus/alertmanager/notify"

	"github.com/grafana/alerting/http"
	"github.com/grafana/alerting/images"
	"github.com/grafana/alerting/models"
	"github.com/grafana/alerting/notify/nfstatus"
	"github.com/grafana/alerting/notify/notifytest"
	"github.com/grafana/alerting/receivers"
	"github.com/grafana/alerting/receivers/schema"
	"github.com/grafana/alerting/templates"
)

func TestBuildReceiversIntegrations(t *testing.T) {
	var orgID = rand.Int63()
	var version = fmt.Sprintf("Grafana v%d", rand.Uint32())
	imageProvider := &images.URLProvider{}
	cfg, err := templates.NewConfig("grafana", "http://localhost", "", templates.DefaultLimits)
	require.NoError(t, err)
	tmpl, err := templates.NewFactory(nil, cfg, log.NewNopLogger())
	require.NoError(t, err)
	emailService := receivers.MockNotificationService()

	t.Run("should build receivers", func(t *testing.T) {
		apiReceivers := []models.ReceiverConfig{
			{
				Name: "test2",
				Integrations: []*models.IntegrationConfig{
					notifytest.AllKnownV1ConfigsForTesting["email"].GetRawNotifierConfig("test2"),
				},
			},
		}

		actual, err := BuildReceiversIntegrations(
			orgID,
			apiReceivers,
			tmpl,
			imageProvider,
			NoopDecrypt,
			DecodeSecretsFromBase64,
			emailService,
			nil,
			func(_ schema.IntegrationType, n nfstatus.Notifier) nfstatus.Notifier {
				return n
			},
			version,
			log.NewNopLogger(),
			nil,
		)
		require.NoError(t, err)
		require.Contains(t, actual, "test2")
		require.Equal(t, "email[0]", actual["test2"][0].String())
	})

	t.Run("should ignore duplicates", func(t *testing.T) {
		apiReceivers := []models.ReceiverConfig{
			{

				Name: "test",
				Integrations: []*models.IntegrationConfig{
					notifytest.AllKnownV1ConfigsForTesting["email"].GetRawNotifierConfig("test"),
				},
			},
			{
				Name: "test",
				Integrations: []*models.IntegrationConfig{
					notifytest.AllKnownV1ConfigsForTesting["webhook"].GetRawNotifierConfig("test"),
				},
			},
		}

		actual, err := BuildReceiversIntegrations(
			orgID,
			apiReceivers,
			tmpl,
			imageProvider,
			NoopDecrypt,
			DecodeSecretsFromBase64,
			emailService,
			nil,
			func(_ schema.IntegrationType, n nfstatus.Notifier) nfstatus.Notifier {
				return n
			},
			version,
			log.NewNopLogger(),
			nil,
		)
		require.NoError(t, err)
		require.Contains(t, actual, "test")
		integrations := actual["test"]
		require.Len(t, integrations, 1)
		require.Equal(t, "webhook[0]", integrations[0].String())
	})
}

func TestBuildReceiverIntegrationsWithManifests(t *testing.T) {
	var orgID = rand.Int63()
	var version = fmt.Sprintf("Grafana v%d", rand.Uint32())
	imageProvider := &images.URLProvider{}
	cfg, err := templates.NewConfig("grafana", "http://localhost", "", templates.DefaultLimits)
	require.NoError(t, err)
	tmpl, err := templates.NewFactory(nil, cfg, log.NewNopLogger())
	require.NoError(t, err)
	emailService := receivers.MockNotificationService()

	noopWrapper := func(_ schema.IntegrationType, n nfstatus.Notifier) nfstatus.Notifier { return n }

	build := func(t *testing.T, receiver models.ReceiverConfig, wrapper WrapNotifierFunc) ([]*Integration, error) {
		t.Helper()
		return BuildReceiverIntegrationsWithManifests(
			orgID, receiver, tmpl, imageProvider,
			GetDecryptedValueFnForTesting, DecodeSecretsFromBase64,
			emailService, nil, wrapper, version, log.NewNopLogger(), nil,
		)
	}

	t.Run("should build all known integrations across all versions", func(t *testing.T) {
		recCfg := models.ReceiverConfig{Name: "test-receiver"}
		expectedTypes := make([]schema.IntegrationType, 0, len(notifytest.AllKnownConfigsForTesting))
		for _, c := range notifytest.AllKnownConfigsForTesting {
			// Use a name that differs from the type, so the test fails if the wrapper receives the name.
			cfg := c.GetRawNotifierConfig("test-integration")
			recCfg.Integrations = append(recCfg.Integrations, cfg)
			expectedTypes = append(expectedTypes, cfg.Type)
		}

		var wrappedTypes []schema.IntegrationType
		integrations, err := build(t, recCfg, func(integrationType schema.IntegrationType, n nfstatus.Notifier) nfstatus.Notifier {
			wrappedTypes = append(wrappedTypes, integrationType)
			return n
		})
		require.NoError(t, err)
		require.Len(t, integrations, len(notifytest.AllKnownConfigsForTesting))
		require.Equal(t, expectedTypes, wrappedTypes, "wrap function should be called once per integration with its type")
	})

	t.Run("builds email v1 from minimal settings", func(t *testing.T) {
		recCfg := models.ReceiverConfig{
			Name: "test-receiver",
			Integrations: []*models.IntegrationConfig{
				{UID: "uid", Name: "test-email", Type: schema.EmailType, Version: schema.V1, Settings: json.RawMessage(`{"addresses":"alerts@example.com"}`)},
			},
		}
		integrations, err := build(t, recCfg, noopWrapper)
		require.NoError(t, err)
		require.Len(t, integrations, 1)
		require.Equal(t, "email[0]", integrations[0].String())

		alert := newTestAlert(nil, time.Now(), time.Now())
		ctx := notify.WithGroupKey(t.Context(), "test-email")
		ok, err := integrations[0].Notify(ctx, &alert)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, []string{"alerts@example.com"}, emailService.EmailSync.To)
	})

	t.Run("rejects email v1 with only separators", func(t *testing.T) {
		recCfg := models.ReceiverConfig{
			Name: "test-receiver",
			Integrations: []*models.IntegrationConfig{
				{UID: "uid", Name: "test-email", Type: schema.EmailType, Version: schema.V1, Settings: json.RawMessage(`{"addresses":",;\n"}`)},
			},
		}
		integrations, err := build(t, recCfg, noopWrapper)
		require.EqualError(t, err, `failed to build notifier for "test-email" (UID: "uid"): could not find addresses in settings`)
		require.Empty(t, integrations)
	})

	t.Run("should return error for unknown integration type", func(t *testing.T) {
		recCfg := models.ReceiverConfig{
			Name: "test-receiver",
			Integrations: []*models.IntegrationConfig{
				{UID: "uid", Name: "test", Type: "unknown-type", Version: schema.V1, Settings: json.RawMessage(`{}`)},
			},
		}
		_, err := build(t, recCfg, noopWrapper)
		require.ErrorContains(t, err, "invalid integration type or version")
	})

	t.Run("should return error for unknown version", func(t *testing.T) {
		recCfg := models.ReceiverConfig{
			Name: "test-receiver",
			Integrations: []*models.IntegrationConfig{
				{UID: "uid", Name: "test", Type: schema.WebhookType, Version: "v99", Settings: json.RawMessage(`{}`)},
			},
		}
		_, err := build(t, recCfg, noopWrapper)
		require.ErrorContains(t, err, "invalid integration type or version")
	})

	t.Run("should not produce any integrations when receiver has no Grafana integrations", func(t *testing.T) {
		recCfg := models.ReceiverConfig{Name: "test-receiver"}
		integrations, err := build(t, recCfg, noopWrapper)
		require.NoError(t, err)
		require.Empty(t, integrations)
	})

	t.Run("should use per-type index for integrations of the same type", func(t *testing.T) {
		webhookCfg := notifytest.AllKnownV1ConfigsForTesting[schema.WebhookType]
		emailCfg := notifytest.AllKnownV1ConfigsForTesting[schema.EmailType]
		recCfg := models.ReceiverConfig{
			Name: "test-receiver",
			Integrations: []*models.IntegrationConfig{
				webhookCfg.GetRawNotifierConfig("webhook-0"),
				emailCfg.GetRawNotifierConfig("email-0"),
				webhookCfg.GetRawNotifierConfig("webhook-1"),
			},
		}
		integrations, err := build(t, recCfg, noopWrapper)
		require.NoError(t, err)
		require.Len(t, integrations, 3)
		require.Equal(t, "webhook[0]", integrations[0].String())
		require.Equal(t, "email[0]", integrations[1].String())
		require.Equal(t, "webhook[1]", integrations[2].String())
	})

	t.Run("should use custom dial context", func(t *testing.T) {
		recCfg := models.ReceiverConfig{Name: "test-receiver"}
		for _, cfg := range notifytest.AllKnownV1ConfigsForTesting {
			recCfg.Integrations = append(recCfg.Integrations, cfg.GetRawNotifierConfig(""))
		}
		for _, ic := range recCfg.Integrations {
			if ic.Type == schema.WebhookType {
				// to make sure Notify test works
				newSettings, err := MergeSettings(ic.Settings, []byte(`{"url":"http://localhost:8080"}`))
				require.NoError(t, err)
				ic.Settings = newSettings
			}
		}
		qty := len(recCfg.Integrations)

		customDialError := fmt.Errorf("custom dial function error")
		clientOpts := []http.ClientOption{
			http.WithUserAgent("Grafana-test"),
			http.WithDialer(net.Dialer{
				// Override the Resolver so that configurations with invalid hostnames also return
				// "custom dial function error" instead of "no such host".
				Resolver: &net.Resolver{
					Dial: func(_ context.Context, _, _ string) (net.Conn, error) {
						return nil, customDialError
					},
				},
				Control: func(_, _ string, _ syscall.RawConn) error {
					return customDialError
				},
			}),
		}

		integrations, err := BuildReceiverIntegrationsWithManifests(
			orgID, recCfg, tmpl, imageProvider,
			GetDecryptedValueFnForTesting, DecodeSecretsFromBase64,
			emailService, clientOpts, noopWrapper, version, log.NewNopLogger(), nil,
		)
		require.NoError(t, err)

		require.Len(t, integrations, qty)
		for _, integration := range integrations {
			if integration.Name() == "email" {
				continue // skip email integration, it is not using webhook sender.
			}
			t.Run(integration.Name(), func(t *testing.T) {
				if integration.Name() == "mqtt" {
					t.Skip() // TODO: mqtt integration does not support custom dialer yet.
				}
				if integration.Name() == "sns" {
					t.Skip() // TODO: sns integration does not support custom dialer yet.
				}
				if integration.Name() == "slack" {
					t.Skip() // TODO: slack integration does not support custom dialer yet.
				}
				if integration.Name() == "prometheus-alertmanager" {
					t.Skip() // TODO: prometheus-alertmanager integration does not support custom dialer yet.
				}
				alert := newTestAlert(nil, time.Now(), time.Now())

				ctx := context.Background()
				ctx = notify.WithGroupKey(ctx, fmt.Sprintf("%s-%s-%d", integration.Name(), alert.Labels.Fingerprint(), time.Now().Unix()))
				ctx = notify.WithGroupLabels(ctx, alert.Labels)
				ctx = notify.WithReceiverName(ctx, integration.String())
				_, err := integration.Notify(ctx, &alert)
				require.Error(t, err)
				require.ErrorContains(t, err, customDialError.Error())
			})
		}
	})
}
