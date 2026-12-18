package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Anthonyz5527083/ops-agent/internal/source"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

var ErrStepBudget = errors.New("tool batch exceeds remaining step budget")

// Loop runs plan → tool_call → observe → answer.
type Loop struct {
	Planner        Planner
	Tools          *tools.Registry
	Store          *Store
	MaxSteps       int
	LockCase       bool
	FreePlan       bool
	SourceMode     string
	AvailableCases []string
	RecordDir      string
	DefaultArgs    map[string]string
}

// Result is what the CLI prints.
type Result struct {
	Session     *Session
	Answer      string
	Cause       string
	Trace       []string
	LearnedPath string
}

func (l *Loop) Run(ctx context.Context, sess *Session) (*Result, error) {
	limit := l.MaxSteps
	if limit <= 0 {
		limit = 8
	}
	if sess.SourceMode == "" {
		sess.SourceMode = l.SourceMode
	}
	trace := []string{}
	for step := 0; step < limit; step++ {
		in := PlanInput{
			UserInput:      sess.UserInput,
			CaseID:         sess.CaseID,
			History:        sess.History,
			Hypotheses:     sess.Hypotheses,
			ToolsCalled:    sess.ToolsCalled,
			FailCounts:     sess.FailCounts,
			MaxSteps:       limit,
			StepIndex:      step,
			ToolNames:      l.Tools.Names(),
			FreePlan:       l.FreePlan,
			SourceMode:     sess.SourceMode,
			AvailableCases: l.AvailableCases,
			Defaults:       l.DefaultArgs,
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sess.StepsUsed = step + 1
		plan, err := l.Planner.Plan(ctx, in)
		if plan.Usage != nil {
			sess.ModelUsage = append(sess.ModelUsage, *plan.Usage)
		}
		if err == nil && len(plan.FollowingTools) >= limit-step {
			err = ErrStepBudget
		}
		if err != nil {
			if plan.Usage != nil && l.Store != nil {
				if saveErr := l.Store.Save(sess); saveErr != nil {
					return nil, fmt.Errorf("plan: %w, save session: %w", err, saveErr)
				}
			}
			return nil, fmt.Errorf("plan: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if plan.Fallback {
			sess.FallbackSteps = append(sess.FallbackSteps, step+1)
			trace = append(trace, fmt.Sprintf("step %d: planner fallback", step+1))
		}
		switch strings.ToLower(plan.Kind) {
		case "answer":
			sess.FinalAnswer = plan.Answer
			sess.FinalCause = plan.Cause
			sess.Diagnosis = plan.Diagnosis
			sess.Evidence = plan.Evidence
			sess.Commands = plan.Commands
			if plan.Cause != "" {
				sess.Hypotheses = appendUnique(sess.Hypotheses, plan.Cause)
			}
			trace = append(trace, fmt.Sprintf("step %d: answer", step+1))
			return l.finish(sess, plan, trace)

		case "tool_call":
			batch, err := l.callTools(ctx, sess, plan)
			if err != nil {
				return nil, err
			}
			for i, obs := range batch {
				if i > 0 {
					step++
				}
				sess.StepsUsed = step + 1
				trace = append(trace, fmt.Sprintf("step %d: tool_call %s", step+1, obs.Tool))
				obs.Attempt = sess.FailCounts[obs.Tool] + 1
				if obs.Err != "" {
					sess.FailCounts[obs.Tool] = obs.Attempt
					trace = append(trace, fmt.Sprintf("  error: %s (attempt %d)", obs.Err, obs.Attempt))
				} else {
					sess.ToolsCalled = appendUnique(sess.ToolsCalled, obs.Tool)
					trace = append(trace, "  ok, "+preview(obs.Output, 80))
				}
				if obs.Attempt > 1 {
					sess.Retried = true
				}
				sess.History = append(sess.History, obs)
				if l.Store != nil {
					if err := l.Store.Save(sess); err != nil {
						return nil, fmt.Errorf("save session: %w", err)
					}
				}
			}
		default:
			return nil, fmt.Errorf("unknown plan kind %q", plan.Kind)
		}
	}
	// max steps: force a coarse answer from last evidence
	sess.Exhausted = true
	fallback := Step{
		Kind:   "answer",
		Cause:  "达到 max steps，证据可能不完整",
		Answer: "步数用完了。已调用: " + strings.Join(sess.ToolsCalled, ", "),
	}
	sess.FinalAnswer = fallback.Answer
	sess.FinalCause = fallback.Cause
	return l.finish(sess, fallback, trace)
}

// Workers own disjoint slots. Only Run mutates the session, in planner order,
// so scheduling never changes citation numbers or the step budget.
func (l *Loop) callTools(ctx context.Context, sess *Session, plan Step) ([]Observation, error) {
	calls := make([]Observation, 1+len(plan.FollowingTools))
	calls[0] = Observation{Tool: plan.Tool, Args: plan.Args}
	for i, name := range plan.FollowingTools {
		calls[i+1].Tool = name
	}
	for i := range calls {
		obs := &calls[i]
		if obs.Tool == "" {
			return nil, fmt.Errorf("planner returned empty tool")
		}
		if obs.Args == nil {
			obs.Args = map[string]string{}
		}
		if l.LockCase || !l.FreePlan {
			for _, k := range []string{"case", "case_id"} {
				if id := obs.Args[k]; id != "" && id != sess.CaseID {
					return nil, fmt.Errorf("cross-case tool request refused")
				}
			}
			obs.Args["case"] = sess.CaseID
		}
		// Only the host chooses the live target.
		for k, v := range l.DefaultArgs {
			if v != "" {
				obs.Args[k] = v
			}
		}
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	run := func(o *Observation) {
		out, err := l.Tools.Call(ctx, o.Tool, o.Args)
		if err == nil {
			o.Output = out
			return
		}
		if _, fatal := errors.AsType[*source.ReadError](err); fatal {
			cancel(err)
		}
		o.Err = err.Error()
	}
	var workers sync.WaitGroup
	for i := range calls {
		if sess.SourceMode == string(source.ModeClientGo) && len(calls) > 1 {
			workers.Go(func() { run(&calls[i]) })
		} else {
			run(&calls[i])
		}
	}
	workers.Wait()
	if err := context.Cause(ctx); err != nil {
		return nil, err
	}
	return calls, nil
}

func (l *Loop) finish(sess *Session, plan Step, trace []string) (*Result, error) {
	if l.RecordDir != "" {
		path, recErr := RecordLearned(l.RecordDir, sess)
		if recErr != nil {
			trace = append(trace, fmt.Sprintf("record learned: %v", recErr))
		} else {
			sess.LearnedPath = path
			trace = append(trace, "recorded learned case -> "+path)
		}
	}
	if l.Store != nil {
		if err := l.Store.Save(sess); err != nil {
			return nil, fmt.Errorf("save session: %w", err)
		}
	}
	return &Result{Session: sess, Answer: formatFinal(plan), Cause: plan.Cause, Trace: trace, LearnedPath: sess.LearnedPath}, nil
}

func formatFinal(s Step) string {
	var b strings.Builder
	if s.Diagnosis != "" {
		fmt.Fprintf(&b, "diagnosis: %s\n", s.Diagnosis)
	}
	b.WriteString(s.Answer)
	if s.Diagnosis != Unknown && s.Cause != "" && !strings.Contains(s.Answer, s.Cause) {
		b.WriteString("\n\nlikely cause: ")
		b.WriteString(s.Cause)
	}
	for _, e := range s.Evidence {
		fmt.Fprintf(&b, "\n  [%d:%d %s] %q", e.Observation, e.Line, e.Tool, e.Quote)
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
