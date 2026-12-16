# Email upstream sync

## Last sync

- Upstream Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`)
- Grafana Alertmanager fork merge: `eba0fc53ac1f2af8b944149957854097a9284c38`
- Sync date: 2026-12-11 UTC

## Upstream deviations

Preserve these local differences during future upstream updates. Recheck each
one against the selected upstream revision before removing it.

- Upstream passes its TLS pointer directly to the common TLS constructor.
  Alerting converts the local TLS type to a non-nil temporary config, even
  when the stored pointer is nil. Retain this guard for direct settings.
  Alerting also supports secure-field decryption of `tls_config.key`, which
  creates the local TLS object when needed before certificate/key validation.
- Upstream stores threading as a value. Alerting uses an optional pointer so
  saving old settings does not add a `threading` object. Compatibility maps
  the upstream zero value to nil and preserves nonzero fields on export.
- Upstream extracts the threading group key after SMTP setup. Alerting checks
  it before either SMTP dial, preventing connection and authentication side
  effects when the caller does not supply a group key.
- Direct settings can omit `require_tls`. The notifier retains its nil guard
  because only the upstream YAML loader guarantees a value.
- The legacy editor uses `auto`, `on`, and `off` for `force_implicit_tls`.
  Compat maps the effective upstream pointer (`nil`, `true`, or `false`) to
  these values. Empty settings also use `auto`: only port 465 uses implicit TLS.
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
