package hibot_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/volcengine/hiagent-go-sdk/hibot"
)

func openChatSSE(t *testing.T, body string) *hibot.V1SessionChatStream {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("Action") != "Chat" || r.URL.Query().Get("Version") != "2026-04-23" {
			t.Errorf("unexpected TOP query: %s", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, body)
	}))
	t.Cleanup(server.Close)
	client, err := hibot.NewClient(hibot.Config{
		Endpoint: server.URL, AccessKey: "test-ak", SecretKey: "test-sk",
		WorkspaceID: "test-workspace", HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	stream := client.V1.Sessions.ChatStreaming(context.Background(), "root-session", hibot.V1SessionChatParams{
		AgentID: "test-agent", Input: "hello",
	})
	t.Cleanup(func() { _ = stream.Close() })
	return stream
}

func chatFrame(id, name, data string) string {
	if id != "" {
		id = "id: " + id + "\n"
	}
	return id + "event: " + name + "\ndata: " + data + "\n\n"
}

const rootDelta = `{"protocolVersion":"2026-06-04","method":"item/agentMessage/delta","params":{"sessionId":"root-session","runId":"root-run","itemId":"root-item","delta":"hel"}}`
const rootItem = `{"method":"item/completed","params":{"sessionId":"root-session","runId":"root-run","itemId":"root-item","itemType":"agentMessage","content":"hello","messageId":"main-message","files":[{"Name":"answer.txt"}]}}`
const rootComplete = `{"method":"run/completed","params":{"sessionId":"root-session","status":"completed","run":{"id":"root-run","status":"completed"}}}`

func TestChatSSEModernRootResult(t *testing.T) {
	body := chatFrame("root-run:1", "item/agentMessage/delta", rootDelta) +
		chatFrame("child-run:1", "item/agentMessage/delta", `{"params":{"sessionId":"child-session","runId":"child-run","delta":"child delta"}}`) +
		chatFrame("child-run:2", "item/completed", `{"params":{"sessionId":"child-session","runId":"child-run","itemType":"agentMessage","content":"child answer"}}`) +
		chatFrame("child-run:3", "run/completed", `{"params":{"sessionId":"child-session","run":{"id":"child-run","status":"failed"}}}`) +
		chatFrame("root-run:2", "item/completed", `{"params":{"sessionId":"root-session","runId":"root-run","item":{"type":"tool","text":"tool text"}}}`) +
		chatFrame("root-run:3", "error", `{"params":{"sessionId":"root-session","runId":"root-run","code":"diagnostic"}}`) +
		chatFrame("root-run:4", "item/completed", rootItem) +
		chatFrame("root-run:5", "run/completed", rootComplete)
	s := openChatSSE(t, body)
	var deltas strings.Builder
	var completed int
	for s.Next() {
		event := s.Current()
		switch event.Type {
		case hibot.V1SessionChatEventDelta:
			deltas.WriteString(event.Delta.Text)
		case hibot.V1SessionChatEventCompleted:
			completed++
		}
		if event.Type == "item/completed" && event.Message != nil {
			if _, err := s.FinalMessage(); err == nil {
				t.Fatal("item completion reported a final result before the root terminal")
			}
		}
	}
	if deltas.String() != "hel" || completed != 1 || s.Err() != nil {
		t.Fatalf("deltas=%q completions=%d err=%v", deltas.String(), completed, s.Err())
	}
	for _, consume := range []func() (*hibot.V1Message, error){s.FinalMessage, s.Accumulate, openChatSSE(t, body).Accumulate} {
		msg, err := consume()
		if err != nil || msg == nil || msg.Content != "hello" || msg.ID != "main-message" ||
			msg.SessionID != "root-session" || msg.RunID != "root-run" || len(msg.Files) != 1 || msg.Files[0].Name != "answer.txt" {
			t.Fatalf("final=%+v err=%v", msg, err)
		}
	}
}

func TestChatSSEStreamOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, body, wantError, wantText string
	}{
		{"failed", chatFrame("root-run:2", "run/completed", `{"params":{"sessionId":"root-session","status":"failed","run":{"id":"root-run","status":"failed","error":{"message":"provider failed"}}}}`), "provider failed", ""},
		{"interrupted", chatFrame("root-run:2", "run/completed", `{"params":{"sessionId":"root-session","run":{"id":"root-run","status":"interrupted"}}}`), "interrupted", ""},
		{"explicit run failure", chatFrame("root-run:2", "run/failed", `{"params":{"sessionId":"root-session","runId":"root-run","code":"RunFailed","failureMessage":"explicit failure"}}`), "explicit failure", ""},
		{"gateway failure", "id: ignored-id-only-frame\n\n" + chatFrame("", "error", `{"method":"error","params":{"requestId":"request-1","code":"WebChatChannelUnavailable","failureMessage":"connection lost"}}`), "connection lost", ""},
		{"modern EOF", "", "root terminal", ""},
		{"modern child-only terminal", chatFrame("child-run:1", "run/completed", `{"params":{"sessionId":"child-session","run":{"id":"child-run","status":"completed"}}}`), "root terminal", ""},
		{"modern different run terminal in same session", chatFrame("child-run:1", "run/completed", `{"params":{"sessionId":"root-session","run":{"id":"child-run","status":"completed"}}}`), "root terminal", ""},
		{"modern root delta fallback", chatFrame("root-run:2", "run/completed", rootComplete), "", "hel"},
		{"modern terminal content", chatFrame("root-run:2", "run/completed", `{"params":{"sessionId":"root-session","status":"completed","content":"hello"}}`), "", "hello"},
		{"legacy alias failure", chatFrame("", "message.failed", `{"code":"LegacyError","message":"legacy failed"}`), "legacy failed", ""},
		{"legacy EOF fallback", chatFrame("", "delta", `{"delta":{"text":"partial"}}`), "", "partial"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.body
			if !strings.HasPrefix(tc.name, "legacy") {
				body = chatFrame("root-run:1", "item/agentMessage/delta", rootDelta) + body
			}
			s := openChatSSE(t, body)
			for s.Next() {
			}
			if tc.wantError != "" && (s.Err() == nil || !strings.Contains(s.Err().Error(), tc.wantError)) {
				t.Errorf("iterator err=%v, want %q", s.Err(), tc.wantError)
			}
			if tc.wantError == "root terminal" && !errors.Is(s.Err(), io.ErrUnexpectedEOF) {
				t.Errorf("iterator err=%v, want unexpected EOF", s.Err())
			}
			for _, consume := range []func() (*hibot.V1Message, error){s.FinalMessage, openChatSSE(t, body).Accumulate} {
				msg, err := consume()
				if tc.wantError != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantError) || msg != nil {
						t.Errorf("final=%+v err=%v, want %q", msg, err, tc.wantError)
					}
				} else if err != nil || msg == nil || msg.Content != tc.wantText {
					t.Errorf("final=%+v err=%v, want %q", msg, err, tc.wantText)
				}
			}
		})
	}
}

func TestChatSSEMultipleRootItems(t *testing.T) {
	body := chatFrame("root-run:1", "item/agentMessage/delta", rootDelta) +
		chatFrame("root-run:2", "item/completed", rootItem) +
		chatFrame("child-run:1", "item/completed", `{"params":{"sessionId":"root-session","runId":"child-run","parentRunId":"root-run","itemType":"agentMessage","content":"child answer"}}`) +
		chatFrame("root-run:3", "item/completed", `{"params":{"sessionId":"root-session","runId":"root-run","itemType":"tool","content":"tool output"}}`) +
		chatFrame("root-run:4", "item/completed", `{"params":{"sessionId":"root-session","runId":"root-run","item":{"id":"second-item","type":"agentMessage","text":"goodbye"}}}`) +
		chatFrame("root-run:5", "item/agentMessage/delta", `{"params":{"sessionId":"root-session","runId":"root-run","itemId":"third-item","delta":"no item completion"}}`) +
		chatFrame("root-run:6", "run/completed", `{"params":{"sessionId":"root-session","runId":"root-run","status":"completed","content":"goodbye"}}`)
	msg, err := openChatSSE(t, body).Accumulate()
	if err != nil || msg == nil || msg.Content != "hello\ngoodbye\nno item completion" || msg.ID != "second-item" {
		t.Fatalf("final=%+v err=%v", msg, err)
	}
}

func TestChatSSERawFrame(t *testing.T) {
	s := openChatSSE(t, "id: run-1:7\r\nevent: message.chunk\r\ndata: { \r\ndata:   \"content\":\"hi\" }\r\n\r\n"+
		chatFrame("", "approval_request", `{"approval_id":"test-value"}`))
	if !s.Next() {
		t.Fatal(s.Err())
	}
	first := s.Current()
	if first.Type != hibot.V1SessionChatEventDelta || first.RawEventName() != "message.chunk" ||
		first.RawData() != "{ \n  \"content\":\"hi\" }" || first.SSEID() != "run-1:7" {
		t.Fatalf("type=%q name=%q data=%q id=%q", first.Type, first.RawEventName(), first.RawData(), first.SSEID())
	}
	if !s.Next() {
		t.Fatal(s.Err())
	}
	event := s.Current()
	if event.Type != "approval_request" || event.RawEventName() != "approval_request" ||
		event.RawData() != `{"approval_id":"test-value"}` || event.SSEID() != "" || first.SSEID() != "run-1:7" {
		t.Fatalf("type=%q name=%q data=%q id=%q", event.Type, event.RawEventName(), event.RawData(), event.SSEID())
	}
	encoded, err := json.Marshal(event)
	if err != nil || strings.Contains(string(encoded), "test-value") {
		t.Fatal("event JSON unexpectedly exposes the raw data")
	}
}
