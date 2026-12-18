package eval

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

var root = fixtures.Root{Dir: filepath.Join("..", "..", "testdata", "fixtures")}

type scripted func(agent.PlanInput) (agent.Step, error)

func (s scripted) Plan(_ context.Context, in agent.PlanInput) (agent.Step, error) { return s(in) }

func TestPlannerErrorCountsAsMiss(t *testing.T) {
	p := scripted(func(in agent.PlanInput) (agent.Step, error) {
		if in.UserInput == "fail" {
			return agent.Step{}, errors.New("offline")
		}
		return agent.Step{Kind: "answer", Cause: "x"}, nil
	})
	r, err := RunWithPlanner(context.Background(), []Case{{ID: "a"}, {ID: "b", Input: "fail"}}, root, t.TempDir(), p)
	if err != nil || r.Passed != 1 || r.Errors != 1 || r.CauseHitRate != 0.5 || r.ToolHitRate != 0.5 || r.AvgSteps != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}
func TestStepLimitCannotPass(t *testing.T) {
	r, err := Run(context.Background(), []Case{{ID: "short", Case: "oom", MaxSteps: 1}}, root, t.TempDir())
	if err != nil || r.Passed != 0 || r.CauseHitRate != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}
func TestInvalidDataset(t *testing.T) {
	for _, cases := range [][]Case{nil, {{ID: "../bad"}}, {{ID: "a"}, {ID: "a"}}} {
		if _, err := Run(context.Background(), cases, root, t.TempDir()); err == nil {
			t.Fatal("expected validation error")
		}
	}
}
func TestCaseIsolation(t *testing.T) {
	p := scripted(func(in agent.PlanInput) (agent.Step, error) {
		return agent.Step{Kind: "tool_call", Tool: "read_log", Args: map[string]string{"case": "pending"}}, nil
	})
	r, err := RunWithPlanner(context.Background(), []Case{{ID: "blocked", Case: "oom"}}, root, t.TempDir(), p)
	if err != nil || r.Errors != 1 || !strings.Contains(r.Results[0].Err, "cross-case") {
		t.Fatalf("%+v %v", r, err)
	}
}
func TestFunctionRoundTrip(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools    []json.RawMessage
			Messages []struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Tools) != 5 || len(req.Messages) != 2 {
			t.Error("invalid request")
			http.Error(w, "bad request", 400)
			return
		}
		msg := req.Messages[1].Content
		if strings.Contains(msg, "case=") || strings.Contains(msg, "case_id") {
			t.Error("case leaked")
		}
		if strings.Contains(msg, "OOMKilled") {
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"answer":"exit 137","cause":"memory limit","diagnosis":"oom_killed","evidence":[{"observation":1,"line":9}]}`}}}})
			return
		}
		if strings.Contains(msg, "oom") {
			t.Error("fixture label in first prompt")
		}
		w.Write([]byte(`{"choices":[{"message":{"tool_calls":[{"type":"function","function":{"name":"get_pod_status","arguments":"{}"}}]}}]}`))
	}))
	defer srv.Close()
	p := &agent.OpenAIPlanner{BaseURL: srv.URL, APIKey: "mock", Client: srv.Client(), Model: "mock"}
	c := Case{ID: "blind", Case: "oom", Input: "process restarted", ExpectedTools: []string{"get_pod_status"}, ExpectedCauseAny: []string{"memory limit"}}
	r, err := RunWithPlanner(context.Background(), []Case{c}, root, t.TempDir(), p)
	if err != nil || r.Passed != 1 || r.AvgSteps != 2 {
		t.Fatalf("%+v %v", r, err)
	}
}
func TestStrictPlanner(t *testing.T) {
	for _, body := range []string{
		`{"choices":[{"message":{"tool_calls":[{"type":"function","function":{"name":"read_log","arguments":"{\"case\":\"pending\"}"}}]}}]}`,
		`{"choices":[{"message":{"tool_calls":[{"type":"function","function":{"name":"unknown","arguments":"{}"}}]}}]}`,
		`{"choices":[{"message":{"content":"{\"answer\":\"guess\",\"cause\":\"guess\"}"}}]}`,
		`{"choices":[]}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
		p := &agent.OpenAIPlanner{BaseURL: srv.URL, APIKey: "mock", Client: srv.Client()}
		r, err := RunWithPlanner(context.Background(), []Case{{ID: "reject", Case: "oom", MaxSteps: 1}}, root, t.TempDir(), p)
		srv.Close()
		if err != nil || r.Errors != 1 || r.Passed != 0 {
			t.Fatalf("%+v %v", r, err)
		}
	}
}
