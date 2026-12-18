package agent

import (
	"context"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
	"testing"
)

func TestFallbackIsVisible(t *testing.T) {
	p := &OpenAIPlanner{Fallback: StubPlanner{}}
	l := Loop{Planner: p, Tools: tools.NewRegistry(), MaxSteps: 1}
	s := NewSession("offline", "error", "oom")
	if _, err := l.Run(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if len(s.FallbackSteps) != 1 || s.FallbackSteps[0] != 1 {
		t.Fatal("fallback was not recorded")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Plan(ctx, PlanInput{}); err != context.Canceled {
		t.Fatal("cancelled request used fallback")
	}
}
