# Legacy v0 TLS settings

The shared `TLSConfig` supports `server_name`, `insecure_skip_verify`, `min_version`, and `max_version`. It follows Mimir's restriction on inline TLS material. This applies to HTTP, OAuth2 token requests, and legacy email.

- A checked Alertmanager import rejects a receiver if the round trip loses a nonempty `ca`, `cert`, or `key` value. Strict decoding into the legacy type also rejects these unknown fields.
- Permissive decoding ignores these fields in existing settings. Old secure settings for TLS keys cannot restore them. Connections that relied on a custom CA or client credentials can fail after load. This change does not delete data from stored settings or staged configuration.
- This restriction does not change OAuth2 client secrets, other authentication settings, or native v1 TLS.
