package main

import (
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
)

func TestPlannerModes(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "unrelated")
	t.Setenv("OPS_AGENT_LLM", "deepseek")
	if _, _, err := buildPlanner("deepseek"); err == nil {
		t.Fatal("strict mode must require the provider's own key")
	}
	t.Setenv("DEEPSEEK_API_KEY", "fake")
	t.Setenv("DEEPSEEK_MODEL", "")
	for _, mode := range []string{"deepseek", "auto"} {
		p, label, err := buildPlanner(mode)
		m, ok := p.(*agent.OpenAIPlanner)
		if err != nil || !ok || m.Model != "deepseek-flash" || !strings.Contains(label, "deepseek") || strings.Contains(label, "fake") {
			t.Fatalf("%s: wrong planner or label", mode)
		}
		if (mode == "auto") != (m.Fallback != nil) {
			t.Fatalf("%s: wrong fallback policy", mode)
		}
	}
	p, _, _ := buildPlanner("rules")
	if _, ok := p.(agent.RulesPlanner); !ok {
		t.Fatal("explicit offline mode ignored")
	}
	if cmdEval([]string{"-planner", "auto"}) != 2 {
		t.Fatal("auto must be rejected for evaluation")
	}
	if cmdRun([]string{"-planner", "rules", "-input", "mystery", "-data", t.TempDir()}) != 2 {
		t.Fatal("unrecognized text must not select the crashloop fixture")
	}
}

func TestLiveRunRequiresExplicitTargetAndProvider(t *testing.T) {
	t.Setenv("OPS_AGENT_LLM", "deepseek")
	t.Setenv("DEEPSEEK_API_KEY", "fake")
	for _, pod := range []string{"", "--help", "x,y", "../other"} {
		if _, _, _, err := configure("kubectl", "default", pod, "", "auto"); err == nil {
			t.Fatalf("accepted pod %q", pod)
		}
	}
	_, p, _, err := configure("kubectl", "default", "web-0", "", "auto")
	if _, ok := p.(agent.RulesPlanner); err != nil || !ok {
		t.Fatalf("live auto must be offline: %T %v", p, err)
	}
	if _, _, _, err := configure("kubectl", "default", "web-0", "", "stub"); err == nil {
		t.Fatal("live stub accepted")
	}
	for _, mode := range []string{"legacy", "evidence"} {
		if cmdEval([]string{"-planner", mode}) != 2 {
			t.Fatalf("accepted %s for evaluation", mode)
		}
	}
}
