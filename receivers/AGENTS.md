# Receiver tests

## Test placement

- Put configuration parsing and validation tests in the integration's
  `config_test.go`. This includes JSON/YAML decoding, defaults, invalid
  inputs, secret decryption, and configuration serialization.
- Put notifier behavior tests in the integration's notifier test file, such
  as `email_test.go`. Use an already parsed `Config`. Assert integration
  behavior, such as transport selection, requests, message content, SMTP
  exchanges, retries, and delivery errors.
- Do not use notifier tests to assert configuration parsing or validation.
  Do not duplicate configuration cases through the notifier factory.
- Put upstream-to-local conversion, import, and round-trip comparisons in
  `definition/compat`, not in receiver unit tests.
