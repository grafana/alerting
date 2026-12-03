package templates

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	tmpltext "text/template"

	"github.com/go-kit/log"
	"github.com/prometheus/alertmanager/types"
	"github.com/prometheus/common/model"

	"github.com/grafana/alerting/utils"
)

const (
	externalURLSentinel = "https://sentinel.invalid/"
	// Keep the rendered check bounded, like template tests do.
	externalURLCheckMaxOutput = 1024 * 1024
)

// externalURLDoubleSlash matches ExternalURL followed directly by a slash.
// A slash after the "-}}" trim marker counts, because the whitespace between is trimmed.
var externalURLDoubleSlash = regexp.MustCompile(`ExternalURL\s*(?:-\}\}\s*|\}\})/`)

// ExternalURLFinding reports that a template definition renders a double slash after ExternalURL.
type ExternalURLFinding struct {
	// Name of the template definition.
	Name string
}

// HasExternalURLDoubleSlash is the static pass: it reports whether the template source
// contains a slash directly after ExternalURL, such as "{{ .ExternalURL }}/path".
// It does not render the template, so it cannot see indirection through other definitions.
func HasExternalURLDoubleSlash(source string) bool {
	return externalURLDoubleSlash.MatchString(source)
}

// CheckExternalURLDoubleSlash runs the static pass and a render pass on every top-level definition of
// def and returns at most one finding per definition name. Grafana's ExternalURL always ends with a
// slash, so "{{ .ExternalURL }}/path" renders "//". Mimir templates are skipped because an external
// Alertmanager trims the slash.
// The check only applies when the factory's configured ExternalURL ends with a slash; otherwise
// "{{ .ExternalURL }}/path" is correct and nothing is reported.
// The render pass uses a sentinel ExternalURL; factory is not modified.
func CheckExternalURLDoubleSlash(factory *Factory, def TemplateDefinition) ([]ExternalURLFinding, error) {
	if def.Kind == MimirKind || !endsWithSlash(factory.cfg.ExternalURL) {
		return nil, nil
	}
	if !IsKnownKind(def.Kind) {
		def.Kind = GrafanaKind
	}

	names, err := ParseTemplateDefinition(def)
	if err != nil {
		return nil, err
	}
	withDef, err := factory.WithTemplate(def)
	if err != nil {
		return nil, err
	}
	tmpl, err := withDef.GetTemplate(def.Kind)
	if err != nil {
		return nil, err
	}
	// GetTemplate returns a copy, so this does not affect the factory.
	tmpl.ExternalURL, err = url.Parse(externalURLSentinel)
	if err != nil {
		return nil, err
	}
	txt, err := tmpl.Text()
	if err != nil {
		return nil, err
	}

	now := timeNow()
	alert := &types.Alert{Alert: model.Alert{
		Labels:   model.LabelSet{"alertname": "TestAlert"},
		StartsAt: now,
	}}
	data := ExtendData(tmpl.Data("receiver", model.LabelSet{}, nil, "", alert), log.NewNopLogger())

	var findings []ExternalURLFinding
	for _, name := range names {
		if staticMatchDefinition(txt, name) || renderMatch(txt, name, data) {
			findings = append(findings, ExternalURLFinding{Name: name})
		}
	}
	return findings, nil
}

func endsWithSlash(u *url.URL) bool {
	return u != nil && strings.HasSuffix(u.String(), "/")
}

// staticMatchDefinition applies the static pattern to the parsed definition. Trim markers are already
// applied in the parse tree, so "-}} /x" appears as "}}/x".
func staticMatchDefinition(txt *tmpltext.Template, name string) bool {
	t := txt.Lookup(name)
	if t == nil || t.Tree == nil || t.Root == nil {
		return false
	}
	return HasExternalURLDoubleSlash(t.Root.String())
}

// renderMatch renders the definition in the root, .Alerts and .Alert scopes and reports whether
// the output contains the sentinel followed by a slash.
func renderMatch(txt *tmpltext.Template, name string, data *ExtendedData) bool {
	scopes := []any{data, data.Alerts}
	if len(data.Alerts) > 0 {
		scopes = append(scopes, data.Alerts[0])
	}
	needle := strings.TrimSuffix(externalURLSentinel, "/") + "//"
	for _, scope := range scopes {
		var buf bytes.Buffer
		err := txt.ExecuteTemplate(utils.NewLimitedWriter(&buf, externalURLCheckMaxOutput), name, scope)
		if err != nil {
			continue
		}
		return strings.Contains(buf.String(), needle)
	}
	return false
}

// ExternalURLWarningMessage is the user-facing text for a finding.
func ExternalURLWarningMessage() string {
	return fmt.Sprintf("ExternalURL already ends with a slash. Remove the leading slash that follows it, for example %s instead of %s.",
		"{{ .ExternalURL }}alerting/list", "{{ .ExternalURL }}/alerting/list")
}
