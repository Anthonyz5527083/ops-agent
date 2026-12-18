package agent

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// EvidencePlanner answers from collected observations when FreePlan is on
// and there is no stub case to fall back to. It does not follow a fixed tool sequence.
type EvidencePlanner struct{}

func (EvidencePlanner) Plan(ctx context.Context, in PlanInput) (Step, error) {
	_ = ctx
	args0 := locatorArgs(in)
	if !hasLocator(args0) {
		return Step{
			Kind:   "answer",
			Cause:  "缺少 case= 或 pod=",
			Answer: "没有定位信息。fixture 请加 -case，集群请加 -pod（和 -namespace）。",
		}, nil
	}
	if len(in.History) == 0 {
		return Step{Kind: "tool_call", Tool: "get_pod_status", Args: args0}, nil
	}

	last := in.History[len(in.History)-1]
	if last.Err != "" && last.Attempt < 2 {
		args := cloneArgs(last.Args)
		if last.Tool == "read_log" {
			if args["path"] == "" || args["path"] == "missing.log" {
				args["path"] = "app.log"
			}
		}
		return Step{Kind: "tool_call", Tool: last.Tool, Args: args}, nil
	}

	called := map[string]bool{}
	for _, n := range in.ToolsCalled {
		called[n] = true
	}
	for name, n := range in.FailCounts {
		if n >= 2 {
			called[name] = true
		}
	}

	// Prefer gathering the common read set once, then answer from evidence.
	order := []string{"get_pod_status", "get_events", "read_log", "get_metrics", "grep_error"}
	for _, name := range order {
		if called[name] || (len(in.ToolNames) > 0 && !slices.Contains(in.ToolNames, name)) {
			continue
		}
		return Step{Kind: "tool_call", Tool: name, Args: locatorArgs(in)}, nil
	}

	if len(in.ToolsCalled) == 0 {
		return Step{
			Kind:   "answer",
			Cause:  "缺少 case= 或 pod=",
			Answer: "没有读到证据。fixture 请带 -case / case=，集群请带 -pod（和 -namespace）。",
		}, nil
	}
	return answerFromEvidence(in), nil
}

func answerFromEvidence(in PlanInput) Step {
	var snippets []string
	for _, obs := range in.History {
		if obs.Err != "" {
			snippets = append(snippets, fmt.Sprintf("%s error: %s", obs.Tool, obs.Err))
			continue
		}
		snippets = append(snippets, fmt.Sprintf("%s: %s", obs.Tool, trimEvidence(obs.Output, 240)))
	}
	body := strings.Join(snippets, "\n")
	cause := "根据已收集证据给出的粗结论（未走固定剧本）"
	if hit := firstKeyword(body); hit != "" {
		cause = hit
	}
	return Step{
		Kind:   "answer",
		Cause:  cause,
		Answer: "根据工具输出整理：\n" + body,
	}
}

func trimEvidence(s string, n int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func firstKeyword(text string) string {
	low := strings.ToLower(text)
	keys := []string{
		"oomkilled", "imagepullbackoff", "crashloopbackoff",
		"failedscheduling", "insufficient cpu", "unauthorized", "forbidden",
	}
	for _, k := range keys {
		if strings.Contains(low, k) {
			return k
		}
	}
	return ""
}

func locatorArgs(in PlanInput) map[string]string {
	args := map[string]string{}
	for k, v := range in.Defaults {
		if v != "" {
			args[k] = v
		}
	}
	if in.CaseID != "" && args["case"] == "" {
		args["case"] = in.CaseID
	}
	for _, obs := range in.History {
		if obs.Err != "" {
			continue
		}
		for _, k := range []string{"case", "pod", "namespace", "name"} {
			if obs.Args[k] != "" {
				args[k] = obs.Args[k]
			}
		}
	}
	return args
}

func hasLocator(args map[string]string) bool {
	return args["case"] != "" || args["pod"] != "" || args["name"] != ""
}
