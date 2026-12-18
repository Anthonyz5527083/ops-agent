package agent

import (
	"context"
	"strings"
	"testing"
)

func TestEvidencePlannerNeedsLocator(t *testing.T) {
	step, err := EvidencePlanner{}.Plan(context.Background(), PlanInput{UserInput: "pod restarting", FreePlan: true})
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != "answer" {
		t.Fatalf("kind=%q want answer when no case/pod", step.Kind)
	}
	if !strings.Contains(step.Cause, "缺少") {
		t.Fatalf("cause=%q", step.Cause)
	}
}

func TestEvidencePlannerStartsWithPodStatus(t *testing.T) {
	step, err := EvidencePlanner{}.Plan(context.Background(), PlanInput{
		FreePlan: true,
		CaseID:   "oom",
	})
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != "tool_call" || step.Tool != "get_pod_status" {
		t.Fatalf("got %s %s, want tool_call get_pod_status", step.Kind, step.Tool)
	}
	if step.Args["case"] != "oom" {
		t.Fatalf("args=%v want case=oom", step.Args)
	}
}

func TestEvidencePlannerUsesPodFromDefaults(t *testing.T) {
	step, err := EvidencePlanner{}.Plan(context.Background(), PlanInput{
		FreePlan:   true,
		SourceMode: "kubectl",
		Defaults:   map[string]string{"pod": "payment-api", "namespace": "prod"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if step.Tool != "get_pod_status" {
		t.Fatalf("tool=%q", step.Tool)
	}
	if step.Args["pod"] != "payment-api" || step.Args["namespace"] != "prod" {
		t.Fatalf("args=%v", step.Args)
	}
	if _, ok := step.Args["case"]; ok {
		t.Fatalf("kubectl args should not carry case: %v", step.Args)
	}
}

func TestEvidencePlannerRetriesFailedToolOnce(t *testing.T) {
	in := PlanInput{
		FreePlan:    true,
		CaseID:      "crashloop",
		ToolsCalled: []string{"get_pod_status", "get_events"},
		History: []Observation{
			{Tool: "get_pod_status", Args: map[string]string{"case": "crashloop"}, Output: "CrashLoopBackOff", Attempt: 1},
			{Tool: "read_log", Args: map[string]string{"case": "crashloop", "path": "missing.log"}, Err: "no such file", Attempt: 1},
		},
		FailCounts: map[string]int{"read_log": 1},
	}
	step, err := EvidencePlanner{}.Plan(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != "tool_call" || step.Tool != "read_log" {
		t.Fatalf("got %s %s, want retry read_log", step.Kind, step.Tool)
	}
	if step.Args["path"] != "app.log" {
		t.Fatalf("retry path=%q want app.log", step.Args["path"])
	}
	if step.Args["case"] != "crashloop" {
		t.Fatalf("retry lost case: %v", step.Args)
	}
}

func TestEvidencePlannerSkipsToolAfterTwoFailures(t *testing.T) {
	in := PlanInput{
		FreePlan:    true,
		CaseID:      "crashloop",
		ToolsCalled: []string{"get_pod_status", "get_events"},
		History: []Observation{
			{Tool: "get_pod_status", Args: map[string]string{"case": "crashloop"}, Output: "CrashLoopBackOff", Attempt: 1},
			{Tool: "get_events", Args: map[string]string{"case": "crashloop"}, Output: "events", Attempt: 1},
			{Tool: "read_log", Args: map[string]string{"case": "crashloop"}, Err: "boom", Attempt: 1},
			{Tool: "read_log", Args: map[string]string{"case": "crashloop"}, Err: "boom", Attempt: 2},
		},
		FailCounts: map[string]int{"read_log": 2},
	}
	step, err := EvidencePlanner{}.Plan(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if step.Tool == "read_log" {
		t.Fatal("read_log failed twice, should move on")
	}
	if step.Kind != "tool_call" || step.Tool != "get_metrics" {
		t.Fatalf("got %s %s, want get_metrics", step.Kind, step.Tool)
	}
}

func TestEvidencePlannerGathersInOrder(t *testing.T) {
	order := []string{"get_pod_status", "get_events", "read_log", "get_metrics", "grep_error"}
	var called []string
	var hist []Observation
	for i, want := range order {
		step, err := EvidencePlanner{}.Plan(context.Background(), PlanInput{
			FreePlan:    true,
			CaseID:      "pending",
			ToolsCalled: called,
			History:     hist,
		})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 && len(hist) != 0 {
			t.Fatal("unreachable")
		}
		if step.Kind != "tool_call" || step.Tool != want {
			t.Fatalf("step %d: got %s %s want %s", i, step.Kind, step.Tool, want)
		}
		called = append(called, want)
		hist = append(hist, Observation{Tool: want, Args: step.Args, Output: "ok", Attempt: 1})
	}
	step, err := EvidencePlanner{}.Plan(context.Background(), PlanInput{
		FreePlan:    true,
		CaseID:      "pending",
		ToolsCalled: called,
		History:     hist,
	})
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != "answer" {
		t.Fatalf("after all tools: kind=%q want answer", step.Kind)
	}
}

func TestEvidencePlannerAnswerPicksKeyword(t *testing.T) {
	all := []string{"get_pod_status", "get_events", "read_log", "get_metrics", "grep_error"}
	hist := []Observation{
		{Tool: "get_pod_status", Args: map[string]string{"case": "imagepull"}, Output: "STATUS\nImagePullBackOff", Attempt: 1},
		{Tool: "get_events", Output: "Failed to pull image", Attempt: 1},
		{Tool: "read_log", Err: "no log", Attempt: 2},
		{Tool: "get_metrics", Output: "no metrics fixture for this case", Attempt: 1},
		{Tool: "grep_error", Output: "matched: ImagePullBackOff", Attempt: 1},
	}
	step, err := EvidencePlanner{}.Plan(context.Background(), PlanInput{
		FreePlan:    true,
		CaseID:      "imagepull",
		ToolsCalled: all,
		History:     hist,
		FailCounts:  map[string]int{"read_log": 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if step.Kind != "answer" {
		t.Fatalf("kind=%q", step.Kind)
	}
	if step.Cause != "imagepullbackoff" {
		t.Fatalf("cause=%q want imagepullbackoff", step.Cause)
	}
	if !strings.Contains(step.Answer, "read_log error: no log") {
		t.Fatalf("answer should include failed tool error: %q", step.Answer)
	}
}

func TestEvidencePlannerAnswerWithoutKeyword(t *testing.T) {
	step := answerFromEvidence(PlanInput{History: []Observation{
		{Tool: "get_pod_status", Output: "Running", Attempt: 1},
	}})
	if step.Cause == "" || strings.Contains(strings.ToLower(step.Cause), "oom") {
		t.Fatalf("cause=%q", step.Cause)
	}
}

func TestTrimEvidenceCutsLongOutput(t *testing.T) {
	long := strings.Repeat("x", 300)
	got := trimEvidence("  a\nb  ", 240)
	if got != "a b" {
		t.Fatalf("got %q", got)
	}
	got = trimEvidence(long, 240)
	if len(got) != 243 || !strings.HasSuffix(got, "...") {
		t.Fatalf("len=%d suffix=%v", len(got), strings.HasSuffix(got, "..."))
	}
}

func TestIsKnownFixture(t *testing.T) {
	for _, c := range []string{"crashloop", "imagepull", "oom", "pending", "authfail"} {
		if !IsKnownFixture(c) {
			t.Fatalf("%s should be known", c)
		}
	}
	for _, c := range []string{"", "custom", "OOM"} {
		if IsKnownFixture(c) {
			t.Fatalf("%q should not be known", c)
		}
	}
}
