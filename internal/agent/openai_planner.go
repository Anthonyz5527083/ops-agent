package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// OpenAIPlanner is a thin OpenAI-compatible chat wrapper.
// Only used when OPENAI_API_KEY is set (or OPS_AGENT_LLM=openai).
// Falls back is the caller's job — this just implements Planner.
type OpenAIPlanner struct {
	APIKey  string
	BaseURL string
	Model   string
	Client  *http.Client
	// Fallback used when the HTTP call fails or JSON is unusable.
	Fallback Planner
}

func NewOpenAIPlanner(fallback Planner) *OpenAIPlanner {
	base := os.Getenv("OPENAI_BASE_URL")
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	model := os.Getenv("OPS_AGENT_MODEL")
	if model == "" {
		model = "gpt-4o-mini"
	}
	return &OpenAIPlanner{
		APIKey:   os.Getenv("OPENAI_API_KEY"),
		BaseURL:  strings.TrimRight(base, "/"),
		Model:    model,
		Client:   &http.Client{Timeout: 45 * time.Second},
		Fallback: fallback,
	}
}

func (p *OpenAIPlanner) Plan(ctx context.Context, in PlanInput) (Step, error) {
	if p.APIKey == "" {
		if p.Fallback != nil {
			return p.Fallback.Plan(ctx, in)
		}
		return Step{}, fmt.Errorf("openai planner: no OPENAI_API_KEY")
	}
	step, err := p.planOnce(ctx, in)
	if err != nil {
		if p.Fallback != nil {
			return p.Fallback.Plan(ctx, in)
		}
		return Step{}, err
	}
	return step, nil
}

type chatReq struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResp struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}

type llmStep struct {
	Kind     string            `json:"kind"`
	Tool     string            `json:"tool"`
	Args     map[string]string `json:"args"`
	Answer   string            `json:"answer"`
	Cause    string            `json:"cause"`
	Commands []string          `json:"commands"`
}

func (p *OpenAIPlanner) planOnce(ctx context.Context, in PlanInput) (Step, error) {
	sys := `You are a read-only Kubernetes/ops troubleshooting planner.
Reply with ONE JSON object only, no markdown:
{"kind":"tool_call"|"answer","tool":"...","args":{"case":"..."},"answer":"...","cause":"...","commands":["kubectl ..."]}
Tools available: ` + strings.Join(in.ToolNames, ", ") + `
Never suggest apply/delete/exec/patch. Tools only read fixtures or logs.`

	user := fmt.Sprintf("input=%q case=%s step=%d/%d tools_called=%v fails=%v\nhistory:\n%s",
		in.UserInput, in.CaseID, in.StepIndex, in.MaxSteps, in.ToolsCalled, in.FailCounts, formatHistory(in.History))

	body, _ := json.Marshal(chatReq{
		Model: p.Model,
		Messages: []chatMessage{
			{Role: "system", Content: sys},
			{Role: "user", Content: user},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Step{}, err
	}
	req.Header.Set("Authorization", "Bearer "+p.APIKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := p.Client.Do(req)
	if err != nil {
		return Step{}, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode >= 300 {
		return Step{}, fmt.Errorf("openai http %d: %s", res.StatusCode, truncate(string(raw), 200))
	}
	var cr chatResp
	if err := json.Unmarshal(raw, &cr); err != nil {
		return Step{}, err
	}
	if len(cr.Choices) == 0 {
		return Step{}, fmt.Errorf("openai: empty choices")
	}
	content := strings.TrimSpace(cr.Choices[0].Message.Content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)
	var ls llmStep
	if err := json.Unmarshal([]byte(content), &ls); err != nil {
		return Step{}, fmt.Errorf("openai json: %w (%s)", err, truncate(content, 120))
	}
	if ls.Kind == "" {
		ls.Kind = "answer"
	}
	if ls.Args == nil {
		ls.Args = map[string]string{"case": in.CaseID}
	}
	if _, ok := ls.Args["case"]; !ok {
		ls.Args["case"] = in.CaseID
	}
	return Step{
		Kind:     ls.Kind,
		Tool:     ls.Tool,
		Args:     ls.Args,
		Answer:   ls.Answer,
		Cause:    ls.Cause,
		Commands: ls.Commands,
	}, nil
}

func formatHistory(hist []Observation) string {
	if len(hist) == 0 {
		return "(none)"
	}
	var b strings.Builder
	for i, o := range hist {
		fmt.Fprintf(&b, "%d. %s err=%q out=%s\n", i+1, o.Tool, o.Err, truncate(o.Output, 240))
	}
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
