# VictorOps upstream sync

- Upstream Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`).
- Grafana Alertmanager fork: `389abf57683c49ff09f5a6fe5e0552845e9c6e17`.
- Last sync date (UTC): `2026-12-09`.

## Upstream deviations

These deviations apply to `v0mimir1` at `v0.34.1`:

- Keep Alerting's untraced HTTP client. The request URL path contains the API
  key and routing key. A sampled client span can contain the URL, independent
  of the redaction that Alerting applies to returned transport errors.
- Keep Alerting's local URL, HTTP, logger, and secret adapters. Stored settings
  keep `api_key` as a secure scalar and use the local decryption path. Alerting
  does not support `api_key_file`.
- Keep Alerting's HTTP failure reasons. Upstream v0.34.1 did not change
  VictorOps retry or error classification.
