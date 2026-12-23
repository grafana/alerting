# Webhook upstream sync

- Legacy version: `v0mimir1`
- Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`)
- Grafana Alertmanager fork: `f99f94a9c7f25d8eb0c099c3a9f420580baec91f`
- Sync date (UTC): 2026-12-23

## Upstream deviations

- Define the string-backed `SecretTemplateURL` over Grafana's `Secret`, beside
  `SecretURL`. Keep Grafana's scalar settings, secure override, and masking.
  Use the pinned syntax helper at load and redact its errors. Validate static
  settings as before and the rendered URL before sending. Omit URL file settings.
- Construct the traced client from Grafana's HTTP settings and client options.
- Keep `model.Duration` for the webhook timeout, as in other v0 integrations.
  Conversion preserves positive values in memory and maps negatives to zero.
  Grafana's typed import check rejects a negative timeout because conversion
  changes it. JSON settings truncate to whole milliseconds: `500us` writes
  as `0s` and `1500us` writes as `1ms`. An in-memory zero writes as `0s`.
  The fork's Go duration syntax rejects `1d` in YAML. Existing Grafana JSON
  settings still accept `1d`.
- Grafana settings and the Payload (YAML) textarea use a string containing YAML
  source. For example, set `payload` to `"status: '{{ .Status }}'"` in JSON.
  Config JSON load accepts one YAML document in a string, or a JSON object
  such as `{"count":2}`. It keeps nested JSON values and exact integer
  literals in the signed and unsigned 64-bit ranges. It rejects integer
  literals outside those ranges. Other JSON root types are not accepted as
  payloads, except `null` for the default. The `Payload` wrapper writes a YAML
  string for a custom value, not a `Value` object. An absent payload is omitted.
  Blank text and YAML `null` use the default body and can write as JSON `null`.
  Enter YAML `""` for an empty-string custom payload. YAML `false` and `0`
  also override the default. JSON syntax inside the text is accepted.
- Upstream YAML writes the native value inside the wrapper. Compatibility
  conversion wraps or unwraps the typed value. The Grafana typed check runs
  before settings encoding. JSON settings load
  uses YAML v3 semantics. Numeric keys and large floats retain their decoded
  types through settings. The unchanged upstream renderer skips non-string
  map keys on delivery. Quote keys to keep them in the body. YAML parsing can
  round integers outside its native integer types. The older YAML v2 loader
  also differs in string-key map types and scalar resolution.
  Settings encoding fails if distinct keys get the same YAML spelling. For
  example, avoid mixing `0x2a` with `"42"`, or `1.0` with `1` or `"1"`, as
  keys in the same object. Combining `-0.0` and `0` as keys can lose an entry
  on reload or subsequent export. The keys can serialize with different
  spellings but resolve to one integer key. This is an accepted limitation.
  The renderer skips both numeric keys.
- The YAML encoder can write whole-valued floats as integers. For example,
  `1.0` writes as `1` and reloads as an integer. `-0.0` writes as `-0` and
  reloads as integer zero without a sign. The typed import check still sees
  the original float before serialization. JSON delivery does not support
  non-finite numbers.
- Settings round trips can change YAML comments, layout, and spelling.
  A consumer that stores raw settings can retain an input object instead of
  getting the canonical YAML string. Backend checks do not verify how the
  Grafana editor loads or saves that object.
  Ordinary JSON and YAML still mask URL and HTTP credentials. The existing
  plaintext settings encoder still supplies these fields to the import path.
