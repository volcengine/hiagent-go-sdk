## ADDED Requirements

### Requirement: Preserve file metadata and optional request context
The client MUST expose the returned ContentType and send the configured product code before signing, without requiring either field for legacy callers.

#### Scenario: Legacy request
- **WHEN** an existing caller omits the product code
- **THEN** the request carries no default product code and the legacy Provider remains usable.

### Requirement: Authenticated file download
The concrete UP client MUST support hash-based key lookup, range download with a path and key, and LongLive without extending the legacy Provider interface.

#### Scenario: Whole-file and range downloads
- **WHEN** the server returns partial content
- **THEN** only a range request accepts it as a success; whole-file callers never receive a truncated success.

### Requirement: Optional agent snapshot
Agent creation and update MUST preserve the difference between an absent snapshot option and explicit false.

#### Scenario: Explicit false
- **WHEN** the caller sets SkipVersionCreation to false
- **THEN** the JSON request contains the boolean false.
