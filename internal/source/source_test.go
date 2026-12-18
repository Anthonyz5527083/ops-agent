package source

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fixtureDir(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
}

func TestFixtureCrashloop(t *testing.T) {
	f := NewFixture(fixtureDir(t))
	out, err := f.PodStatus(t.Context(), Query{Case: "crashloop"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "CrashLoopBackOff") && !strings.Contains(out, "payment-api") {
		t.Fatalf("unexpected pod status: %q", out[:min(80, len(out))])
	}
	ev, err := f.Events(t.Context(), Query{Case: "crashloop"})
	if err != nil {
		t.Fatal(err)
	}
	if ev == "" {
		t.Fatal("empty events")
	}
}

func TestFixtureNeedsCase(t *testing.T) {
	f := NewFixture(fixtureDir(t))
	_, err := f.PodStatus(t.Context(), Query{})
	if err == nil {
		t.Fatal("expected error without case")
	}
}

func TestResolveMode(t *testing.T) {
	if ResolveMode("fixture") != ModeFixture {
		t.Fatal("fixture")
	}
	if ResolveMode("kubectl") != ModeKubectl {
		t.Fatal("kubectl")
	}
}

func TestKubectlFakePodStatus(t *testing.T) {
	k := NewKubectl()
	k.Exec = func(_ context.Context, name string, args ...string) (string, error) {
		if name != "kubectl" {
			t.Fatalf("name=%s", name)
		}
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " apply ") || strings.HasPrefix(joined, "apply ") {
			t.Fatal("write verb leaked")
		}
		if strings.Contains(joined, "get pod") {
			return "NAME READY STATUS\npayment-api 0/1 CrashLoopBackOff", nil
		}
		if strings.Contains(joined, "describe pod") {
			return "Name: payment-api\nStatus: CrashLoopBackOff", nil
		}
		return "", nil
	}
	out, err := k.PodStatus(t.Context(), Query{Pod: "payment-api", Namespace: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "CrashLoopBackOff") {
		t.Fatalf("got %q", out)
	}
}

func TestKubectlNeedsPod(t *testing.T) {
	k := NewKubectl()
	k.Exec = func(_ context.Context, name string, args ...string) (string, error) {
		t.Fatal("should not exec")
		return "", nil
	}
	_, err := k.Log(t.Context(), Query{Namespace: "default"})
	if err == nil {
		t.Fatal("expected need pod")
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
