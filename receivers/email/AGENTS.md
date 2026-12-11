# Email upstream sync

## Last sync

- Upstream Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`)
- Grafana Alertmanager fork merge: `eba0fc53ac1f2af8b944149957854097a9284c38`
- Sync date: 2026-12-11 UTC

## Upstream deviations

- The legacy receiver stores a local TLS value, not a pointer. In native
  settings, omitted, `null`, and `{}` TLS settings load the same value.
  Compatibility conversion uses the parsed receiver's effective TLS settings,
  including inherited global settings. It always converts back to a non-nil
  TLS object. Strict import rejects `tls_config` when the parsed effective
  value is nil, such as global `smtp_tls_config: null` with no receiver override.
  An explicit receiver `tls_config: {}` is distinct in upstream YAML and passes
  that comparison. The runtime always passes a non-nil TLS config to the TLS
  constructor.
- Native settings store threading as an optional pointer. Saving old settings
  does not add a `threading` object. An empty effective upstream threading
  value imports as absent. Export converts absent threading to the upstream
  zero value and retains all nonzero fields. When threading is enabled, the
  notifier checks for a group key before dialing SMTP. This prevents SMTP
  side effects when the caller does not supply a group key.
- Direct settings can omit `require_tls`. The notifier retains its nil guard
  because only the upstream YAML loader guarantees a value.
- The receiver uses inline and decrypted credentials only. It does not support
  password or secret files. Strict import rejects effective file fields.
- For final SMTP DATA failures, upstream v0.34.1 displays the full error
  from the relay. Alerting displays the delivery failure and the SMTP code,
  when present, to keep relay reply text out of notification status. The
  error still unwraps to the original cause and remains retryable. Errors
  from other SMTP steps keep their existing text.
- For mixed AUTH failures, upstream v0.34.1 displays each unknown mechanism
  name alongside errors for known mechanisms. Alerting keeps the joined
  errors but omits the unknown names from that text. If no mechanism is
  recognized, Alerting keeps the existing diagnostic with the mechanism
  list. Alerting collects the causes in a flat list and joins them once.
  This avoids repeatedly formatting the accumulated text as upstream does.
  Mechanism selection and cause order do not change.
- The local notifier uses the Alerting template and logger adapters. Its
  implicit TLS selection is a separate method so tests can call production
  logic without binding fixed SMTP ports.
