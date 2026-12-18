package agent

import (
	"context"
	"strings"
	"testing"
)

func TestFinalResponseErrors(t *testing.T) {
	for content, want := range map[string]string{
		"not-json":                 "malformed JSON",
		`{"diagnosis":7}`:          "wrong JSON field type",
		`{"diagnosis":"new_code"}`: "missing or unsupported code",
		`{"diagnosis":"unknown","answer":"absent"}`: "empty answer or cause",
	} {
		var cr chatResp
		cr.Choices = append(cr.Choices, struct {
			Message chatMessage `json:"message"`
		}{Message: chatMessage{Content: content}})
		_, err := parseReply(cr, PlanInput{ToolsCalled: []string{"get_events"}})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want %s, got %v", want, err)
		}
	}
}

func TestReferencesUseOnlyVisibleLines(t *testing.T) {
	h := []Observation{
		{Tool: "read_log", Output: "private", Err: "internal/path/to/fixture"},
		{Tool: "get_events", Output: "header\r\n  \r\n原文\r\n" + strings.Repeat("x", 1200) + "\nsecret"},
	}
	prompt := formatHistory(h)
	if !strings.Contains(prompt, `line 3: "原文"`) || strings.Contains(prompt, "private") ||
		strings.Contains(prompt, "internal/path") || strings.Contains(prompt, "secret") || strings.Contains(prompt, "line 4:") {
		t.Fatalf("unexpected prompt: %s", prompt)
	}
	ok := Reference{2, 3}
	step, err := groundedAnswer(h, ImagePullFailed, "cause", "answer", []Reference{ok})
	if err != nil || len(step.Evidence) != 1 || step.Evidence[0] != (Evidence{ok, "get_events", "原文"}) {
		t.Fatalf("bad quote: %+v %v", step, err)
	}
	for _, refs := range [][]Reference{
		nil, {{0, 1}}, {{1, 1}}, {{2, 0}}, {{2, 2}}, {{2, 4}}, {{2, 5}}, {{3, 1}}, {ok, ok},
	} {
		if _, err := groundedAnswer(h, ImagePullFailed, "cause", "answer", refs); err == nil {
			t.Errorf("accepted invalid references %v", refs)
		}
	}
	if _, err := groundedAnswer(h, "made_up", "cause", "answer", []Reference{ok}); err == nil {
		t.Fatal("accepted an unsupported diagnosis")
	}
}

func TestMountWarningNeedsCurrentWaitingState(t *testing.T) {
	for _, tc := range []struct {
		reason string
		want   Diagnosis
	}{
		{"ContainerCreating", ConfigMissing}, {"Error", Unknown}, {"OOMKilled", OOMKilled},
	} {
		step, err := diagnose([]Observation{
			{Tool: "get_events", Output: `Warning FailedMount MountVolume.SetUp failed: configmap "example" not found`},
			{Tool: "get_pod_status", Output: "Reason: " + tc.reason},
		})
		if err != nil || step.Diagnosis != tc.want {
			t.Fatalf("reason %s: got %+v, %v", tc.reason, step, err)
		}
	}
}

func TestRulesIgnoreLabelsAndFailedTools(t *testing.T) {
	p := RulesPlanner{}
	in := PlanInput{CaseID: "oom", UserInput: "OOMKilled", History: []Observation{
		{Tool: "get_pod_status", Err: "failed", Output: "Reason: OOMKilled"},
		{Tool: "get_events", Output: "FailedScheduling: Insufficient cpu"},
		{Tool: "read_log", Output: "Reason: OOMKilled"},
	}}
	got, err := p.Plan(context.Background(), in)
	if err != nil || got.Diagnosis != InsufficientCPU || len(got.Evidence) != 1 || got.Evidence[0].Observation != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	in.History[1].Err = "failed"
	in.History[2].Err = "failed"
	if _, err := p.Plan(context.Background(), in); err == nil {
		t.Fatal("all tools failed but planner returned an answer")
	}
}
