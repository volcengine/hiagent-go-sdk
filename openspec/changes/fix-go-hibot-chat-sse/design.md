## Wire format

The TOP `Chat` handler uses version `2026-04-23`. The gateway's `ssehub_test.go` shows the current `params` envelope, the `agentMessage` item completion, and `run/completed` with `completed`, `failed`, or `interrupted` status. `webchat_handler.go` recognizes `run/failed` and `run/cancelled` as terminal names. Its SSE writer omits the ID for the connection `error` event, which carries `params.code` and `params.failureMessage`. Do not treat a run-scoped runtime diagnostic as a connection failure.

## Stream result

The SSE decoder supplies the frame name, data, and per-frame ID. The chat iterator owns the root outcome and answer state. It reads modern run and item identities from `params`, uses the requested session and available lineage to exclude child events, and retains those events for callers to inspect.

Root agent-message deltas are visible immediately. Completed items supply authoritative text for their item without completing the run. Join distinct root assistant items in arrival order with newlines, using each item's deltas when no final item text arrived. When there is at most one item with text, a successful root terminal can supply the final content. A failed or interrupted root terminal, a connection error, or modern EOF without a root terminal rejects the partial message. Legacy-only EOF keeps the existing delta fallback pending live evidence.

Keep the state in the SDK rather than making each consumer interpret events. `Accumulate` drains the iterator and returns `FinalMessage`. The CLI writes deltas as they arrive and appends final text that extends the output. It cannot replace text already written to stdout. It prints its completion marker only after a successful final result with an explicit completion. Test the nested CLI module with a temporary Go workspace that uses the local SDK. A published CLI module still needs a published SDK dependency.
