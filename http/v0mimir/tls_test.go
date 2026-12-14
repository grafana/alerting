package v0mimir

import (
	"crypto/tls"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	yamlv3 "go.yaml.in/yaml/v3"
	"gopkg.in/yaml.v2"
)

func TestTLSConfigSupportedOptions(t *testing.T) {
	for _, decoder := range []struct {
		name   string
		decode func([]byte, any) error
	}{
		{"JSON", json.Unmarshal},
		{"YAML v2", yaml.Unmarshal},
		{"strict YAML v2", yaml.UnmarshalStrict},
		{"YAML v3", yamlv3.Unmarshal},
		{"strict YAML v3", func(data []byte, out any) error {
			d := yamlv3.NewDecoder(strings.NewReader(string(data)))
			d.KnownFields(true)
			return d.Decode(out)
		}},
	} {
		t.Run(decoder.name, func(t *testing.T) {
			for _, tc := range []struct {
				name, field string
				want        TLSConfig
				wantErr     string
			}{
				{name: "omitted"},
				{name: "null", field: `,"tls_config":null`},
				{name: "empty", field: `,"tls_config":{}`},
				{name: "scalar", field: `,"tls_config":"invalid"`, wantErr: "cannot unmarshal"},
				{name: "invalid version", field: `,"tls_config":{"min_version":"invalid"}`, wantErr: "unknown TLS version"},
				{
					name:  "supported fields",
					field: `,"tls_config":{"server_name":"tls.example.com","insecure_skip_verify":true,"min_version":"TLS12","max_version":"TLS13"}`,
					want: TLSConfig{
						ServerName:         "tls.example.com",
						InsecureSkipVerify: true,
						MinVersion:         tls.VersionTLS12,
						MaxVersion:         tls.VersionTLS13,
					},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					// This JSON object syntax also works with both YAML decoders.
					const oauth2 = `"oauth2":{"client_id":"test-id","token_url":"https://token.example.com/"`
					if tc.wantErr != "" {
						require.ErrorContains(t, decoder.decode([]byte(`{`+oauth2+`}`+tc.field+`}`), new(HTTPClientConfig)), tc.wantErr)
						require.ErrorContains(t, decoder.decode([]byte(`{`+oauth2+tc.field+`}}`), new(HTTPClientConfig)), tc.wantErr)
						return
					}
					var cfg HTTPClientConfig
					input := `{` + oauth2 + tc.field + `}` + tc.field + `}`
					require.NoError(t, decoder.decode([]byte(input), &cfg))
					require.Equal(t, tc.want, cfg.TLSConfig)
					require.NotNil(t, cfg.OAuth2)
					require.Equal(t, tc.want, cfg.OAuth2.TLSConfig)
				})
			}
		})
	}
}
