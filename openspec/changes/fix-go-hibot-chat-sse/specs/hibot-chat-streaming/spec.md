## ADDED Requirements

### Requirement: Decode both Chat SSE formats

The Go Hibot SDK SHALL expose legacy chat events and current gateway `params` events through `ChatStreaming`. It SHALL expose original SSE name, data, and per-frame ID through read-only accessors.

#### Scenario: Root assistant item and terminal

- **WHEN** the gateway emits root `item/agentMessage/delta`, `item/completed` for an agent message, and `run/completed` with a successful status
- **THEN** the iterator exposes the delta immediately and returns the final root assistant message after the terminal

#### Scenario: Multiple root assistant items

- **WHEN** distinct root assistant items have text before a successful root terminal
- **THEN** the final message contains their text in arrival order, with no child or tool text

#### Scenario: Child and unknown events

- **WHEN** a child or unknown event arrives
- **THEN** callers can inspect the original frame and its metadata without the event completing the root or contributing to the root answer

### Requirement: Apply one stream outcome

Iteration, `Accumulate`, and the Hibot CLI SHALL agree on stream success and failure.

#### Scenario: Failed stream

- **WHEN** a root run fails or is interrupted, or the gateway emits a connection error
- **THEN** the SDK returns an error and the CLI does not print a success marker

#### Scenario: EOF before completion

- **WHEN** a modern stream ends before a root terminal
- **THEN** the SDK returns an error instead of a partial final message

#### Scenario: Legacy EOF fallback

- **WHEN** a legacy-only stream produces assistant deltas and ends cleanly without a terminal
- **THEN** the SDK returns the accumulated text and the CLI does not claim explicit completion
