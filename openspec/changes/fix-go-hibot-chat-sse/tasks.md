## 1. Reproduce

- [x] Add HTTP regressions for modern success, root and child isolation, terminal errors, EOF, and legacy compatibility. Run them on `36e602c` before implementation.

## 2. Implement

- [x] Capture per-frame SSE metadata and normalize current chat envelopes without changing sync `Chat`.
- [x] Make the iterator own the final result and use it from `Accumulate` and the CLI.

## 3. Verify

- [x] Run `go test ./...` in the Hibot SDK and CLI modules, and `openspec validate fix-go-hibot-chat-sse --strict`.
