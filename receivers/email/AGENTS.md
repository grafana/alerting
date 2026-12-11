# Email integration

This note covers only IPv6 smarthost formatting. It does not record a full
upstream sync or a dependency update.

## Upstream deviations

- Prometheus Alertmanager `v0.34.1`
  (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`) uses `net.JoinHostPort` for
  every non-empty pair in `config.HostPort.String`. The Alerting formatter,
  `receivers.HostPort.String`, uses it only for valid IPv6 hosts. It preserves
  the original address text and any zone. The empty pair still returns an
  empty string. All other pairs keep Alerting's previous output, including
  colon-bearing non-IP hosts. This preserves existing non-IPv6 formatting
  while restoring IPv6 brackets for local storage and SMTP dialing.
