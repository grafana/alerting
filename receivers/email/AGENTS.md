# Email upstream repair

- Upstream Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`).
- Fork provenance: `eba0fc53ac1f2af8b944149957854097a9284c38`. This repair does not update the module pin.
- Last upstream comparison (UTC): 2026-12-14.

## Upstream deviations

Upstream checks SMTP envelope addresses after template rendering. Legacy Grafana
email also checks literal envelope addresses when it validates the effective
configuration. It uses the same address-list parser as the notifier. It requires
at least one literal recipient and exactly one literal sender. This rejects
unusable literal addresses before Grafana builds a notifier. Fields that contain
`{{` keep their existing template behavior and runtime checks. The repair does
not change YAML decoding, message headers, or native Grafana email.
