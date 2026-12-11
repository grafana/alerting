# Discord integration

- Last upstream sync (UTC): 2026-12-11
- Prometheus Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`)
- Grafana Alertmanager fork: `58da70cb0ac75a5635cfedb7cb2d36a9a0df1114`

## Upstream deviations

- `v0mimir1` keeps the local `Config` and `DefaultConfig` API, receiver types,
  and webhook secret handling. It does not support `webhook_url_file`.
- The notifier keeps the local HTTP client, transport error handling, and
  go-kit logging. The new warnings use the same logger as the other warnings.
- The notifier uses the pinned fork's reason helper. It reports `clientError`
  for all 4xx responses, including 401, 403, and 429.
- Tests use an inline webhook URL, the local config and logger, and
  `t.Context()`. Fork comparisons are in `definition/compat`.
- The copied payload test returns HTTP 400 for a body read error instead of
  calling `require.NoError` in the HTTP handler. A fatal assertion must run
  on the test goroutine. The test also closes the server with `t.Cleanup`
  to release its listener.
