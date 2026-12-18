package eval

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

func TestClientGoReplay(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata")
	cases, err := LoadCases(filepath.Join(dir, "eval", "clientgo.json"))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := RunWithPlanner(t.Context(), cases, fixtures.Root{Dir: filepath.Join(dir, "clientgo")}, t.TempDir(), agent.RulesPlanner{})
	if err != nil || rep.Passed != 2 || rep.EvidenceHits != 1 || rep.EvidenceCases != 1 {
		t.Fatalf("%v\n%s", err, FormatReport(rep))
	}
}

func TestK3sReplay(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata")
	cases, err := LoadCases(filepath.Join(dir, "eval", "k3s.json"))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := RunWithPlanner(context.Background(), cases, fixtures.Root{Dir: filepath.Join(dir, "k3s")}, t.TempDir(), agent.RulesPlanner{})
	if err != nil || rep.Passed != 6 || rep.EvidenceHits != 5 || rep.EvidenceCases != 5 {
		t.Fatalf("%v\n%s", err, FormatReport(rep))
	}
}

func TestGroundedSuite(t *testing.T) {
	cases, err := LoadCases(filepath.Join("..", "..", "testdata", "eval", "grounded.json"))
	if err != nil {
		t.Fatal(err)
	}
	rep, err := RunWithPlanner(context.Background(), cases, root, t.TempDir(), agent.RulesPlanner{})
	if err != nil || rep.Passed != 7 || rep.EvidenceHits != 6 || rep.EvidenceCases != 6 {
		t.Fatalf("%v\n%s", err, FormatReport(rep))
	}
}

// Keep the prompts and folder names fixed, then swap the underlying records.
// The verdict and saved source line must follow the records.
func TestSwappedFixtures(t *testing.T) {
	swapped := fixtures.Root{Dir: t.TempDir()}
	for to, from := range map[string]string{"pending": "oom", "oom": "pending"} {
		if err := os.Mkdir(swapped.CaseDir(to), 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"pod_status.txt", "events.txt", "app.log"} {
			s, err := root.ReadFile(from, name)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(swapped.CaseDir(to), name), []byte(s), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	cases := []Case{
		{ID: "a", Input: "check", Case: "oom", ExpectedDiagnosis: agent.InsufficientCPU, ExpectedEvidence: []EvidenceCheck{{"get_events", "Insufficient cpu"}}},
		{ID: "b", Input: "check", Case: "pending", ExpectedDiagnosis: agent.OOMKilled, ExpectedEvidence: []EvidenceCheck{{"get_pod_status", "OOMKilled"}}},
	}
	dir := t.TempDir()
	rep, err := RunWithPlanner(context.Background(), cases, swapped, dir, agent.RulesPlanner{})
	if err != nil || rep.Passed != 2 {
		t.Fatalf("%v\n%s", err, FormatReport(rep))
	}
	s, err := agent.NewStore(dir).Load("eval-a")
	if err != nil {
		t.Fatal(err)
	}
	if s.Diagnosis != agent.InsufficientCPU || len(s.Evidence) != 1 || s.Evidence[0].Line != 2 || !strings.Contains(s.Evidence[0].Quote, "Insufficient cpu") {
		t.Fatalf("unexpected saved diagnosis: %+v", s)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (rt roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

// Intercept requests at the transport boundary. No socket, real key or bill.
func TestDeepSeekGrounding(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "fake-provider-key")
	t.Setenv("DEEPSEEK_MODEL", "test-model")
	t.Setenv("OPENAI_API_KEY", "unrelated")
	t.Setenv("OPENAI_BASE_URL", "https://other.invalid")
	for _, tc := range []struct {
		name           string
		line           int
		passed, errors int
	}{
		{"termination reason", 9, 1, 0},
		{"unrelated header", 1, 0, 0},
		{"invented line", 999, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := agent.NewDeepSeekPlanner(nil)
			p.Client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != "https://api.deepseek.com/chat/completions" || r.Header.Get("Authorization") != "Bearer fake-provider-key" {
					t.Fatal("incorrect provider, path or credential")
				}
				var req struct {
					Model    string
					Messages []struct{ Content string }
					Parallel json.RawMessage `json:"parallel_tool_calls"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "test-model" || len(req.Messages) != 2 || req.Parallel != nil {
					t.Fatalf("unexpected request: %v", err)
				}
				message := req.Messages[1].Content
				body := `{"choices":[{"message":{"tool_calls":[{"type":"function","function":{"name":"get_pod_status","arguments":"{}"}}]}}]}`
				if strings.Contains(message, "observation 1") {
					if !strings.Contains(message, "line 9:") || strings.Contains(message, "expected_diagnosis") {
						t.Fatal("unexpected evidence format")
					}
					final, _ := json.Marshal(map[string]any{
						"diagnosis": "oom_killed", "answer": "OOMKilled", "cause": "OOMKilled",
						"evidence": []map[string]any{{"observation": 1, "line": tc.line, "quote": "OOMKilled"}},
					})
					b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(final)}}}})
					body = string(b)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			c := Case{ID: "check", Case: "oom", Input: "check", ExpectedDiagnosis: agent.OOMKilled, ExpectedEvidence: []EvidenceCheck{{"get_pod_status", "OOMKilled"}}}
			rep, err := RunWithPlanner(context.Background(), []Case{c}, root, t.TempDir(), p)
			if err != nil || rep.Passed != tc.passed || rep.EvidenceHits != tc.passed || rep.Errors != tc.errors || rep.EvidenceCases != 1 {
				t.Fatalf("%v\n%s", err, FormatReport(rep))
			}
		})
	}
}

func TestAnswerTextCannotSupplyMissingCause(t *testing.T) {
	p := scripted(func(in agent.PlanInput) (agent.Step, error) {
		return agent.Step{Kind: "answer", Cause: "unknown", Answer: "no evidence of OOMKilled"}, nil
	})
	r, err := RunWithPlanner(context.Background(), []Case{{ID: "negation", ExpectedCauseAny: []string{"OOMKilled"}}}, root, t.TempDir(), p)
	if err != nil || r.Passed != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}
