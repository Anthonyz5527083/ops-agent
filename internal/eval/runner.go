package eval

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

type Case struct {
	ID                string          `json:"id"`
	Input             string          `json:"input"`
	Case              string          `json:"case"`
	ExpectedTools     []string        `json:"expected_tools"`
	ExpectedCauseAny  []string        `json:"expected_cause_any"`
	ExpectedDiagnosis agent.Diagnosis `json:"expected_diagnosis"`
	ExpectedEvidence  []EvidenceCheck `json:"expected_evidence"`
	MaxSteps          int             `json:"max_steps"`
}

// All checks must match a cited line from the specified tool.
type EvidenceCheck struct {
	Tool     string `json:"tool"`
	Contains string `json:"contains"`
}

type CaseResult struct {
	ID              string
	OK              bool
	ToolHit         float64
	CauseHit        bool
	Steps           int
	Retried         bool
	MissingTools    []string
	Diagnosis       agent.Diagnosis
	MissingEvidence []EvidenceCheck
	Cause           string
	Err             string
}

type Report struct {
	Passed, Errors              int
	EvidenceHits, EvidenceCases int
	Elapsed                     time.Duration
	Total                       int
	ToolHitRate                 float64
	CauseHitRate                float64
	AvgSteps                    float64
	RetryExample                string
	Results                     []CaseResult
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
	return RunWithPlanner(ctx, cases, fixRoot, storeDir, agent.StubPlanner{})
}

func RunWithPlanner(ctx context.Context, cases []Case, fixRoot fixtures.Root, storeDir string, planner agent.Planner) (Report, error) {
	if len(cases) == 0 {
		return Report{}, fmt.Errorf("empty evaluation set")
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if !fixtures.ValidName(c.ID) || seen[c.ID] {
			return Report{}, fmt.Errorf("invalid or duplicate case id %q", c.ID)
		}
		if d := c.ExpectedDiagnosis; d != "" {
			if !d.Valid() || len(c.ExpectedCauseAny) != 0 {
				return Report{}, fmt.Errorf("%s: invalid or ambiguous expected diagnosis", c.ID)
			}
			if d != agent.Unknown && len(c.ExpectedEvidence) == 0 {
				return Report{}, fmt.Errorf("%s: missing evidence checks", c.ID)
			}
		}
		for _, check := range c.ExpectedEvidence {
			if strings.TrimSpace(check.Tool) == "" || strings.TrimSpace(check.Contains) == "" {
				return Report{}, fmt.Errorf("%s: invalid evidence check", c.ID)
			}
		}
		seen[c.ID] = true
	}
	start := time.Now()
	reg := tools.NewRegistry(
		tools.GetPodStatus{Fix: fixRoot},
		tools.GetEvents{Fix: fixRoot},
		tools.ReadLog{Fix: fixRoot},
		tools.GrepError{Fix: fixRoot},
		tools.GetMetrics{Fix: fixRoot},
	)
	store := agent.NewStore(storeDir)
	loop := &agent.Loop{Planner: planner, Tools: reg, Store: store, MaxSteps: 8}

	var rep Report
	var toolHits, causeHits, stepSum float64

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
		if ctx.Err() != nil {
			return Report{}, ctx.Err()
		}
		cr := CaseResult{ID: c.ID, Steps: sess.StepsUsed, Retried: sess.Retried}
		stepSum += float64(cr.Steps)
		rep.Total++
		if len(c.ExpectedEvidence) > 0 {
			rep.EvidenceCases++
		}
		if err != nil {
			cr.Err = err.Error()
			rep.Errors++
			rep.Results = append(rep.Results, cr)
			continue
		}
		cr.Cause = res.Cause
		cr.Diagnosis = sess.Diagnosis
		cr.ToolHit, cr.MissingTools = toolHit(c.ExpectedTools, res.Session.ToolsCalled)
		if c.ExpectedDiagnosis != "" {
			cr.CauseHit = !sess.Exhausted && sess.Diagnosis == c.ExpectedDiagnosis
		} else {
			// Quoted symptoms and suggested checks must not count as a verdict.
			cr.CauseHit = !sess.Exhausted && causeHit(c.ExpectedCauseAny, res.Cause)
		}
		cr.MissingEvidence = missingEvidence(c.ExpectedEvidence, sess.Evidence)
		if len(c.ExpectedEvidence) > 0 && len(cr.MissingEvidence) == 0 {
			rep.EvidenceHits++
		}
		cr.OK = cr.CauseHit && len(cr.MissingTools) == 0 && len(cr.MissingEvidence) == 0
		if cr.OK {
			rep.Passed++
		}
		if cr.Retried && rep.RetryExample == "" {
			rep.RetryExample = fmt.Sprintf("%s retried after tool error (fail_counts=%v)", c.ID, res.Session.FailCounts)
		}
		toolHits += cr.ToolHit
		if cr.CauseHit {
			causeHits++
		}
		rep.Results = append(rep.Results, cr)
	}
	rep.Elapsed = time.Since(start)
	n := float64(rep.Total)
	rep.ToolHitRate = toolHits / n
	rep.CauseHitRate = causeHits / n
	rep.AvgSteps = stepSum / n
	return rep, nil
}

func missingEvidence(checks []EvidenceCheck, evidence []agent.Evidence) []EvidenceCheck {
	var missing []EvidenceCheck
checks:
	for _, check := range checks {
		for _, e := range evidence {
			if e.Tool == check.Tool && strings.Contains(strings.ToLower(e.Quote), strings.ToLower(check.Contains)) {
				continue checks
			}
		}
		missing = append(missing, check)
	}
	return missing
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
	fmt.Fprintf(&b, "  passed:         %d/%d (errors=%d, elapsed=%s)\n", rep.Passed, rep.Total, rep.Errors, rep.Elapsed.Round(time.Millisecond))
	fmt.Fprintf(&b, "  tool-hit rate:  %.1f%%\n", rep.ToolHitRate*100)
	fmt.Fprintf(&b, "  cause-hit rate: %.1f%%\n", rep.CauseHitRate*100)
	if rep.EvidenceCases > 0 {
		fmt.Fprintf(&b, "  evidence checks passed: %d/%d cases\n", rep.EvidenceHits, rep.EvidenceCases)
	}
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
		if r.Diagnosis != "" {
			extra += " diagnosis=" + string(r.Diagnosis)
		}
		for _, miss := range r.MissingEvidence {
			extra += fmt.Sprintf(" missing_evidence=%s:%q", miss.Tool, miss.Contains)
		}
		if r.Err != "" {
			extra += " err=" + r.Err
		}
		fmt.Fprintf(&b, "  %-16s %s  tools=%.0f%% cause=%v steps=%d%s\n",
			r.ID, status, r.ToolHit*100, r.CauseHit, r.Steps, extra)
	}
	return b.String()
}
