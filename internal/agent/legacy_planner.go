package agent

import (
	"encoding/json"
	"fmt"
	"strings"
)

// The original JSON protocol lets the model select fixture folders.
// Only the explicit legacy planner uses it, never strict evaluations.
type llmStep struct {
	Kind     string            `json:"kind"`
	Tool     string            `json:"tool"`
	Args     map[string]string `json:"args"`
	Answer   string            `json:"answer"`
	Cause    string            `json:"cause"`
	Commands []string          `json:"commands"`
}

func parseLegacyReply(cr chatResp, in PlanInput) (Step, error) {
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
		return Step{}, fmt.Errorf("openai json: %w", err)
	}
	if ls.Kind == "" {
		ls.Kind = "answer"
	}
	if ls.Args == nil {
		ls.Args = map[string]string{}
	}
	// In locked demo mode, keep case filled; in free plan do not force a fixture id.
	if !in.FreePlan && ls.Args["case"] == "" && in.CaseID != "" {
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

func buildSystemPrompt(in PlanInput) string {
	var b strings.Builder
	b.WriteString("You are a read-only Kubernetes/ops troubleshooting planner.\n")
	b.WriteString("Reply with ONE JSON object only, no markdown:\n")
	b.WriteString("{\"kind\":\"tool_call\"|\"answer\",\"tool\":\"...\",\"args\":{...},\"answer\":\"...\",\"cause\":\"...\",\"commands\":[\"kubectl ...\"]}\n")
	b.WriteString("Tools: " + strings.Join(in.ToolNames, ", ") + "\n")
	b.WriteString("Never suggest apply/delete/exec/patch. Tools are read-only.\n")
	if in.FreePlan {
		b.WriteString("Free planning: choose the next tool from observations. Do not follow a fixed per-scenario sequence.\n")
		b.WriteString("Write the final cause from evidence you actually saw.\n")
		if in.SourceMode == "kubectl" || in.SourceMode == "client-go" {
			b.WriteString("Source=" + in.SourceMode + ": pass namespace= and pod= (or name=). Optional container= for logs.\n")
		} else {
			b.WriteString("Source=fixture: pass case= when reading a demo folder.\n")
			if len(in.AvailableCases) > 0 {
				b.WriteString("Available fixture cases: " + strings.Join(in.AvailableCases, ", ") + "\n")
			}
		}
		b.WriteString("case_hint is optional context only; you may ignore it if evidence points elsewhere.\n")
	} else {
		b.WriteString("Demo mode: args may include case= for the current fixture.\n")
	}
	return b.String()
}
