# Webex integration

- Last upstream sync (UTC): 2026-12-17
- Prometheus Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`)
- Grafana Alertmanager fork: `38d22c616185a4291ad06762da77ff2f01c1bcd4`

## Upstream deviations

- `v0mimir1` keeps the local configuration, schema, secret handling, and
  untraced HTTP client. The notifier keeps its go-kit logger and adapts it
  for template data.
- The notifier uses the fork's existing reason helper. It reports
  `clientError` for all 4xx responses, including 401, 403, and 429.
- Tests use the local configuration and logger and `t.Context()`.
  Fork configuration comparisons are in `definition/compat`.
- In `TestWebexTemplating`, the HTTP handler captures the body, read error,
  and headers. The test closes the server to wait for the handler before it
  reads those values. This keeps the fatal assertion on the test goroutine
  instead of the handler goroutine used in upstream `v0.34.1`.
