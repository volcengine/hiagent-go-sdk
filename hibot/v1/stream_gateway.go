package v1

import (
	"encoding/json"
	"fmt"
	"strings"
)

type chatGatewayParams struct {
	RequestID       string          `json:"requestId"`
	SessionID       string          `json:"sessionId"`
	RootSessionID   string          `json:"rootSessionId"`
	ParentSessionID string          `json:"parentSessionId"`
	RunID           string          `json:"runId"`
	RootRunID       string          `json:"rootRunId"`
	ParentRunID     string          `json:"parentRunId"`
	Status          string          `json:"status"`
	Run             json.RawMessage `json:"run"`
	Delta           string          `json:"delta"`
	MessageID       string          `json:"messageId"`
	ItemID          string          `json:"itemId"`
	ItemType        string          `json:"itemType"`
	Content         string          `json:"content"`
	Files           []V1MessageFile `json:"files"`
	Item            struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"item"`
}

type chatAnswerItem struct {
	id      string
	delta   []byte
	message V1Message
}

func (s *V1SessionChatStream) applyModernEvent(event *V1SessionChatEvent, raw json.RawMessage) error {
	switch event.Type {
	case "run/queued", "run/started", "item/agentMessage/delta", "item/completed",
		"run/completed", "run/failed", "run/cancelled", "error":
	default:
		return nil
	}

	var p chatGatewayParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("hibot: decode chat event params: %w", err)
	}
	event.RequestID = p.RequestID
	var run struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if len(p.Run) > 0 {
		if err := json.Unmarshal(p.Run, &run); err != nil {
			return fmt.Errorf("hibot: decode chat run: %w", err)
		}
	}
	if p.RunID == "" {
		p.RunID = run.ID
	}
	if event.Type == "error" {
		// The gateway omits the frame ID only for connection errors. Run diagnostics
		// can share the same event name without ending the stream.
		if event.SSEID() == "" && p.RunID == "" && p.SessionID == "" {
			event.Type = V1SessionChatEventFailed
			event.Error = gatewayChatError(raw, nil)
			s.fail(event.Error, "gateway connection error")
		}
		return nil
	}
	if p.ParentSessionID != "" || p.ParentRunID != "" ||
		(p.SessionID != "" && !strings.EqualFold(p.SessionID, s.sessionID)) ||
		(p.RootSessionID != "" && !strings.EqualFold(p.RootSessionID, s.sessionID)) ||
		(p.RootRunID != "" && p.RunID != "" && p.RootRunID != p.RunID) ||
		(s.runID != "" && p.RunID != "" && s.runID != p.RunID) {
		return nil
	}

	switch event.Type {
	case "run/queued", "run/started":
	case "item/agentMessage/delta":
		event.Type = V1SessionChatEventDelta
		event.Delta.Text = p.Delta
		if p.Delta != "" {
			item := s.answerItem(p.ItemID)
			item.delta = append(item.delta, p.Delta...)
		}
	case "item/completed":
		if p.ItemType == "" {
			p.ItemType = p.Item.Type
		}
		if p.ItemType != "agentMessage" {
			return nil
		}
		if p.ItemID == "" {
			p.ItemID = p.Item.ID
		}
		item := s.answerItem(p.ItemID)
		item.message = V1Message{
			ID: p.MessageID, SessionID: s.sessionID, RunID: p.RunID, Role: "assistant",
			Content: p.Content, Files: p.Files,
		}
		if item.message.ID == "" {
			item.message.ID = p.ItemID
		}
		if item.message.Content == "" {
			item.message.Content = p.Item.Text
		}
		msg := item.message
		msg.Files = append([]V1MessageFile(nil), msg.Files...)
		event.Message = &msg
	case "run/completed", "run/failed", "run/cancelled":
		status := p.Status
		if status == "" {
			status = run.Status
		}
		switch event.Type {
		case "run/failed":
			status = "failed"
		case "run/cancelled":
			status = "interrupted"
		}
		switch status {
		case "completed", "successful", "succeeded", "success":
			event.Type = V1SessionChatEventCompleted
			s.final = s.modernFinal(p)
			event.Message, _ = s.FinalMessage()
			s.done = true
		default:
			event.Type = V1SessionChatEventFailed
			event.Error = gatewayChatError(raw, p.Run)
			if status == "" {
				status = "root terminal event missing run status"
			}
			if event.Error.Message == "" && event.Error.Code == "" {
				event.Error.Message = status
			}
			s.fail(event.Error, status)
		}
	}
	if s.runID == "" {
		s.runID = p.RunID
	}
	return nil
}

func gatewayChatError(params, run json.RawMessage) V1SessionChatError {
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(params, &fields)
	detail := decodeChatError(fields)
	fields = nil
	_ = json.Unmarshal(run, &fields)
	nested := decodeChatError(fields)
	if detail.Message == "" {
		detail.Message = nested.Message
	}
	if detail.Code == "" {
		detail.Code = nested.Code
	}
	return detail
}

func (s *V1SessionChatStream) answerItem(id string) *chatAnswerItem {
	for i := range s.items {
		if s.items[i].id == id {
			return &s.items[i]
		}
	}
	if n := len(s.items); n > 0 && s.items[n-1].id == "" {
		s.items[n-1].id = id
		return &s.items[n-1]
	}
	s.items = append(s.items, chatAnswerItem{id: id})
	return &s.items[len(s.items)-1]
}

func (s *V1SessionChatStream) modernFinal(p chatGatewayParams) *V1Message {
	msg := &V1Message{SessionID: s.sessionID, RunID: p.RunID, Role: "assistant", Content: p.Content}
	if msg.RunID == "" {
		msg.RunID = s.runID
	}
	var texts []string
	for _, item := range s.items {
		if item.message.ID != "" {
			msg.ID = item.message.ID
		}
		msg.Files = append(msg.Files, item.message.Files...)
		if item.message.Content != "" {
			texts = append(texts, item.message.Content)
		} else if len(item.delta) > 0 {
			texts = append(texts, string(item.delta))
		}
	}
	if msg.ID == "" {
		msg.ID = p.MessageID
	}
	if msg.Content == "" || len(texts) > 1 {
		msg.Content = strings.Join(texts, "\n")
	}
	if len(p.Files) > 0 {
		msg.Files = p.Files
	}
	return msg
}
