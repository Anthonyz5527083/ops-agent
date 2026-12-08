package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

// Loop runs plan → tool_call → observe → answer.
type Loop struct {
	Planner  Planner
	Tools    *tools.Registry
	Store    *Store
	MaxSteps int
}

// Result is what the CLI prints.
type Result struct {
	Session *Session
	Answer  string
	Cause   string
	Trace   []string
}

func (l *Loop) Run(ctx context.Context, sess *Session) (*Result, error) {
	if l.MaxSteps <= 0 {
		l.MaxSteps = 8
	}
	trace := []string{}
	for step := 0; step < l.MaxSteps; step++ {
		in := PlanInput{
			UserInput:   sess.UserInput,
			CaseID:      sess.CaseID,
			History:     sess.History,
			Hypotheses:  sess.Hypotheses,
			ToolsCalled: sess.ToolsCalled,
			FailCounts:  sess.FailCounts,
			MaxSteps:    l.MaxSteps,
			StepIndex:   step,
			ToolNames:   l.Tools.Names(),
		}
		plan, err := l.Planner.Plan(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("plan: %w", err)
		}
		sess.StepsUsed = step + 1

		switch strings.ToLower(plan.Kind) {
		case "answer":
			sess.FinalAnswer = plan.Answer
			sess.FinalCause = plan.Cause
			sess.Commands = plan.Commands
			if plan.Cause != "" {
				sess.Hypotheses = appendUnique(sess.Hypotheses, plan.Cause)
			}
			if l.Store != nil {
				_ = l.Store.Save(sess)
			}
			trace = append(trace, fmt.Sprintf("step %d: answer", step+1))
			return &Result{Session: sess, Answer: formatFinal(plan), Cause: plan.Cause, Trace: trace}, nil

		case "tool_call":
			if plan.Tool == "" {
				return nil, fmt.Errorf("planner returned empty tool")
			}
			if plan.Args == nil {
				plan.Args = map[string]string{}
			}
			if plan.Args["case"] == "" {
				plan.Args["case"] = sess.CaseID
			}
			trace = append(trace, fmt.Sprintf("step %d: tool_call %s", step+1, plan.Tool))
			out, callErr := l.Tools.Call(plan.Tool, plan.Args)
			attempt := sess.FailCounts[plan.Tool] + 1
			obs := Observation{
				Tool:    plan.Tool,
				Args:    plan.Args,
				Output:  out,
				Attempt: attempt,
			}
			if callErr != nil {
				obs.Err = callErr.Error()
				obs.Output = ""
				sess.FailCounts[plan.Tool] = attempt
				sess.Retried = true
				trace = append(trace, fmt.Sprintf("  error: %v (attempt %d)", callErr, attempt))
			} else {
				sess.ToolsCalled = appendUnique(sess.ToolsCalled, plan.Tool)
				trace = append(trace, "  ok, "+preview(out, 80))
			}
			sess.History = append(sess.History, obs)
			if l.Store != nil {
				_ = l.Store.Save(sess)
			}
		default:
			return nil, fmt.Errorf("unknown plan kind %q", plan.Kind)
		}
	}
	// max steps: force a coarse answer from last evidence
	fallback := Step{
		Kind:   "answer",
		Cause:  "达到 max steps，证据可能不完整",
		Answer: "步数用完了。已调用: " + strings.Join(sess.ToolsCalled, ", "),
	}
	sess.FinalAnswer = fallback.Answer
	sess.FinalCause = fallback.Cause
	if l.Store != nil {
		_ = l.Store.Save(sess)
	}
	return &Result{Session: sess, Answer: formatFinal(fallback), Cause: fallback.Cause, Trace: trace}, nil
}

func formatFinal(s Step) string {
	var b strings.Builder
	b.WriteString(s.Answer)
	if s.Cause != "" && !strings.Contains(s.Answer, s.Cause) {
		b.WriteString("\n\nlikely cause: ")
		b.WriteString(s.Cause)
	}
	if len(s.Commands) > 0 {
		b.WriteString("\n")
		for _, c := range s.Commands {
			b.WriteString("  $ ")
			b.WriteString(c)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

func preview(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
