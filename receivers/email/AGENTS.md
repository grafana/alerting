# Email integration

The legacy `v0mimir1` inline TLS restriction follows Mimir's tenant configuration policy for Alertmanager `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`). The Grafana fork sync (`eba0fc53ac1f2af8b944149957854097a9284c38`) is provenance only for this repair. This repair does not change the dependency pin.

## Upstream deviations

- Legacy email uses the shared v0 TLS configuration. It cannot represent inline TLS CA, certificate, or key material. The Grafana import round trip detects the loss of any nonempty value and rejects the import. File-backed fields remain unsupported. Native email v1 is not affected.
