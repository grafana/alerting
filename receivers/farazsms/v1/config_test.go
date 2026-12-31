package v1

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	receiversTesting "github.com/grafana/alerting/receivers/testing"
	"github.com/grafana/alerting/templates"
)

func TestNewConfig(t *testing.T) {
	cases := []struct {
		name           string
		settings       string
		secureSettings map[string][]byte
		expectedConfig Config
		expectedErr    string
	}{
		{
			name:        "empty settings fails",
			settings:    "{}",
			expectedErr: "could not find Faraz SMS API key in settings",
		},
		{
			name:        "missing line number fails",
			settings:    `{"api_key":"key-1","recipients":"+989120000001"}`,
			expectedErr: "could not find Faraz SMS line number in settings",
		},
		{
			name:        "missing recipients fails",
			settings:    `{"api_key":"key-1","line_number":"+983000505","recipients":" , "}`,
			expectedErr: "could not find Faraz SMS recipients in settings",
		},
		{
			name:        "invalid number format fails",
			settings:    `{"api_key":"key-1","line_number":"+983000505","recipients":"+989120000001","number_format":"arabic"}`,
			expectedErr: "invalid Faraz SMS number format",
		},
		{
			name:     "minimal valid config applies defaults",
			settings: `{"api_key":"key-1","line_number":"+983000505","recipients":"+989120000001"}`,
			expectedConfig: Config{
				APIKey:       "key-1",
				LineNumber:   "+983000505",
				Recipients:   "+989120000001",
				NumberFormat: "english",
				Title:        templates.DefaultMessageTitleEmbed,
				Message:      templates.DefaultMessageEmbed,
			},
		},
		{
			name:           "full valid config with secret override",
			settings:       FullValidConfigForTesting,
			secureSettings: receiversTesting.ReadSecretsJSONForTesting(FullValidSecretsForTesting),
			expectedConfig: Config{
				APIKey:       "test-api-key-secret",
				LineNumber:   "+983000505",
				Recipients:   "+989120000001,+989120000002",
				NumberFormat: "english",
				Title:        "test-title",
				Message:      "test-message",
			},
		},
		{
			name:     "persian number format accepted",
			settings: `{"api_key":"key-1","line_number":"+983000505","recipients":"+989120000001","number_format":"persian","title":"T","message":"M"}`,
			expectedConfig: Config{
				APIKey:       "key-1",
				LineNumber:   "+983000505",
				Recipients:   "+989120000001",
				NumberFormat: "persian",
				Title:        "T",
				Message:      "M",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := NewConfig(json.RawMessage(tc.settings), receiversTesting.DecryptForTesting(tc.secureSettings))
			if tc.expectedErr != "" {
				require.ErrorContains(t, err, tc.expectedErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.expectedConfig, cfg)
		})
	}
}

func TestConfigParsedRecipients(t *testing.T) {
	cfg := Config{Recipients: " +989120000001 , , +989120000002 "}
	require.Equal(t, []string{"+989120000001", "+989120000002"}, cfg.ParsedRecipients())
}

func TestSchemaValidateFactory(t *testing.T) {
	err := Factory.ValidateConfig(json.RawMessage(FullValidConfigForTesting), receiversTesting.DecryptForTesting(nil))
	require.NoError(t, err)
}
