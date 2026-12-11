# Telegram receiver notes

- Last sync (UTC): 2026-12-09
- Prometheus Alertmanager: `v0.34.1` (`73c6bfe7393929211294c1954f30d8ed78e4d0ad`)
- Grafana Alertmanager fork: `8851826dab2e427ae75633c72ec8a6b18ae14c8b`

## Upstream deviations

- Keep local config types, YAML aliases, defaults, validation, and secret
  loading. The v0 receiver requires a scalar bot token and chat ID. It does not
  implement global token fallback. Import can provide a scalar global token
  because the fork resolves it before conversion.
- Do not expose `bot_token_file` or `chat_id_file` in Grafana settings. Import
  rejects file references that do not survive the receiver comparison.
- The fork resolves an omitted `api_url` from the global Telegram URL before
  constructing the notifier. Its constructor assumes `APIUrl` is non-nil.
  Grafana can load v0 settings directly without that step. When `APIUrl` is
  nil, the local constructor lets Telebot use `https://api.telegram.org`.
  An explicit URL, including one resolved during import, takes precedence.
- Keep the local HTTP client without the fork tracing transport. Keep the local
  logger and `SendResolved` interface.
- Redact the request URL from Telegram v0 send errors. Reuse the local HTTP
  helper, which matches the pinned fork implementation. Keep the retry result
  and the underlying transport error.

## Settings compatibility

- `message_thread_id` is an optional JSON integer in `v0mimir1`. Omitted, null,
  and zero values do not add a thread ID to the request. Older versions ignored
  this key. Values that do not decode as an `int` now fail in the settings
  loader. The upstream YAML decoder applies its own rules before conversion.
- Telegram `v1` remains current. The backend checks do not cover editor saves.
