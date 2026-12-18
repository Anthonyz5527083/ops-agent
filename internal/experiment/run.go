package experiment

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

const MaxSteps = 5

type Config struct {
	Repeat int  `json:"repeat"`
	Budget int  `json:"token_budget_per_arm_case_round"`
	Live   bool `json:"live"`
}

func (c Config) valid() bool {
	return c.Repeat >= 2 && c.Repeat <= 5 && c.Budget >= 1 && c.Budget <= 32768
}

type Report struct {
	Config
	Started      time.Time `json:"started_utc"`
	Dataset      string    `json:"holdout_sha256"`
	Complete     bool      `json:"complete"`
	Planned      int       `json:"planned_rows"`
	Steps        int       `json:"max_steps"`
	Requested    string    `json:"requested_model,omitempty"`
	Model        string    `json:"reported_model,omitempty"`
	Fingerprints []string  `json:"system_fingerprints,omitempty"`
	Temperature  float64   `json:"temperature"`
	Thinking     bool      `json:"thinking"`
	MaxOutput    int       `json:"max_completion_per_call"`
	Rates        Pricing   `json:"estimated_cny_per_million"`
	Rows         []Row     `json:"trials"`
	Summary      []Summary `json:"summary"`
	Pairs        []Pair    `json:"paired_outcomes,omitempty"`
}

type Row struct {
	ID        string             `json:"id"`
	Round     int                `json:"round"`
	Arm       agent.Arm          `json:"arm"`
	Expected  agent.Diagnosis    `json:"expected"`
	Predicted agent.Diagnosis    `json:"predicted,omitempty"`
	Correct   bool               `json:"correct"`
	Supported *bool              `json:"citation_support,omitempty"`
	Failure   string             `json:"failure,omitempty"`
	Detail    string             `json:"detail,omitempty"`
	Tools     []string           `json:"tools"`
	Evidence  []agent.Evidence   `json:"evidence,omitempty"`
	Cause     string             `json:"cause,omitempty"`
	Answer    string             `json:"answer,omitempty"`
	Steps     int                `json:"steps"`
	ElapsedMS float64            `json:"latency_ms"`
	Calls     int                `json:"calls"`
	Usage     []agent.ModelUsage `json:"usage,omitempty"`
	Tokens    int                `json:"tokens"`
	Cost      float64            `json:"estimated_cny"`
}

func (r Row) passed() bool { return r.Correct && (r.Supported == nil || *r.Supported) }

func Run(ctx context.Context, cfg Config, root string, progress func(Row)) (string, error) {
	if !cfg.valid() {
		return "", errors.New("repeat must be 2..5 and token budget 1..32768")
	}
	cases, err := load(HoldoutPath)
	if err != nil {
		return "", err
	}
	var model *agent.OpenAIPlanner
	if cfg.Live {
		model = agent.NewDeepSeekPlanner(nil)
		if model.APIKey == "" || model.Model != agent.TrialModel {
			return "", errors.New("live comparison requires DEEPSEEK_API_KEY and deepseek-flash")
		}
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, "v1-"+time.Now().UTC().Format("20060102-150405")+"-*")
	if err != nil {
		return "", err
	}
	save := func(rep *Report) error { return rep.write(dir) }
	rep, runErr := run(ctx, cfg, cases, model, progress, save)
	if err := save(&rep); err != nil {
		return dir, errors.Join(err, runErr)
	}
	return dir, runErr
}

func run(ctx context.Context, cfg Config, cases []incident, model *agent.OpenAIPlanner, progress func(Row), save func(*Report) error) (Report, error) {
	rep := Report{
		Config: cfg, Started: time.Now().UTC(), Dataset: Digest, Steps: MaxSteps,
		MaxOutput: agent.TrialMaxOutput, Temperature: agent.TrialTemperature, Rates: flashPeak,
	}
	arms := []agent.Arm{agent.Baseline}
	if cfg.Live {
		rep.Requested = agent.TrialModel
		arms = append(arms, agent.Direct, agent.Fixed, agent.Autonomous)
	}
	rep.Planned = len(cases) * cfg.Repeat * len(arms)
	for round := 1; round <= cfg.Repeat; round++ {
		for i, c := range cases {
			// Rotate the starting arm so the same arm does not always warm the cache.
			for j := range arms {
				if err := ctx.Err(); err != nil {
					return rep, err
				}
				arm := arms[(i+round-1+j)%len(arms)]
				row, err := trial(ctx, c, arm, round, cfg.Budget, model)
				rep.Rows = append(rep.Rows, row)
				if progress != nil {
					progress(row)
				}
				for _, u := range row.Usage {
					if rep.Model == "" {
						rep.Model = u.Model
					}
					if u.Model != rep.Model {
						return rep, errors.New("provider changed model during experiment")
					}
					if u.Fingerprint != "" && !slices.Contains(rep.Fingerprints, u.Fingerprint) {
						rep.Fingerprints = append(rep.Fingerprints, u.Fingerprint)
					}
					if err == nil && (len(rep.Fingerprints) != 1 || u.Fingerprint == "") {
						return rep, errors.New("provider fingerprint changed or was not reported")
					}
				}
				if err != nil {
					return rep, err
				}
			}
			// Checkpoint after every complete incident. Never retry a paid call silently.
			if err := save(&rep); err != nil {
				return rep, err
			}
		}
	}
	if cfg.Live && len(rep.Fingerprints) == 0 {
		return rep, errors.New("no model responses recorded, check the token budget")
	}
	rep.Complete = true
	return rep, nil
}

func trial(ctx context.Context, c incident, arm agent.Arm, round, budget int, model *agent.OpenAIPlanner) (Row, error) {
	start := time.Now()
	row := Row{ID: c.ID, Round: round, Arm: arm, Expected: c.Expected}
	reg := tools.NewRegistry(c.sources()...)
	planner := &agent.TrialPlanner{Model: model, Arm: arm, Budget: budget}
	loop := agent.Loop{Planner: planner, Tools: reg, MaxSteps: MaxSteps, LockCase: true, SourceMode: "fixture"}
	s := agent.NewSession("", c.Input, "")
	if arm == agent.Baseline {
		loop.Planner = agent.RulesPlanner{}
	}
	if arm == agent.Fixed {
		for _, tool := range c.sources() {
			out, err := reg.Call(ctx, tool.Name(), nil)
			if err != nil {
				return row, err
			}
			s.History = append(s.History, agent.Observation{Tool: tool.Name(), Output: out, Attempt: 1})
			s.ToolsCalled = append(s.ToolsCalled, tool.Name())
		}
	}
	_, err := loop.Run(ctx, s)
	row.ElapsedMS = float64(time.Since(start)) / float64(time.Millisecond)
	row.Predicted, row.Evidence, row.Cause, row.Answer = s.Diagnosis, s.Evidence, s.FinalCause, s.FinalAnswer
	row.Steps, row.Usage, row.Calls = s.StepsUsed, s.ModelUsage, planner.Calls
	for _, o := range s.History {
		row.Tools = append(row.Tools, o.Tool)
	}
	for _, u := range s.ModelUsage {
		row.Tokens += u.TotalTokens
		row.Cost += flashPeak.price(u)
	}
	row.Supported = checkSupport(c, row)
	if err != nil {
		row.Detail = err.Error()
	}
	switch {
	case row.Tokens > budget:
		row.Failure = "budget_exhausted"
		return row, errors.New("reported tokens exceeded the trial budget")
	case ctx.Err() != nil:
		row.Failure = "cancelled"
		return row, ctx.Err()
	case errors.Is(err, agent.ErrTrialProvider), errors.Is(err, agent.ErrTrialUsage):
		row.Failure = "provider_error"
		return row, err
	case len(s.FallbackSteps) > 0:
		return row, fmt.Errorf("fallback in controlled run")
	case s.Exhausted, errors.Is(err, agent.ErrStepBudget), errors.Is(err, agent.ErrTokenBudget):
		row.Failure = "budget_exhausted"
		if s.Exhausted {
			row.Detail = "step limit reached"
		}
	case err != nil:
		row.Failure = "validation_rejected"
	default:
		row.Correct = s.Diagnosis == c.Expected
		if !row.passed() {
			row.Failure = attribute(c, row, s.History)
		}
	}
	return row, nil
}

func checkSupport(c incident, row Row) *bool {
	if row.Arm == agent.Direct || len(c.Support) == 0 {
		return nil
	}
	ok := true
	for _, check := range c.Support {
		if !slices.ContainsFunc(row.Evidence, func(e agent.Evidence) bool {
			return e.Tool == check.Tool && strings.Contains(e.Quote, check.Contains)
		}) {
			ok = false
			break
		}
	}
	return &ok
}

// Observable causes take priority over a residual inference error.
func attribute(c incident, r Row, history []agent.Observation) string {
	if r.Arm != agent.Direct {
		for _, check := range c.Support {
			if !slices.Contains(r.Tools, check.Tool) {
				return "missing_tool"
			}
		}
		for _, check := range c.Support {
			for _, o := range history {
				if check.Tool == o.Tool && strings.Contains(o.Output, check.Contains) && !strings.Contains(strings.Join(agent.VisibleLines(o), "\n"), check.Contains) {
					return "truncated"
				}
			}
		}
	}
	if r.Correct {
		return "unsupported_citation"
	}
	return "reasoning_error"
}
