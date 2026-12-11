package templates

import (
	"testing"
	"time"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/types"
	"github.com/prometheus/common/model"
	"github.com/stretchr/testify/require"
)

func TestExternalURLDoubleSlash(t *testing.T) {
	const slashURL = "http://localhost:3000/"

	direct := `{{ define "t" }}{{ .ExternalURL }}/alerting/list{{ end }}`
	indirect := `{{ define "__grafana_link" }}{{ .ExternalURL }}{{ end }}` +
		`{{ define "my_link" }}{{ template "__grafana_link" . }}/alerting/list{{ end }}`

	tests := []struct {
		name        string
		externalURL string // defaults to slashURL
		kind        Kind   // defaults to GrafanaKind
		tmpl        string
		wantNames   []string
		wantStatic  bool // expected result of the static pass alone
	}{
		{name: "slash after ExternalURL: warns", tmpl: direct, wantNames: []string{"t"}, wantStatic: true},
		{name: "root variable: warns", tmpl: `{{ define "t" }}{{ $.ExternalURL }}/d/abc{{ end }}`, wantNames: []string{"t"}, wantStatic: true},
		{name: "trim marker before slash: warns", tmpl: `{{ define "t" }}{{ .ExternalURL -}} /d/abc{{ end }}`, wantNames: []string{"t"}, wantStatic: true},
		{name: "indirection: warns (render pass only)", tmpl: indirect, wantNames: []string{"my_link"}},
		{name: "path with trailing slash: warns", externalURL: "http://localhost:3000/grafana/", tmpl: direct, wantNames: []string{"t"}, wantStatic: true},
		{name: "no slash: passes", tmpl: `{{ define "t" }}{{ .ExternalURL }}alerting/list{{ end }}`},
		{name: "bare ExternalURL: passes", tmpl: `{{ define "t" }}{{ .ExternalURL }}{{ end }}`},
		{name: "space without trim marker: passes", tmpl: `{{ define "t" }}{{ .ExternalURL }} /alerting/list{{ end }}`},
		{name: "other URL: passes", tmpl: `{{ define "t" }}{{ .DashboardURL }}{{ end }}`},
		{name: "unrelated slash: passes", tmpl: `{{ define "t" }}{{ .Alerts.Firing | len }}/3{{ end }}`},
		{name: "mimir kind with pattern: passes (skipped)", kind: MimirKind, tmpl: direct, wantStatic: true},
		{name: "config without trailing slash: passes", externalURL: "http://localhost:3000", tmpl: direct, wantStatic: true},
		{name: "config without trailing slash, indirection: passes", externalURL: "http://localhost:3000", tmpl: indirect},
		{name: "config path without trailing slash: passes", externalURL: "http://localhost:3000/grafana", tmpl: direct, wantStatic: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			externalURL := tc.externalURL
			if externalURL == "" {
				externalURL = slashURL
			}
			cfg, err := NewConfig("grafana", externalURL, "", DefaultLimits)
			require.NoError(t, err)
			factory, err := NewFactory(nil, cfg, log.NewNopLogger())
			require.NoError(t, err)

			require.Equal(t, tc.wantStatic, HasExternalURLDoubleSlash(tc.tmpl))

			kind := tc.kind
			if kind == 0 {
				kind = GrafanaKind
			}
			findings, err := CheckExternalURLDoubleSlash(factory, TemplateDefinition{Name: "test", Template: tc.tmpl, Kind: kind})
			require.NoError(t, err)
			var names []string
			for _, f := range findings {
				names = append(names, f.Name)
			}
			require.Equal(t, tc.wantNames, names)
		})
	}
}

func TestExternalURLDoubleSlashKeepsFactoryURL(t *testing.T) {
	cfg, err := NewConfig("grafana", "http://localhost:3000/", "", DefaultLimits)
	require.NoError(t, err)
	factory, err := NewFactory(nil, cfg, log.NewNopLogger())
	require.NoError(t, err)

	_, err = CheckExternalURLDoubleSlash(factory, TemplateDefinition{Name: "t", Template: `{{ define "t" }}x{{ end }}`, Kind: GrafanaKind})
	require.NoError(t, err)
	tmpl, err := factory.GetTemplate(GrafanaKind)
	require.NoError(t, err)
	require.Equal(t, "http://localhost:3000/", tmpl.ExternalURL.String())
}

func TestExternalURLDoubleSlashUsesProvidedAlerts(t *testing.T) {
	cfg, err := NewConfig("grafana", "http://localhost:3000/", "", DefaultLimits)
	require.NoError(t, err)
	factory, err := NewFactory(nil, cfg, log.NewNopLogger())
	require.NoError(t, err)

	def := TemplateDefinition{Name: "t", Kind: GrafanaKind, Template: `{{ define "link" }}{{ .ExternalURL }}{{ end }}` +
		`{{ define "t" }}{{ if eq .CommonLabels.team "x" }}{{ template "link" . }}/path{{ end }}{{ end }}`}
	alert := &types.Alert{Alert: model.Alert{Labels: model.LabelSet{"alertname": "A", "team": "x"}, StartsAt: time.Now()}}

	findings, err := CheckExternalURLDoubleSlash(factory, def)
	require.NoError(t, err)
	require.Empty(t, findings, "default alert does not reach the branch")

	findings, err = CheckExternalURLDoubleSlash(factory, def, WithExternalURLCheckData("r", model.LabelSet{}, []*types.Alert{alert}))
	require.NoError(t, err)
	require.Equal(t, []ExternalURLFinding{{Name: "t"}}, findings)
}
