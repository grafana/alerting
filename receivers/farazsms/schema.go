package farazsms

import (
	"github.com/grafana/alerting/receivers"
	v1 "github.com/grafana/alerting/receivers/farazsms/v1"
	"github.com/grafana/alerting/receivers/schema"
)

const Type = schema.FarazSMSType

var Schema = schema.InitSchema(
	schema.IntegrationTypeSchema{
		Type:           Type,
		Name:           "Faraz SMS",
		Description:    "Sends alert notifications as SMS messages via the Faraz SMS REST API",
		Heading:        "Faraz SMS settings",
		Info:           "Notifications are sent through the Faraz SMS REST API (https://api.farazsms.com). See https://docs.farazsms.com for setup details.",
		CurrentVersion: v1.Version,
	},
	v1.Schema,
)

var Manifest = receivers.NewManifest(Schema, v1.Factory)
