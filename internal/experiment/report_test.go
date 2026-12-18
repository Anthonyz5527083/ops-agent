package experiment

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
)

func TestMetricsAndPairedCases(t *testing.T) {
	yes, no := true, false
	r := Report{Rows: []Row{
		{ID: "x", Round: 2, Arm: agent.Autonomous, Expected: agent.Unknown, Predicted: agent.Unknown, Correct: true, ElapsedMS: 20},
		{ID: "x", Round: 1, Arm: agent.Direct, Expected: agent.Unknown, Predicted: agent.Unknown, Correct: true},
		{ID: "x", Round: 1, Arm: agent.Fixed, Expected: agent.Unknown, Predicted: agent.Unknown, Correct: true, Supported: &yes},
		{ID: "x", Round: 1, Arm: agent.Autonomous, Expected: agent.Unknown, Predicted: agent.OOMKilled, Failure: "missing_tool", Supported: &no, ElapsedMS: 10},
		{ID: "x", Round: 2, Arm: agent.Direct, Expected: agent.Unknown, Predicted: agent.Unknown, Correct: true},
		{ID: "x", Round: 2, Arm: agent.Fixed, Expected: agent.Unknown, Predicted: agent.OOMKilled, Failure: "reasoning_error"},
		{ID: "y", Round: 1, Arm: agent.Autonomous, Expected: agent.Unknown, Failure: "validation_rejected", ElapsedMS: 40},
		{ID: "z", Round: 1, Arm: agent.Autonomous, Expected: agent.OOMKilled, Predicted: agent.Unknown, Failure: "reasoning_error", ElapsedMS: 30},
	}}
	r.summarize()
	s := r.Summary[2]
	if s.Arm != agent.Autonomous || s.Total != 4 || s.Accuracy != 0.25 || s.Errors != 1 || s.Negatives != 3 || *s.FPR != 1.0/3 || *s.AbstentionRate != 1.0/3 || s.P50 != 20 || s.P95 != 40 || s.Checks != 1 || s.Cited != 0 {
		t.Fatalf("metrics: %+v", s)
	}
	if len(r.Pairs) != 2 || r.Pairs[0].Regression != "missing_tool" || !r.Pairs[1].C || r.Pairs[1].B {
		t.Fatal(r.Pairs)
	}
	if !strings.Contains(r.markdown(), "x 第 1 轮 · missing_tool") {
		t.Fatal("missing regression review")
	}
}

func TestLiveRunCapturesRoundsAndStopsOnModelDrift(t *testing.T) {
	cases := []incident{sample()}
	var requests []request
	p := mock(t, &requests, direct, answer, tool("get_pod_status"), answer, direct, answer, tool("read_log"), abstain)
	dir := t.TempDir()
	save := func(r *Report) error { return r.write(dir) }
	cfg := Config{Repeat: 2, Budget: 6144, Live: true}
	r, err := run(context.Background(), cfg, cases, p, nil, save)
	if err != nil || !r.Complete || len(r.Rows) != 8 || len(r.Pairs) != 2 || r.Pairs[1].Regression != "missing_tool" || len(r.Fingerprints) != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	if err := save(&r); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted Report
	if err := json.Unmarshal(b, &persisted); err != nil || !persisted.Complete || strings.Contains(string(b), "mock-only") || len(persisted.Summary) != 4 {
		t.Fatalf("bad saved report: %v", err)
	}
	requests = nil
	drift := func(reply map[string]any) {
		reply["model"] = "novel-model"
		reply["choices"] = []any{map[string]any{"message": map[string]string{"content": answer}}}
	}
	r, err = run(context.Background(), cfg, cases, mock(t, &requests, direct, drift), nil, save)
	if err == nil || r.Complete || len(requests) != 2 {
		t.Fatalf("accepted a model change: %v", err)
	}
}

func TestNoKeyOrAPIInOfflineRun(t *testing.T) {
	r, err := run(context.Background(), Config{Repeat: 2}, []incident{sample()}, nil, nil, func(*Report) error { return nil })
	if err != nil || !r.Complete || len(r.Rows) != 2 {
		t.Fatal(err)
	}
	for _, row := range r.Rows {
		if !row.passed() || row.Calls != 0 || row.Arm != agent.Baseline {
			t.Fatalf("%+v", row)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r, err = run(ctx, Config{Repeat: 2, Live: true}, []incident{sample()}, nil, nil, func(*Report) error { return nil })
	if err == nil || r.Complete || len(r.Rows) > 0 {
		t.Fatal("cancel ignored")
	}
}

func TestArchivedExperiment(t *testing.T) {
	dir := filepath.Join("..", "..", "docs", "experiments", "v1")
	path := filepath.Join(dir, "report.json")
	if n, err := verify(path, filepath.Join("..", "..", HoldoutPath)); err != nil || n != 112 {
		t.Fatalf("archive %d: %v", n, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cases, err := load(filepath.Join("..", "..", HoldoutPath))
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Report){
		"quote":       func(r *Report) { r.Rows[2].Evidence[0].Quote += "!" },
		"cost":        func(r *Report) { r.Rows[3].Cost = 0 },
		"fingerprint": func(r *Report) { r.Rows[1].Usage[0].Fingerprint = "other" },
		"label":       func(r *Report) { r.Rows[0].Expected = agent.Unknown },
		"pair":        func(r *Report) { r.Pairs[0].Regression = "invented" },
		"summary":     func(r *Report) { r.Summary[0].Correct++ },
		"incomplete":  func(r *Report) { r.Complete = false },
	} {
		t.Run(name, func(t *testing.T) {
			var r Report
			if err := json.Unmarshal(data, &r); err != nil {
				t.Fatal(err)
			}
			change(&r)
			if err := audit(r, cases); err == nil {
				t.Fatal("accepted altered report")
			}
		})
	}
}

func TestLiveFailClosed(t *testing.T) {
	cfg := Config{Live: true, Repeat: 2, Budget: 6144}
	for _, name := range []string{"missing fingerprint", "changed fingerprint", "over budget", "no admissible request"} {
		t.Run(name, func(t *testing.T) {
			tc := cfg
			var requests []request
			alter := func(reply map[string]any) {
				reply["choices"] = []any{map[string]any{"message": map[string]string{"content": answer}}}
				switch name {
				case "missing fingerprint":
					delete(reply, "system_fingerprint")
				case "changed fingerprint":
					reply["system_fingerprint"] = "fp-y"
				case "over budget":
					reply["usage"] = map[string]int{"prompt_tokens": 6100, "completion_tokens": 100, "total_tokens": 6200}
				}
			}
			if name == "no admissible request" {
				tc.Budget = 1
			}
			model := mock(t, &requests, direct, alter)
			r, err := run(context.Background(), tc, []incident{sample()}, model, nil, func(*Report) error { return nil })
			if err == nil || r.Complete || len(requests) > 2 {
				t.Fatalf("unexpected continuation: %v", err)
			}
		})
	}
}
