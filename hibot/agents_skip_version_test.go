package hibot

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/volcengine/hiagent-go-sdk/hibot/v1"
)

func TestSkipVersionCreation(t *testing.T) {
	yes, no := true, false
	for _, action := range []string{"CreateAgent", "UpdateAgent"} {
		for _, tc := range []struct {
			name string
			flag *bool
			wire string
		}{{"omitted", nil, ""}, {"false", &no, "false"}, {"true", &yes, "true"}} {
			t.Run(action+"/"+tc.name, func(t *testing.T) {
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if got := r.URL.Query().Get("Action"); got != action {
						t.Errorf("action = %q, want %s", got, action)
					}
					var body map[string]json.RawMessage
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
					}
					if got := string(body["SkipVersionCreation"]); got != tc.wire {
						t.Errorf("SkipVersionCreation = %q, want %q", got, tc.wire)
					}
					fmt.Fprint(w, `{"Result":{"ID":"agent-id"}}`)
				}))
				defer s.Close()
				c := newTestClient(t, s.URL)
				var err error
				if action == "CreateAgent" {
					_, err = c.V1.Agents.New(context.Background(), V1AgentNewParams{EnvID: "env", SkipVersionCreation: tc.flag})
				} else {
					err = c.V1.Agents.Update(context.Background(), v1.V1AgentUpdateParams{AgentID: "agent-id", SkipVersionCreation: tc.flag})
				}
				if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
