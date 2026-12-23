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
