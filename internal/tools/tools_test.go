package tools

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
)

func fixtureRoot(t *testing.T) fixtures.Root {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("no caller")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "fixtures")
	return fixtures.Root{Dir: root}
}

func TestReadOnlyRefuseWrite(t *testing.T) {
	fix := fixtureRoot(t)
	reg := NewRegistry(ReadLog{Fix: fix})
	_, err := reg.Call(t.Context(), "read_log", map[string]string{
		"case":   "crashloop",
		"delete": "pod/foo",
	})
	if err == nil {
		t.Fatal("expected refuse write-like arg")
	}
}

func TestReadLogCrashloop(t *testing.T) {
	fix := fixtureRoot(t)
	reg := NewRegistry(ReadLog{Fix: fix}, GrepError{Fix: fix})
	out, err := reg.Call(t.Context(), "read_log", map[string]string{"case": "crashloop"})
	if err != nil {
		t.Fatal(err)
	}
	if out == "" {
		t.Fatal("empty log")
	}
	g, err := reg.Call(t.Context(), "grep_error", map[string]string{"case": "crashloop"})
	if err != nil {
		t.Fatal(err)
	}
	if g == "no known error keywords matched" {
		t.Fatalf("expected keyword hits, got %q", g)
	}
}

func TestRegistryFromKubectlFake(t *testing.T) {
	k := source.NewKubectl()
	k.Exec = func(_ context.Context, name string, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "apply") || strings.Contains(joined, "delete") {
			t.Fatalf("write leaked: %s", joined)
		}
		if strings.Contains(joined, "get pod") {
			return "NAME STATUS\npayment-api CrashLoopBackOff", nil
		}
		if strings.Contains(joined, "describe pod") {
			return "Status: CrashLoopBackOff", nil
		}
		return "ok", nil
	}
	reg := RegistryFrom(k)
	out, err := reg.Call(t.Context(), "get_pod_status", map[string]string{"pod": "payment-api", "namespace": "default"})
	if err != nil {
		t.Fatal(err)
	}
	if out == "" {
		t.Fatal("empty")
	}
}

func TestGrepErrorMatchesFixtureKeywords(t *testing.T) {
	reg := RegistryFromFixtures(fixtureRoot(t))
	cases := map[string][]string{
		"crashloop": {"CrashLoopBackOff", `configmap "payment-config" not found`},
		"pending":   {"Insufficient cpu", "0/3 nodes are available"},
		"oom":       {"OOMKilled"},
		"imagepull": {"ImagePullBackOff"},
		"authfail":  {"401"},
	}
	for caseID, wants := range cases {
		out, err := reg.Call(t.Context(), "grep_error", map[string]string{"case": caseID})
		if err != nil {
			t.Fatalf("%s: %v", caseID, err)
		}
		for _, w := range wants {
			if !strings.Contains(out, w) {
				t.Errorf("%s: grep_error missing %q, got %q", caseID, w, out)
			}
		}
	}
}

func TestGrepErrorTextExitCode(t *testing.T) {
	reg := RegistryFromFixtures(fixtureRoot(t))
	out, err := reg.Call(t.Context(), "grep_error", map[string]string{"text": "container exit code 137 and secret " + `"db-pass"` + " not found"})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"exit code 137", `secret "db-pass" not found`} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q, got %q", w, out)
		}
	}
}
