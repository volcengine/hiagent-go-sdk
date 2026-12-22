package cmd

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/volcengine/hiagent-go-sdk/hibot"
)

func TestRunStreamingChat(t *testing.T) {
	frame := func(id, name, data string) string {
		if id != "" {
			id = "id: " + id + "\n"
		}
		return id + "event: " + name + "\ndata: " + data + "\n\n"
	}
	delta := frame("run-1:1", "item/agentMessage/delta", `{"params":{"sessionId":"session-1","runId":"run-1","delta":"hello"}}`)
	partial := frame("run-1:1", "item/agentMessage/delta", `{"params":{"sessionId":"session-1","runId":"run-1","delta":"hel"}}`)
	item := frame("run-1:2", "item/completed", `{"params":{"sessionId":"session-1","item":{"type":"agentMessage","id":"item-1","text":"hello"}}}`)
	complete := frame("run-1:3", "run/completed", `{"params":{"sessionId":"session-1","run":{"status":"completed"}}}`)
	legacyDelta := frame("", "delta", `{"delta":{"text":"hello"}}`)
	legacyComplete := frame("", "completed", `{"message":{"ID":"m1"}}`)
	for _, tc := range []struct {
		name, body, wantOutput, wantError string
		verbose                           bool
	}{
		{name: "modern", body: delta + item + complete, wantOutput: "hello\n[completed message_id=item-1]\n"},
		{name: "modern partial delta", body: partial + item + complete, wantOutput: "hello\n[completed message_id=item-1]\n"},
		{name: "modern without deltas", body: item + complete, wantOutput: "hello\n[completed message_id=item-1]\n"},
		{name: "modern missing terminal", body: delta + item, wantOutput: "hello", wantError: "root terminal"},
		{name: "modern failure", body: delta + item + frame("run-1:3", "run/completed", `{"params":{"sessionId":"session-1","status":"failed","run":{"error":{"message":"boom"}}}}`), wantOutput: "hello", wantError: "boom"},
		{name: "legacy", body: legacyDelta + legacyComplete + legacyComplete, wantOutput: "hello\n[completed message_id=m1]\n"},
		{name: "legacy EOF", body: legacyDelta, wantOutput: "hello"},
		{name: "legacy failed", body: legacyDelta + frame("", "failed", `{"code":"Failed","message":"boom"}`), wantOutput: "hello", wantError: "boom"},
		{name: "verbose does not print data", body: frame("", "tool_started", `{"secret":"do not print"}`) + legacyDelta + legacyComplete, wantOutput: "\n[event:tool_start]\nhello\n[completed message_id=m1]\n", verbose: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client, err := hibot.NewClient(hibot.Config{
				Endpoint: server.URL, AccessKey: "test-ak", SecretKey: "test-sk",
				WorkspaceID: "test-workspace", HTTPClient: server.Client(),
			})
			if err != nil {
				t.Fatal(err)
			}
			stream := client.V1.Sessions.ChatStreaming(context.Background(), "session-1", hibot.V1SessionChatParams{
				Input: "hello", AgentID: "test-agent",
			})
			defer stream.Close()

			var buf bytes.Buffer
			err = runStreamingChat(stream, &buf, tc.verbose)
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Errorf("err=%v, want %q", err, tc.wantError)
			}
			if buf.String() != tc.wantOutput {
				t.Errorf("output=%q, want %q", buf.String(), tc.wantOutput)
			}
		})
	}
}

func TestChatCommandRejectsNonUUIDSessionID(t *testing.T) {
	root := NewRootCmd()
	root.SetArgs([]string{"chat", "test-session", "--agent-id=019f1760-f5b3-7883-b62d-88f5574da73b", "--input=hello"})

	err := root.Execute()
	if err == nil {
		t.Fatalf("expected error")
	}
	if ExitCodeFor(err) != 2 {
		t.Fatalf("exit code = %d, want 2", ExitCodeFor(err))
	}
	if !strings.Contains(err.Error(), "session id must be a valid UUID") {
		t.Fatalf("error = %v", err)
	}
}
