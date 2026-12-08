package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

type Case struct {
	ID               string   `json:"id"`
	Input            string   `json:"input"`
	Case             string   `json:"case"`
	ExpectedTools    []string `json:"expected_tools"`
	ExpectedCauseAny []string `json:"expected_cause_any"`
	MaxSteps         int      `json:"max_steps"`
}

type CaseResult struct {
	ID           string
	OK           bool
	ToolHit      float64
	CauseHit     bool
	Steps        int
	Retried      bool
	MissingTools []string
	Cause        string
	Err          string
}

type Report struct {
	Total        int
	ToolHitRate  float64
	CauseHitRate float64
	AvgSteps     float64
	RetryExample string
	Results      []CaseResult
}

func LoadCases(path string) ([]Case, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cases []Case
	if err := json.Unmarshal(b, &cases); err != nil {
		return nil, err
	}
	return cases, nil
}

func Run(ctx context.Context, cases []Case, fixRoot fixtures.Root, storeDir string) (Report, error) {
	reg := tools.NewRegistry(
		tools.GetPodStatus{Fix: fixRoot},
		tools.GetEvents{Fix: fixRoot},
		tools.ReadLog{Fix: fixRoot},
		tools.GrepError{Fix: fixRoot},
		tools.GetMetrics{Fix: fixRoot},
	)
	planner := agent.StubPlanner{}
	store := agent.NewStore(storeDir)
	loop := &agent.Loop{Planner: planner, Tools: reg, Store: store, MaxSteps: 8}

	var rep Report
	var toolHits, causeHits, stepSum float64
	var nToolsDenom float64

	for _, c := range cases {
		max := c.MaxSteps
		if max <= 0 {
			max = 8
		}
		loop.MaxSteps = max
		caseID := c.Case
		if caseID == "" {
			caseID = fixtures.ResolveCase(c.Input, "")
		}
		sess := agent.NewSession("eval-"+c.ID, c.Input, caseID)
		res, err := loop.Run(ctx, sess)
		cr := CaseResult{ID: c.ID}
		if err != nil {
			cr.Err = err.Error()
			cr.OK = false
			rep.Results = append(rep.Results, cr)
			rep.Total++
			continue
		}
		cr.Steps = res.Session.StepsUsed
		cr.Retried = res.Session.Retried
		cr.Cause = res.Cause
		cr.ToolHit, cr.MissingTools = toolHit(c.ExpectedTools, res.Session.ToolsCalled)
		cr.CauseHit = causeHit(c.ExpectedCauseAny, res.Cause+" "+res.Answer)
		cr.OK = cr.CauseHit && len(cr.MissingTools) == 0
		if cr.Retried && rep.RetryExample == "" {
			rep.RetryExample = fmt.Sprintf("%s retried after tool error (fail_counts=%v)", c.ID, res.Session.FailCounts)
		}
		toolHits += cr.ToolHit
		nToolsDenom++
		if cr.CauseHit {
			causeHits++
		}
		stepSum += float64(cr.Steps)
		rep.Results = append(rep.Results, cr)
		rep.Total++
	}
	if nToolsDenom > 0 {
		rep.ToolHitRate = toolHits / nToolsDenom
		rep.CauseHitRate = causeHits / nToolsDenom
		rep.AvgSteps = stepSum / nToolsDenom
	}
	return rep, nil
}

func toolHit(expected, called []string) (float64, []string) {
	if len(expected) == 0 {
		return 1, nil
	}
	set := map[string]bool{}
	for _, c := range called {
		set[c] = true
	}
	var miss []string
	hit := 0
	for _, e := range expected {
		if set[e] {
			hit++
		} else {
			miss = append(miss, e)
		}
	}
	return float64(hit) / float64(len(expected)), miss
}

func causeHit(needles []string, text string) bool {
	if len(needles) == 0 {
		return true
	}
	low := strings.ToLower(text)
	for _, n := range needles {
		if strings.Contains(low, strings.ToLower(n)) {
			return true
		}
	}
	return false
}

func FormatReport(rep Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "eval: %d cases\n", rep.Total)
	fmt.Fprintf(&b, "  tool-hit rate:  %.1f%%\n", rep.ToolHitRate*100)
	fmt.Fprintf(&b, "  cause-hit rate: %.1f%%\n", rep.CauseHitRate*100)
	fmt.Fprintf(&b, "  avg steps:      %.2f\n", rep.AvgSteps)
	if rep.RetryExample != "" {
		fmt.Fprintf(&b, "  retry example:  %s\n", rep.RetryExample)
	} else {
		b.WriteString("  retry example:  (none in this run — inject a bad path to see retry)\n")
	}
	b.WriteString("\nper-case:\n")
	for _, r := range rep.Results {
		status := "PASS"
		if !r.OK {
			status = "FAIL"
		}
		extra := ""
		if len(r.MissingTools) > 0 {
			extra = " missing=" + strings.Join(r.MissingTools, ",")
		}
		if r.Err != "" {
			extra += " err=" + r.Err
		}
		fmt.Fprintf(&b, "  %-16s %s  tools=%.0f%% cause=%v steps=%d%s\n",
			r.ID, status, r.ToolHit*100, r.CauseHit, r.Steps, extra)
	}
	return b.String()
}
