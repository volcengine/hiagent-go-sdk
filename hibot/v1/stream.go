package v1

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/volcengine/hiagent-go-sdk/hibot/internal/request"
	"github.com/volcengine/hiagent-go-sdk/hibot/internal/response"
	ssestream "github.com/volcengine/hiagent-go-sdk/hibot/internal/stream"
	"github.com/volcengine/hiagent-go-sdk/hibot/internal/version"
)

const (
	// 兼容 legacy delivery 路径 (Deliver / DeliverFailed) 发出的事件名；
	// 新 V4 事件路径 (HandleEvent) 已统一为 delta / completed / failed。
	v1SessionChatEventMessageChunkCompat     = "message" + ".chunk"
	v1SessionChatEventMessageCompletedCompat = "message" + ".completed"
	v1SessionChatEventMessageFailedCompat    = "message" + ".failed"
	// 私有化 Hermes runtime 发出的下划线分隔事件名
	// (message_started / message_delta / message_completed / message_failed
	// / run_completed)。SDK 也将它们归一化到统一三态：delta / completed / failed。
	v1SessionChatEventMessageDeltaUnderscore     = "message_delta"
	v1SessionChatEventMessageChunkUnderscore     = "message_chunk"
	v1SessionChatEventMessageCompletedUnderscore = "message_completed"
	v1SessionChatEventMessageFailedUnderscore    = "message_failed"
	v1SessionChatEventRunCompletedUnderscore     = "run_completed"
	v1SessionChatEventRunFailedUnderscore        = "run_failed"
)

func (s *SessionsService) Chat(ctx context.Context, sessionID string, params V1SessionChatParams) (*V1Message, error) {
	body, err := s.chatBody(ctx, sessionID, params)
	if err != nil {
		return nil, err
	}
	body["Approve"] = "all"
	body["Stream"] = false

	var out v1SessionChatSyncResponse
	if err := s.client.requester.DoLongAction(ctx, request.Action{
		Service: s.client.services.Server,
		Version: version.Server,
		Action:  "Chat",
		Body:    body,
	}, &out); err != nil {
		return nil, err
	}
	return &V1Message{
		SessionID: sessionID,
		Role:      "assistant",
		Content:   out.Message,
		Files:     out.Files,
	}, nil
}

func (s *SessionsService) ChatStreaming(ctx context.Context, sessionID string, params V1SessionChatParams) *V1SessionChatStream {
	return s.chatStream(ctx, sessionID, params, false)
}

// chatStream 是 Chat / ChatStreaming 的共享底座。
// autoApproveAll=true 时自动注入 Approve="all"：webchat 非流式聚合调用方
// 在收到批回复前不需要显式审批；流式订阅方仍可通过 SSE approval_request
// 事件参与人审。
func (s *SessionsService) chatStream(ctx context.Context, sessionID string, params V1SessionChatParams, autoApproveAll bool) *V1SessionChatStream {
	stream := &V1SessionChatStream{sessionID: sessionID}
	body, err := s.chatBody(ctx, sessionID, params)
	if err != nil {
		stream.err = err
		return stream
	}
	if autoApproveAll {
		body["Approve"] = "all"
	}
	resp, err := s.client.requester.DoStream(ctx, request.Action{
		Service: s.client.services.Server,
		Version: version.Server,
		Action:  "Chat",
		Body:    body,
	})
	if err != nil {
		stream.err = err
		return stream
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		b, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			stream.err = readErr
			return stream
		}
		stream.err = &response.APIError{StatusCode: resp.StatusCode, Message: string(b)}
		return stream
	}
	stream.resp = resp
	stream.decoder = ssestream.NewDecoder(resp.Body)
	return stream
}

func (s *SessionsService) chatBody(ctx context.Context, sessionID string, params V1SessionChatParams) (map[string]any, error) {
	agentID, err := s.resolveAgentID(ctx, sessionID, params)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"WorkspaceID": params.WorkspaceID,
		"SessionID":   sessionID,
		"AgentID":     agentID,
		"Content":     params.Input,
	}
	if len(params.Files) > 0 {
		body["Files"] = params.Files
	}
	if params.ClientMessageID != "" {
		body["ClientMessageID"] = params.ClientMessageID
	}
	return body, nil
}

func (s *SessionsService) resolveAgentID(ctx context.Context, sessionID string, params V1SessionChatParams) (string, error) {
	if params.AgentID != "" {
		return params.AgentID, nil
	}
	if agentID := s.agentIDForSession(sessionID); agentID != "" {
		return agentID, nil
	}
	session, err := s.Get(ctx, V1SessionGetParams{
		WorkspaceID: params.WorkspaceID,
		SessionID:   sessionID,
	})
	if err != nil {
		return "", fmt.Errorf("hibot: resolve agent id for session %q: %w", sessionID, err)
	}
	if session.AgentID == "" {
		return "", fmt.Errorf("hibot: session %q response missing AgentID; pass V1SessionChatParams.AgentID explicitly", sessionID)
	}
	s.mu.Lock()
	s.sessionAgents[sessionID] = session.AgentID
	s.mu.Unlock()
	return session.AgentID, nil
}

type v1SessionChatSyncResponse struct {
	Message    string          `json:"Message"`
	TokenCount int64           `json:"TokenCount,omitempty"`
	Files      []V1MessageFile `json:"Files,omitempty"`
}

type V1SessionChatStream struct {
	resp      *http.Response
	decoder   *ssestream.Decoder
	current   V1SessionChatEvent
	sessionID string
	runID     string
	modern    bool
	items     []chatAnswerItem
	legacy    strings.Builder
	final     *V1Message
	err       error
	done      bool
	closed    bool
}

func (s *V1SessionChatStream) Next() bool {
	if s.done || s.closed || s.err != nil || s.decoder == nil {
		return false
	}
	frame, err := s.decoder.Next()
	if err != nil {
		s.done = true
		switch {
		case err != io.EOF:
			s.err = err
		case s.modern:
			s.err = fmt.Errorf("hibot: chat stream ended without a root terminal event: %w", io.ErrUnexpectedEOF)
		}
		return false
	}
	event := V1SessionChatEvent{
		Type: strings.TrimSpace(frame.Event), rawName: frame.Event, rawData: frame.Data, sseID: frame.ID,
	}
	var payload map[string]json.RawMessage
	if frame.Data != "" {
		if err := json.Unmarshal([]byte(frame.Data), &payload); err != nil {
			s.err = fmt.Errorf("hibot: decode sse data: %w", err)
			return false
		}
	}
	if event.Type == "" {
		_ = json.Unmarshal(payload["method"], &event.Type)
		if event.Type == "" {
			_ = json.Unmarshal(payload["type"], &event.Type)
		}
	}
	params, hasParams := payload["params"]
	gateway := hasParams && (payload["method"] != nil ||
		strings.Contains(event.Type, "/") || event.Type == "error")
	if !s.modern && (gateway || strings.HasPrefix(event.Type, "run/") || strings.HasPrefix(event.Type, "item/")) {
		s.modern = true
		s.final = nil
	}
	if gateway {
		if err := s.applyModernEvent(&event, params); err != nil {
			s.err = err
			return false
		}
	} else {
		decodeLegacyChatEvent(&event, payload)
		switch event.Type {
		case V1SessionChatEventFailed:
			s.fail(event.Error, "unknown error")
		case V1SessionChatEventDelta:
			s.legacy.WriteString(event.Delta.Text)
		case V1SessionChatEventCompleted:
			if !s.modern && event.Message != nil {
				s.final = event.Message
			}
		}
	}
	s.current = event
	return true
}

func (s *V1SessionChatStream) Current() V1SessionChatEvent {
	return s.current
}

func (s *V1SessionChatStream) Err() error {
	return s.err
}

func (s *V1SessionChatStream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	if s.resp == nil || s.resp.Body == nil {
		return nil
	}
	return s.resp.Body.Close()
}

func (s *V1SessionChatStream) FinalMessage() (*V1Message, error) {
	if s.err != nil {
		return nil, s.err
	}
	if s.final != nil {
		out := *s.final
		out.Files = append([]V1MessageFile(nil), out.Files...)
		if !s.modern && out.Content == "" {
			out.Content = s.legacy.String()
		}
		return &out, nil
	}
	if !s.modern && s.done && s.legacy.Len() > 0 {
		return &V1Message{Role: "assistant", Content: s.legacy.String()}, nil
	}
	return nil, fmt.Errorf("hibot: final message is not available")
}

// Accumulate drains the stream and returns the same result as FinalMessage.
func (s *V1SessionChatStream) Accumulate() (*V1Message, error) {
	for s.Next() {
	}
	return s.FinalMessage()
}

func decodeLegacyChatEvent(event *V1SessionChatEvent, payload map[string]json.RawMessage) {
	event.Type = normalizeChatEventName(event.Type)
	if rawRequestID, ok := firstRaw(payload, "request_id", "RequestID", "RequestId"); ok {
		_ = json.Unmarshal(rawRequestID, &event.RequestID)
	}
	if rawDelta, ok := payload["delta"]; ok {
		_ = json.Unmarshal(rawDelta, &event.Delta)
		if event.Delta.Text == "" {
			var deltaText string
			if err := json.Unmarshal(rawDelta, &deltaText); err == nil {
				event.Delta.Text = deltaText
			}
		}
	}
	if rawText, ok := firstRaw(payload, "text", "Text", "content", "Content"); ok && event.Delta.Text == "" {
		_ = json.Unmarshal(rawText, &event.Delta.Text)
	}
	event.Error = decodeChatError(payload)
	if rawMessage, ok := firstRaw(payload, "message", "Message"); ok {
		var msg V1Message
		if err := json.Unmarshal(rawMessage, &msg); err == nil {
			event.Message = &msg
		}
	}
	if event.Type == V1SessionChatEventCompleted && event.Message == nil {
		msg := V1Message{}
		if rawID, ok := firstRaw(payload, "message_id", "MessageID", "ID"); ok {
			_ = json.Unmarshal(rawID, &msg.ID)
		}
		if rawContent, ok := firstRaw(payload, "content", "Content"); ok {
			_ = json.Unmarshal(rawContent, &msg.Content)
		}
		if msg.ID != "" || msg.Content != "" {
			event.Message = &msg
		}
	}
}

func decodeChatError(payload map[string]json.RawMessage) V1SessionChatError {
	var out V1SessionChatError
	if raw, ok := firstRaw(payload, "error", "Error"); ok {
		if err := json.Unmarshal(raw, &out); err != nil || out.Message == "" {
			_ = json.Unmarshal(raw, &out.Message)
		}
	}
	if raw, ok := firstRaw(payload, "code", "Code", "biz_code", "BizCode"); ok && out.Code == "" {
		if err := json.Unmarshal(raw, &out.Code); err != nil {
			var number json.Number
			if err := json.Unmarshal(raw, &number); err == nil {
				out.Code = number.String()
			}
		}
	}
	if raw, ok := firstRaw(payload, "message", "Message", "failureMessage", "reason", "Reason", "detail", "Detail"); ok && out.Message == "" {
		_ = json.Unmarshal(raw, &out.Message)
	}
	return out
}

func (s *V1SessionChatStream) fail(detail V1SessionChatError, fallback string) {
	switch {
	case detail.Message != "":
		fallback = detail.Message
	case detail.Code != "":
		fallback = detail.Code
	}
	s.err = fmt.Errorf("hibot: chat failed: %s", fallback)
}

func normalizeChatEventName(name string) string {
	switch name {
	case v1SessionChatEventMessageChunkCompat,
		v1SessionChatEventMessageDeltaUnderscore,
		v1SessionChatEventMessageChunkUnderscore:
		return V1SessionChatEventDelta
	case v1SessionChatEventMessageCompletedCompat,
		v1SessionChatEventMessageCompletedUnderscore,
		v1SessionChatEventRunCompletedUnderscore:
		return V1SessionChatEventCompleted
	case v1SessionChatEventMessageFailedCompat,
		v1SessionChatEventMessageFailedUnderscore,
		v1SessionChatEventRunFailedUnderscore:
		return V1SessionChatEventFailed
	case "tool_started":
		// gateway 实际下发的事件名（见 internal/components/gateway/ssehub.go
		// case RuntimeEventToolStarted）；SDK 常量去掉 -ed 与之统一。
		return V1SessionChatEventToolStart
	case "tool_completed":
		// 同上，对齐 RuntimeEventToolCompleted 的下发名。
		return V1SessionChatEventToolComplete
	default:
		return name
	}
}

func firstRaw(payload map[string]json.RawMessage, keys ...string) (json.RawMessage, bool) {
	for _, key := range keys {
		if raw, ok := payload[key]; ok {
			return raw, true
		}
	}
	return nil, false
}
