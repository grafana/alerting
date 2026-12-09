# PagerDuty upstream sync

- Upstream Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`).
- Grafana Alertmanager fork: `c5f072a543a73851653b893e1de695ce286d21ea`.
- Last sync date (UTC): `2026-12-08`.

## Upstream deviations

These deviations apply to `v0mimir1` at `v0.34.1`:

- Keep Alerting's config, secret, URL, HTTP client and logger adapters. The
  local JSON constructor still decrypts settings and validates the URL and HTTP
  config. File-based keys are not available. The v2 notifier still classifies
  HTTP errors with Alerting's failure reasons.
- The v0 timeout uses `model.Duration`. Stored JSON uses a duration string
  instead of upstream integer nanoseconds. The v0 JSON and YAML decoders
  accept ordered integer units (`y`, `w`, `d`, `h`, `m`, `s`, `ms`). They
  reject fractions, signs, and units below milliseconds. Grafana's strict
  extra configuration import decodes YAML v3 into the fork config first,
  where the timeout is a `time.Duration`. The compat converter preserves
  positive values exactly in memory and maps negative values to zero.
  Neither a negative value nor zero adds a deadline. The strict import check
  rejects a negative timeout because the round trip returns zero.
  Encoding the v0 config truncates the timeout to whole milliseconds: 250µs
  writes as `0s` and 1.5ms writes as `1ms`. JSON omits an in-memory zero.
  YAML writes `timeout: 0s`.
- Normalize YAML detail maps before JSON settings encoding. Preserve decoded
  values, including `null` and empty strings. Alerting rejects nested detail
  maps that contain decoded non-string keys. The YAML decoder can read
  top-level detail keys as strings, for example `42` as `"42"`. Quote
  ambiguous YAML v2 keys in nested maps, for example `"yes"`.
  The fork's `config.Load` uses YAML v2, which can produce nested `map[any]any`
  values even when all keys are strings. The compat converter normalizes them
  to `map[string]any`. A strict type comparison can see that difference.
  Grafana's YAML v3 decoder produces `map[string]any` for nested maps with
  string keys, so those maps retain their type in the pre-storage comparison.
- The stored settings load (`NewConfig`, step 6 of the import flow) reads
  JSON numbers before converting them to native scalars. This keeps large
  integers exact for the notifier and uses the same values for rendering,
  compatibility conversion, YAML export, and JSON encoding with plain secrets.
  There are no separate render or export adapters.
- Notifier tests use Alerting's config and logger adapters and `t.Context()`.
  The timeout test uses a simulated clock and checks the timeout cause and
  parent deadline. File-key tests apply only to upstream and the fork.

The Grafana editor does not support editing nested PagerDuty details. Set
nested values through the API or import. Backend round-trip tests do not
verify the Grafana editor's save behavior. The notifier's upstream renderer
interprets an empty string as YAML null. That does not change the stored value.

When `NewConfig` reads stored JSON, integer literals that fit in `int64`
use that type. Larger non-negative integer literals that fit in `uint64` use
that type. Other numbers use `float64`, which can round the value. Numbers
that overflow `float64`, such as `1e400`, become strings. The load does not
preserve numeric spelling. Direct `json.Unmarshal` into `Config` uses the
standard `float64` behavior for detail numbers and rejects overflow. Shared
receiver decoders that parse JSON as YAML can round numbers before load.

JSON uses standard duplicate-key behavior. A later detail value replaces an
earlier value with the same key. Repeated `details` objects merge their keys.
A later `details: null` clears the map before defaults apply.

When Alerting decodes a PagerDuty v0 config, an invalid timeout error can
include the input. Do not use a YAML alias to supply a `routing_key` value
as `timeout`.
