package experiment

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/eval"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const answer = `{"diagnosis":"oom_killed","cause":"memory","answer":"check limits","evidence":[{"observation":1,"line":2}]}`
const direct = `{"diagnosis":"oom_killed","cause":"likely memory","answer":"check usage","evidence":[]}`
const abstain = `{"diagnosis":"unknown","cause":"unknown","answer":"need evidence","evidence":[]}`

func tool(name string) any {
	return map[string]any{"tool_calls": []any{map[string]any{"type": "function", "function": map[string]string{"name": name, "arguments": "{}"}}}}
}

func sample() incident {
	return incident{ID: "hide-id", Input: "alert-only", Status: "pod-canary\nReason: OOMKilled", Events: "event-canary", Log: "log-canary", Expected: agent.OOMKilled, Support: []eval.EvidenceCheck{{Tool: "get_pod_status", Contains: "Reason: OOMKilled"}}}
}

type request struct {
	Model       string
	Temperature *float64
	MaxTokens   int `json:"max_tokens"`
	Thinking    struct{ Type string }
	Messages    []struct{ Content string }
	Tools       []json.RawMessage
}

func mock(t *testing.T, requests *[]request, script ...any) *agent.OpenAIPlanner {
	t.Helper()
	p := agent.NewDeepSeekPlanner(nil)
	p.APIKey = "mock-only"
	p.Model = agent.TrialModel
	p.Client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.deepseek.com" || r.URL.Path != "/chat/completions" {
			t.Fatal("wrong endpoint")
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		var req request
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatal(err)
		}
		if req.Model != agent.TrialModel || req.Temperature == nil || *req.Temperature != 0 || req.Thinking.Type != "disabled" || req.MaxTokens > 512 || req.MaxTokens < 1 || len(req.Messages) != 2 {
			t.Fatalf("bad experiment controls: %s", body)
		}
		for _, forbid := range []string{"hide-id", "mock-only", "expected_diagnosis", "support\":", "parallel_tool_calls"} {
			if strings.Contains(string(body), forbid) {
				t.Fatalf("leak: %s", forbid)
			}
		}
		i := len(*requests)
		*requests = append(*requests, req)
		if i >= len(script) {
			t.Fatal("unexpected model call")
		}
		message := script[i]
		if content, ok := message.(string); ok {
			message = map[string]string{"content": content}
		}
		reply := map[string]any{"model": "flash-version-x", "system_fingerprint": "fp-x", "choices": []any{map[string]any{"message": message}}, "usage": map[string]int{"prompt_tokens": 220, "prompt_cache_hit_tokens": 100, "completion_tokens": 30, "total_tokens": 250}}
		if message == nil {
			delete(reply, "usage")
		}
		if override, ok := message.(func(map[string]any)); ok {
			override(reply)
		}
		b, err := json.Marshal(reply)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})}
	return p
}

func TestArmsExposeOnlyAssignedEvidence(t *testing.T) {
	var reqs []request
	p := mock(t, &reqs, direct, answer, tool("get_pod_status"), answer)
	for _, arm := range []agent.Arm{agent.Direct, agent.Fixed, agent.Autonomous, agent.Baseline} {
		row, err := trial(context.Background(), sample(), arm, 1, 6144, p)
		if err != nil || !row.passed() {
			t.Fatalf("%s %+v %v", arm, row, err)
		}
		if arm == agent.Direct && (row.Supported != nil || len(row.Tools) != 0) {
			t.Fatal("unexpected direct evidence")
		}
		if arm == agent.Autonomous && (row.Calls != 2 || row.Tokens != 500 || row.Cost != 0.000968 || len(row.Evidence) != 1 || row.Evidence[0].Quote != "Reason: OOMKilled") {
			t.Fatalf("usage/quote error: %+v", row)
		}
		if arm == agent.Baseline && (row.Calls != 0 || row.Tokens != 0) {
			t.Fatal("paid baseline")
		}
	}
	if len(reqs) != 4 {
		t.Fatal(len(reqs))
	}
	for i, r := range reqs {
		input := r.Messages[1].Content
		if !strings.Contains(input, "alert-only") || strings.Contains(input, "pod-canary") != (i == 1 || i == 3) || strings.Contains(input, "event-canary") != (i == 1) || strings.Contains(input, "log-canary") != (i == 1) {
			t.Fatalf("wrong evidence for request %d: %s", i, input)
		}
		if (i < 2 && len(r.Tools) != 0) || (i >= 2 && len(r.Tools) != 3) {
			t.Fatalf("wrong tool access at request %d", i)
		}
	}
}

func TestFailuresRemainVisible(t *testing.T) {
	for _, tt := range []struct {
		name    string
		arm     agent.Arm
		script  []any
		failure string
		correct bool
	}{
		{"no tools in A", agent.Direct, []any{tool("get_events")}, "validation_rejected", false},
		{"no invented direct citations", agent.Direct, []any{answer}, "validation_rejected", false},
		{"no tools in B", agent.Fixed, []any{tool("get_events")}, "validation_rejected", false},
		{"missing", agent.Autonomous, []any{tool("read_log"), abstain}, "missing_tool", false},
		{"unsupported", agent.Fixed, []any{strings.Replace(answer, "line\":2", "line\":1", 1)}, "unsupported_citation", true},
		{"invalid", agent.Fixed, []any{strings.Replace(answer, "line\":2", "line\":9", 1)}, "validation_rejected", false},
		{"reasoning", agent.Fixed, []any{abstain}, "reasoning_error", false},
		{"step budget", agent.Autonomous, []any{tool("read_log"), tool("read_log"), tool("read_log"), tool("read_log"), tool("read_log")}, "budget_exhausted", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var reqs []request
			row, err := trial(context.Background(), sample(), tt.arm, 1, 8192, mock(t, &reqs, tt.script...))
			if err != nil || row.Failure != tt.failure || row.Correct != tt.correct || row.Tokens != 250*len(tt.script) || row.passed() {
				t.Fatalf("%+v %v", row, err)
			}
		})
	}
	c := sample()
	c.Status = strings.Repeat("prefix\n", 220) + c.Status
	var reqs []request
	row, err := trial(context.Background(), c, agent.Fixed, 1, 8192, mock(t, &reqs, abstain))
	if err != nil || row.Failure != "truncated" || strings.Contains(reqs[0].Messages[1].Content, "pod-canary") {
		t.Fatalf("%+v", row)
	}
}

func TestBudgetAndUsageFailClosed(t *testing.T) {
	var reqs []request
	row, err := trial(context.Background(), sample(), agent.Fixed, 1, 10, mock(t, &reqs))
	if err != nil || row.Calls != 0 || row.Failure != "budget_exhausted" {
		t.Fatalf("%+v", row)
	}
	row, err = trial(context.Background(), sample(), agent.Direct, 1, 6144, mock(t, &reqs, nil))
	if !errors.Is(err, agent.ErrTrialUsage) || row.Correct {
		t.Fatalf("%+v %v", row, err)
	}
	reqs = nil
	expensive := func(reply map[string]any) {
		reply["usage"] = map[string]int{"prompt_tokens": 5300, "completion_tokens": 30, "total_tokens": 5330}
		reply["choices"] = []any{map[string]any{"message": tool("get_pod_status")}}
	}
	row, err = trial(context.Background(), sample(), agent.Autonomous, 1, 6144, mock(t, &reqs, expensive))
	if err != nil || row.Calls != 1 || row.Failure != "budget_exhausted" || row.Tokens != 5330 {
		t.Fatalf("%+v", row)
	}
}

func TestFrozenManifest(t *testing.T) {
	path := filepath.Join("..", "..", HoldoutPath)
	cases, err := load(path)
	if err != nil || len(cases) != 14 {
		t.Fatalf("holdout: %d %v", len(cases), err)
	}
	counts := map[agent.Diagnosis]int{}
	for _, c := range cases {
		counts[c.Expected]++
	}
	if len(counts) != 6 || counts[agent.Unknown] != 4 {
		t.Fatal(counts)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(t.TempDir(), "changed.json")
	if err := os.WriteFile(tmp, append(b, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := load(tmp); err == nil {
		t.Fatal("accepted modified answers")
	}
}
