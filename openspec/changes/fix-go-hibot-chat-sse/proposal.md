## Why

The Go Hibot client accepts the TOP `Chat` SSE response but reads only the legacy payload shape. The current gateway sends `params` envelopes. As a result, the SDK misses assistant text and the CLI can exit successfully after a failed run.

## What changes

- Decode current and legacy chat events in the SDK.
- Share final-message and failure handling between iteration, `Accumulate`, and the CLI.
- Expose read-only original SSE metadata. Leave sync `Chat`, authentication, uploads, and `ChatResume` unchanged.

## Capability

- `hibot-chat-streaming`
