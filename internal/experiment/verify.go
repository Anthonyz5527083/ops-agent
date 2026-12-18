package experiment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
)

// Verify checks the internal consistency of a saved report without making
// requests. It cannot authenticate provider responses or measured wall times.
func Verify(path string) (int, error) {
	return verify(path, HoldoutPath)
}

func verify(path, manifest string) (int, error) {
	cases, err := load(manifest)
	if err != nil {
		return 0, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	var r Report
	if err := json.Unmarshal(data, &r); err != nil {
		return 0, err
	}
	if err := audit(r, cases); err != nil {
		return 0, err
	}
	return len(r.Rows), nil
}

func audit(r Report, cases []incident) error {
	if !r.Complete || r.Dataset != Digest || !r.Config.valid() ||
		r.Steps != MaxSteps || r.Rates != flashPeak || r.Temperature != agent.TrialTemperature || r.Thinking || r.MaxOutput != agent.TrialMaxOutput {
		return errors.New("incomplete report or unexpected protocol")
	}
	arms := []agent.Arm{agent.Baseline}
	if r.Live {
		if r.Requested != agent.TrialModel || r.Model == "" || len(r.Fingerprints) != 1 || r.Fingerprints[0] == "" {
			return errors.New("unverified model or fingerprint")
		}
		arms = append(arms, agent.Direct, agent.Fixed, agent.Autonomous)
	}
	if r.Planned != len(cases)*len(arms)*r.Repeat || len(r.Rows) != r.Planned {
		return errors.New("wrong trial count")
	}
	i := 0
	for round := 1; round <= r.Repeat; round++ {
		for k, c := range cases {
			for j := range arms {
				row := r.Rows[i]
				i++
				if row.ID != c.ID || row.Round != round || row.Arm != arms[(k+round-1+j)%len(arms)] {
					return fmt.Errorf("trial %d missing or out of order", i)
				}
				if err := auditRow(r, c, row); err != nil {
					return fmt.Errorf("trial %d (%s/%d/%s): %w", i, c.ID, round, row.Arm, err)
				}
			}
		}
	}
	summary, pairs := r.Summary, r.Pairs
	r.summarize()
	if !reflect.DeepEqual(summary, r.Summary) || !reflect.DeepEqual(pairs, r.Pairs) {
		return errors.New("aggregates or paired outcomes disagree")
	}
	return nil
}

func auditRow(r Report, c incident, row Row) error {
	if row.Expected != c.Expected || row.Correct != (row.Predicted == c.Expected) ||
		row.Predicted != "" && !row.Predicted.Valid() || row.ElapsedMS < 0 || row.Steps < 1 || row.Steps > r.Steps {
		return errors.New("invalid verdict, timing or steps")
	}
	if row.Calls != len(row.Usage) || row.Calls > row.Steps {
		return errors.New("request count mismatch")
	}
	tokens, requested := 0, 0
	var cost float64
	for _, u := range row.Usage {
		if !r.Live || u.Model != r.Model || u.Fingerprint != r.Fingerprints[0] ||
			u.PromptTokens <= 0 || u.CompletionTokens < 0 || u.CompletionTokens > r.MaxOutput ||
			u.CacheHits < 0 || u.CacheHits > u.PromptTokens || u.ToolCalls < 0 ||
			u.TotalTokens != u.PromptTokens+u.CompletionTokens {
			return errors.New("inconsistent response metadata")
		}
		tokens += u.TotalTokens
		requested += u.ToolCalls
		cost += r.Rates.price(u)
	}
	if tokens != row.Tokens || tokens > r.Budget || math.Abs(cost-row.Cost) > 1e-10 {
		return errors.New("usage or cost mismatch")
	}
	all := []string{"get_pod_status", "get_events", "read_log"}
	switch row.Arm {
	case agent.Direct:
		if len(row.Tools) > 0 || row.Calls > 1 || row.Steps != 1 {
			return errors.New("unexpected direct observations")
		}
	case agent.Fixed:
		if !slices.Equal(all, row.Tools) || row.Calls > 1 || row.Steps != 1 {
			return errors.New("inconsistent fixed evidence")
		}
	case agent.Autonomous:
		if requested < len(row.Tools) || row.Predicted.Valid() && requested != len(row.Tools) {
			return errors.New("inconsistent tool count")
		}
	case agent.Baseline:
		if !slices.Equal(all, row.Tools) || row.Calls != 0 {
			return errors.New("invalid rules baseline")
		}
	}
	if row.Arm == agent.Autonomous && row.Predicted.Valid() && (len(row.Tools) == 0 || row.Calls < 2) {
		return errors.New("agent verdict without a tool round")
	}
	if row.Arm != agent.Baseline && row.Predicted.Valid() && row.Calls == 0 {
		return errors.New("no model response")
	}
	var history []agent.Observation
	for _, name := range row.Tools {
		index := slices.Index(all, name)
		if index < 0 {
			return errors.New("unexpected tool")
		}
		out, _ := c.sources()[index].Run(context.Background(), nil)
		history = append(history, agent.Observation{Tool: name, Output: out})
	}
	if len(row.Evidence) > 5 || !row.Predicted.Valid() && len(row.Evidence) > 0 {
		return errors.New("invalid citation count")
	}
	seen := map[agent.Reference]bool{}
	for _, ev := range row.Evidence {
		if seen[ev.Reference] || ev.Observation < 1 || ev.Observation > len(history) {
			return errors.New("invalid reference")
		}
		seen[ev.Reference] = true
		o := history[ev.Observation-1]
		lines := agent.VisibleLines(o)
		if o.Tool != ev.Tool || ev.Line < 1 || ev.Line > len(lines) || lines[ev.Line-1] != ev.Quote {
			return errors.New("citation differs from snapshot")
		}
	}
	if !reflect.DeepEqual(row.Supported, checkSupport(c, row)) {
		return errors.New("citation score mismatch")
	}
	if !row.Predicted.Valid() {
		if row.Failure != "validation_rejected" && row.Failure != "budget_exhausted" || row.Detail == "" {
			return errors.New("unexplained invalid answer")
		}
	} else {
		if row.Arm != agent.Direct && row.Predicted != agent.Unknown && len(row.Evidence) == 0 {
			return errors.New("missing citation")
		}
		if row.passed() && row.Failure != "" || !row.passed() && row.Failure != attribute(c, row, history) {
			return errors.New("failure attribution mismatch")
		}
	}
	return nil
}
