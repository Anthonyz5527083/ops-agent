package agent

import (
	"context"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

func TestLoopCrashloopOffline(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
	fix := fixtures.Root{Dir: root}
	reg := tools.NewRegistry(
		tools.GetPodStatus{Fix: fix},
		tools.GetEvents{Fix: fix},
		tools.ReadLog{Fix: fix},
		tools.GrepError{Fix: fix},
		tools.GetMetrics{Fix: fix},
	)
	dir := t.TempDir()
	loop := &Loop{
		Planner:  StubPlanner{},
		Tools:    reg,
		Store:    NewStore(dir),
		MaxSteps: 8,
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
