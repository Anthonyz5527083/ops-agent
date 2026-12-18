package eval

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
)

func TestToolBatch(t *testing.T) {
	const status = `{"type":"function","function":{"name":"get_pod_status","arguments":"{}"}}`
	const events = `{"type":"function","function":{"name":"get_events","arguments":"{}"}}`
	for _, tc := range []struct {
		name, second string
		limit        int
		wantError    string
	}{
		{"valid", events, 3, ""},
		{"budget", events, 1, "step budget"},
		{"duplicate", status, 3, "duplicate"},
		{"unknown", strings.Replace(events, "get_events", "unregistered", 1), 3, "unregistered"},
		{"args", strings.Replace(events, "{}", `{\"case\":\"oom\"}`, 1), 3, "host-only"},
		{"type", strings.Replace(events, "function", "other", 1), 3, "expected function"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requests := 0
			p := agent.NewDeepSeekPlanner(nil)
			p.APIKey = "test"
			p.Client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
				requests++
				var req struct{ Messages []struct{ Content string } }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Fatal(err)
				}
				body := `{"model":"test","usage":{"total_tokens":42},"choices":[{"message":{"tool_calls":[` + status + "," + tc.second + `]}}]}`
				if requests > 1 {
					msg := req.Messages[1].Content
					if !strings.Contains(msg, "observation 1 tool=get_pod_status") || !strings.Contains(msg, "observation 2 tool=get_events") {
						t.Fatal("missing or reordered observations")
					}
					body = `{"model":"test","usage":{"total_tokens":80},"choices":[{"message":{"content":"{\"diagnosis\":\"insufficient_cpu\",\"cause\":\"CPU\",\"answer\":\"Insufficient cpu\",\"evidence\":[{\"observation\":2,\"line\":2}]}"}}]}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			dir := t.TempDir()
			c := Case{ID: "batch", Case: "pending", MaxSteps: tc.limit, ExpectedDiagnosis: agent.InsufficientCPU, ExpectedEvidence: []EvidenceCheck{{"get_events", "Insufficient cpu"}}}
			rep, err := RunWithPlanner(context.Background(), []Case{c}, root, dir, p)
			if err != nil {
				t.Fatal(err)
			}
			s, err := agent.NewStore(dir).Load("eval-batch")
			if tc.wantError != "" {
				if requests != 1 || rep.Errors != 1 || !strings.Contains(rep.Results[0].Err, tc.wantError) || err != nil ||
					len(s.History) != 0 || len(s.ModelUsage) != 1 || s.ModelUsage[0].TotalTokens != 42 {
					t.Fatalf("invalid batch executed: %+v", rep)
				}
				return
			}
			if err != nil || requests != 2 || rep.Passed != 1 || rep.AvgSteps != 3 || len(s.ModelUsage) != 2 || s.ModelUsage[0].ToolCalls != 2 || s.ModelUsage[1].TotalTokens != 80 {
				t.Fatalf("bad batch result: %+v %v", rep, err)
			}
		})
	}
}
