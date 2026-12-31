package v1

// FullValidConfigForTesting is a JSON object containing all fields supported by Config.
const FullValidConfigForTesting = `{
	"api_key": "test-api-key",
	"line_number": "+983000505",
	"recipients": "+989120000001,+989120000002",
	"number_format": "english",
	"title": "test-title",
	"message": "test-message"
}`

// FullValidSecretsForTesting is a JSON object containing secret fields that override Config.
const FullValidSecretsForTesting = `{
	"api_key": "test-api-key-secret"
}`
