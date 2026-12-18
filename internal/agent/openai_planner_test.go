package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeLLM is a local OpenAI-compatible server. It records requests and replies
// with a fixed status and body, so tests never need a real API key.
type fakeLLM struct {
	mu      sync.Mutex
	calls   int
	paths   []string
	auths   []string
	bodies  []chatReq
	status  int
	content string
	rawBody string
}

func (f *fakeLLM) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		f.paths = append(f.paths, r.URL.Path)
		f.auths = append(f.auths, r.Header.Get("Authorization"))
		b, _ := io.ReadAll(r.Body)
		var req chatReq
		_ = json.Unmarshal(b, &req)
		f.bodies = append(f.bodies, req)
		status := f.status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		if f.rawBody != "" {
			_, _ = w.Write([]byte(f.rawBody))
			return
		}
		resp := chatResp{}
		resp.Choices = append(resp.Choices, struct {
			Message chatMessage `json:"message"`
		}{Message: chatMessage{Role: "assistant", Content: f.content}})
		_ = json.NewEncoder(w).Encode(resp)
	}
}

type markerPlanner struct {
	name  string
	calls int
}

func (m *markerPlanner) Plan(ctx context.Context, in PlanInput) (Step, error) {
	m.calls++
	return Step{Kind: "answer", Cause: m.name, Answer: m.name}, nil
}

func newTestPlanner(t *testing.T, f *fakeLLM, key string, fallback Planner) *OpenAIPlanner {
	t.Helper()
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	// This suite covers the original free-planning JSON protocol.
	return &OpenAIPlanner{
		LegacyJSON: true,
		APIKey:     key,
		BaseURL:    srv.URL + "/v1",
		Model:      "test-model",
		Client:     srv.Client(),
		Fallback:   fallback,
	}
}

func TestOpenAIPlannerSendsRequestAndParsesToolCall(t *testing.T) {
	f := &fakeLLM{content: `{"kind":"tool_call","tool":"get_events","args":{"case":"oom"}}`}
	fb := &markerPlanner{name: "fallback"}
	p := newTestPlanner(t, f, "test-key", fb)

	step, err := p.Plan(context.Background(), PlanInput{
		UserInput: "batch-worker OOMKilled",
		CaseID:    "oom",
		FreePlan:  true,
		ToolNames: []string{"get_pod_status", "get_events"},
		History:   []Observation{{Tool: "get_pod_status", Output: "Last State: OOMKilled", Attempt: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != "tool_call" || step.Tool != "get_events" || step.Args["case"] != "oom" {
		t.Fatalf("step=%+v", step)
	}
	if fb.calls != 0 {
		t.Fatal("fallback should not run on success")
	}
	if f.calls != 1 {
		t.Fatalf("calls=%d", f.calls)
	}
	if f.paths[0] != "/v1/chat/completions" {
		t.Fatalf("path=%q", f.paths[0])
	}
	if f.auths[0] != "Bearer test-key" {
		t.Fatalf("auth header=%q", f.auths[0])
	}
	req := f.bodies[0]
	if req.Model != "test-model" {
		t.Fatalf("model=%q", req.Model)
	}
	if len(req.Messages) != 2 || req.Messages[0].Role != "system" || req.Messages[1].Role != "user" {
		t.Fatalf("messages=%+v", req.Messages)
	}
	if !strings.Contains(req.Messages[0].Content, "Free planning") {
		t.Fatalf("free plan prompt missing: %q", req.Messages[0].Content)
	}
	if !strings.Contains(req.Messages[1].Content, "OOMKilled") {
		t.Fatalf("history not sent: %q", req.Messages[1].Content)
	}
}

func TestOpenAIPlannerParsesAnswerVariants(t *testing.T) {
	cases := []struct {
		name    string
		content string
		kind    string
		cause   string
	}{
		{"plain", `{"kind":"answer","answer":"oom","cause":"OOMKilled","commands":["kubectl top pod"]}`, "answer", "OOMKilled"},
		{"fenced json", "```json\n{\"kind\":\"answer\",\"cause\":\"OOMKilled\"}\n```", "answer", "OOMKilled"},
		{"fenced bare", "```\n{\"kind\":\"answer\",\"cause\":\"OOMKilled\"}\n```", "answer", "OOMKilled"},
		{"empty kind becomes answer", `{"answer":"x","cause":"OOMKilled"}`, "answer", "OOMKilled"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeLLM{content: c.content}
			fb := &markerPlanner{name: "fallback"}
			p := newTestPlanner(t, f, "test-key", fb)
			step, err := p.Plan(context.Background(), PlanInput{CaseID: "oom"})
			if err != nil {
				t.Fatal(err)
			}
			if step.Kind != c.kind || step.Cause != c.cause {
				t.Fatalf("got kind=%q cause=%q", step.Kind, step.Cause)
			}
			if fb.calls != 0 {
				t.Fatal("valid JSON should not fall back")
			}
			if step.Args == nil {
				t.Fatal("args should be non-nil")
			}
		})
	}
}

func TestOpenAIPlannerCaseInjectionOnlyInDemoMode(t *testing.T) {
	content := `{"kind":"tool_call","tool":"get_pod_status"}`

	f := &fakeLLM{content: content}
	p := newTestPlanner(t, f, "test-key", nil)
	step, err := p.Plan(context.Background(), PlanInput{CaseID: "oom", FreePlan: false})
	if err != nil {
		t.Fatal(err)
	}
	if step.Args["case"] != "oom" {
		t.Fatalf("demo mode should fill case, args=%v", step.Args)
	}

	f2 := &fakeLLM{content: content}
	p2 := newTestPlanner(t, f2, "test-key", nil)
	step, err = p2.Plan(context.Background(), PlanInput{CaseID: "oom", FreePlan: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := step.Args["case"]; ok {
		t.Fatalf("free plan should not force case, args=%v", step.Args)
	}
}

func TestOpenAIPlannerFallsBackOnFailures(t *testing.T) {
	failures := []struct {
		name string
		f    *fakeLLM
	}{
		{"http 500", &fakeLLM{status: 500, rawBody: "server error"}},
		{"http 401", &fakeLLM{status: 401, rawBody: `{"error":"bad key"}`}},
		{"bad response json", &fakeLLM{rawBody: "not json"}},
		{"empty choices", &fakeLLM{rawBody: `{"choices":[]}`}},
		{"content not json", &fakeLLM{content: "I think the pod is out of memory."}},
		{"content broken json", &fakeLLM{content: `{"kind":"tool_call",`}},
	}
	for _, c := range failures {
		t.Run(c.name, func(t *testing.T) {
			fb := &markerPlanner{name: "stub"}
			p := newTestPlanner(t, c.f, "test-key", fb)
			step, err := p.Plan(context.Background(), PlanInput{CaseID: "oom"})
			if err != nil {
				t.Fatal(err)
			}
			if fb.calls != 1 || step.Cause != "stub" {
				t.Fatalf("expected stub fallback, fb.calls=%d step=%+v", fb.calls, step)
			}
			if c.f.calls != 1 {
				t.Fatalf("server calls=%d", c.f.calls)
			}
		})
	}
}

func TestOpenAIPlannerFallsBackWhenServerDown(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	fb := &markerPlanner{name: "stub"}
	p := &OpenAIPlanner{APIKey: "test-key", BaseURL: url + "/v1", Model: "m", Client: http.DefaultClient, Fallback: fb}
	step, err := p.Plan(context.Background(), PlanInput{CaseID: "oom"})
	if err != nil {
		t.Fatal(err)
	}
	if fb.calls != 1 || step.Cause != "stub" {
		t.Fatalf("expected fallback, step=%+v", step)
	}
}

func TestOpenAIPlannerNoKeySkipsHTTP(t *testing.T) {
	f := &fakeLLM{content: `{"kind":"answer","cause":"from model"}`}
	fb := &markerPlanner{name: "stub"}
	p := newTestPlanner(t, f, "", fb)
	step, err := p.Plan(context.Background(), PlanInput{CaseID: "oom"})
	if err != nil {
		t.Fatal(err)
	}
	if f.calls != 0 {
		t.Fatalf("no key should not call the API, calls=%d", f.calls)
	}
	if step.Cause != "stub" {
		t.Fatalf("cause=%q want stub", step.Cause)
	}
}

func TestOpenAIPlannerFreePlanFallbackChoice(t *testing.T) {
	t.Run("known fixture goes to stub", func(t *testing.T) {
		f := &fakeLLM{status: 500, rawBody: "err"}
		fb := &markerPlanner{name: "stub"}
		p := newTestPlanner(t, f, "test-key", fb)
		step, err := p.Plan(context.Background(), PlanInput{CaseID: "oom", FreePlan: true})
		if err != nil {
			t.Fatal(err)
		}
		if step.Cause != "stub" || fb.calls != 1 {
			t.Fatalf("step=%+v fb=%d", step, fb.calls)
		}
	})
	t.Run("unknown case goes to evidence planner", func(t *testing.T) {
		f := &fakeLLM{status: 500, rawBody: "err"}
		fb := &markerPlanner{name: "stub"}
		p := newTestPlanner(t, f, "test-key", fb)
		step, err := p.Plan(context.Background(), PlanInput{
			CaseID:   "custom",
			FreePlan: true,
			Defaults: map[string]string{"pod": "api-0", "namespace": "default"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if fb.calls != 0 {
			t.Fatal("unknown case should not use stub")
		}
		if step.Kind != "tool_call" || step.Tool != "get_pod_status" || step.Args["pod"] != "api-0" {
			t.Fatalf("expected EvidencePlanner first step, got %+v", step)
		}
	})
	t.Run("no case goes to evidence planner", func(t *testing.T) {
		f := &fakeLLM{content: "garbage"}
		fb := &markerPlanner{name: "stub"}
		p := newTestPlanner(t, f, "test-key", fb)
		step, err := p.Plan(context.Background(), PlanInput{FreePlan: true})
		if err != nil {
			t.Fatal(err)
		}
		if fb.calls != 0 {
			t.Fatal("no case should not use stub")
		}
		if step.Kind != "answer" || !strings.Contains(step.Cause, "缺少") {
			t.Fatalf("expected EvidencePlanner no-locator answer, got %+v", step)
		}
	})
}

func TestOpenAIPlannerNoFallbackReturnsError(t *testing.T) {
	f := &fakeLLM{status: 500, rawBody: "err"}
	p := newTestPlanner(t, f, "test-key", nil)
	if _, err := p.Plan(context.Background(), PlanInput{CaseID: "oom"}); err == nil {
		t.Fatal("expected error when no fallback and not free plan")
	}
}

func TestNewOpenAIPlannerReadsEnv(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "env-key")
	t.Setenv("OPENAI_BASE_URL", "http://127.0.0.1:9/v1/")
	t.Setenv("OPS_AGENT_MODEL", "my-model")
	p := NewOpenAIPlanner(StubPlanner{})
	if p.APIKey != "env-key" || p.BaseURL != "http://127.0.0.1:9/v1" || p.Model != "my-model" {
		t.Fatalf("key matches=%v base=%q model=%q", p.APIKey == "env-key", p.BaseURL, p.Model)
	}

	t.Setenv("OPENAI_BASE_URL", "")
	t.Setenv("OPS_AGENT_MODEL", "")
	p = NewOpenAIPlanner(StubPlanner{})
	if p.BaseURL != "https://api.openai.com/v1" || p.Model != "gpt-4o-mini" {
		t.Fatalf("defaults base=%q model=%q", p.BaseURL, p.Model)
	}
}

func TestBuildSystemPromptKubectl(t *testing.T) {
	s := buildSystemPrompt(PlanInput{FreePlan: true, SourceMode: "kubectl"})
	if !strings.Contains(s, "namespace=") || strings.Contains(s, "Available fixture cases") {
		t.Fatalf("kubectl prompt: %q", s)
	}
	s = buildSystemPrompt(PlanInput{FreePlan: true, SourceMode: "fixture", AvailableCases: []string{"oom", "pending"}})
	if !strings.Contains(s, "Available fixture cases: oom, pending") {
		t.Fatalf("fixture prompt: %q", s)
	}
	s = buildSystemPrompt(PlanInput{FreePlan: false})
	if !strings.Contains(s, "Demo mode") {
		t.Fatalf("demo prompt: %q", s)
	}
}
