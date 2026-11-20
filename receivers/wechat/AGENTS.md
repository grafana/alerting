# WeChat receiver notes

- Last sync (UTC): 2026-11-20
- Prometheus Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`)
- Grafana Alertmanager fork: `4e345fbe7d4a1885c50849c321a662eaaf6d1910`

## Upstream deviations

- Keep `api_secret` as a Grafana secure scalar. Do not expose `api_secret_file` or copy file loading into the notifier. The converter casts the scalar at the fork boundary.
- Keep the local config decoder, defaults, validation, and decryption. They serve Grafana settings rather than the upstream global configuration.
- Keep the local logger and `SendResolved` interface. Apply the local HTTP defaults, conversion, and validation before calling `notify.NewClientWithTracing`.
