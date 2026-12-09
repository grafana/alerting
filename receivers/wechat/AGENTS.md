# WeChat receiver notes

- Last sync (UTC): 2026-11-20
- Prometheus Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`)
- Grafana Alertmanager fork: `4e345fbe7d4a1885c50849c321a662eaaf6d1910`

## Upstream deviations

- Keep `api_secret` as a Grafana secure scalar. Do not expose `api_secret_file` or copy file loading into the notifier. The converter casts the scalar at the fork boundary.
- Keep the local config decoder, defaults, validation, and decryption. They serve Grafana settings rather than the upstream global configuration.
- Keep the local logger and `SendResolved` interface.
- Use the local HTTP client without the fork tracing transport. The tracing
  transport records full request queries, which contain the WeChat corporate
  secret and access token. Its HTTP trace callbacks can also receive custom
  secret header values.
