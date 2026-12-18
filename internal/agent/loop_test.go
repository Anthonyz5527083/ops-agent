package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

func TestLoopCrashloopOffline(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
	fix := fixtures.Root{Dir: root}
	reg := tools.RegistryFromFixtures(fix)
	dir := t.TempDir()
	loop := &Loop{
		Planner:  StubPlanner{},
		Tools:    reg,
		Store:    NewStore(dir),
		MaxSteps: 8,
		LockCase: true,
	}
	sess := NewSession("test-crash", "payment-api CrashLoopBackOff", "crashloop")
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cause == "" {
		t.Fatal("empty cause")
	}
	if !sess.Retried {
		t.Fatal("expected read_log retry on crashloop")
	}
	if sess.StepsUsed < 4 {
		t.Fatalf("steps=%d want >=4", sess.StepsUsed)
	}
}

type scriptedPlanner struct {
	steps []Step
	i     int
}

func (p *scriptedPlanner) Plan(ctx context.Context, in PlanInput) (Step, error) {
	_ = ctx
	_ = in
	if p.i >= len(p.steps) {
		return Step{Kind: "answer", Cause: "done", Answer: "done"}, nil
	}
	s := p.steps[p.i]
	p.i++
	return s, nil
}

func TestLoopFreePlanDoesNotInjectCase(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
	reg := tools.RegistryFromFixtures(fixtures.Root{Dir: root})
	planner := &scriptedPlanner{steps: []Step{
		{Kind: "tool_call", Tool: "get_pod_status", Args: map[string]string{"case": "oom"}},
		{Kind: "answer", Cause: "OOMKilled", Answer: "memory"},
	}}
	loop := &Loop{
		Planner:  planner,
		Tools:    reg,
		Store:    NewStore(t.TempDir()),
		MaxSteps: 8,
		LockCase: false,
		FreePlan: true,
	}
	sess := NewSession("free", "something about memory", "")
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.History) == 0 {
		t.Fatal("no history")
	}
	if sess.History[0].Args["case"] != "oom" {
		t.Fatalf("case=%q, free plan should keep planner args, not inject session case", sess.History[0].Args["case"])
	}
	if res.Cause != "OOMKilled" {
		t.Fatalf("cause=%q", res.Cause)
	}
}

func TestRecordLearnedSeparateFromFixtures(t *testing.T) {
	dir := t.TempDir()
	sess := NewSession("rec1", "batch-worker OOMKilled", "oom")
	sess.SourceMode = "fixture"
	sess.FinalCause = "OOMKilled limit"
	sess.FinalAnswer = "oom"
	sess.ToolsCalled = []string{"get_pod_status", "get_metrics"}
	sess.History = []Observation{
		{Tool: "get_pod_status", Output: "Last State: OOMKilled"},
		{Tool: "get_metrics", Output: "511Mi / 512Mi"},
	}
	path, err := RecordLearned(dir, sess)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(path, "testdata"+string(os.PathSeparator)+"fixtures") {
		t.Fatal("wrote into fixtures")
	}
	if _, err := os.Stat(filepath.Join(path, "meta.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(path, "pod_status.txt")); err != nil {
		t.Fatal(err)
	}
	// refuse fixtures path
	_, file, _, _ := runtime.Caller(0)
	fixRoot := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
	if _, err := RecordLearned(fixRoot, sess); err == nil {
		t.Fatal("expected refuse writing into fixtures")
	}
}

func TestEvidencePlannerGathersThenAnswers(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
	reg := tools.RegistryFromFixtures(fixtures.Root{Dir: root})
	loop := &Loop{
		Planner:     EvidencePlanner{},
		Tools:       reg,
		Store:       NewStore(t.TempDir()),
		MaxSteps:    8,
		LockCase:    false,
		FreePlan:    true,
		SourceMode:  "fixture",
		DefaultArgs: map[string]string{"case": "pending"},
	}
	sess := NewSession("ev1", "ml-train stuck", "")
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	if res.Cause == "" {
		t.Fatal("empty cause")
	}
	if len(sess.ToolsCalled) < 2 {
		t.Fatalf("tools=%v", sess.ToolsCalled)
	}
}
