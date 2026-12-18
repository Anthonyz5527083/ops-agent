package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func putFakeKubectl(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

func hideKubectl(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

func TestResolveModeExplicit(t *testing.T) {
	hideKubectl(t)
	cases := map[string]Mode{
		"fixture":   ModeFixture,
		"fixtures":  ModeFixture,
		"demo":      ModeFixture,
		" Fixture ": ModeFixture,
		"client-go": ModeClientGo,
		"kubectl":   ModeKubectl,
		"k8s":       ModeKubectl,
		"cluster":   ModeKubectl,
		"KUBECTL":   ModeKubectl,
	}
	for in, want := range cases {
		if got := ResolveMode(in); got != want {
			t.Fatalf("ResolveMode(%q)=%s want %s", in, got, want)
		}
	}
}

func TestResolveModeAutoWithoutKubectl(t *testing.T) {
	hideKubectl(t)
	for _, in := range []string{"auto", "", "something-else"} {
		if got := ResolveMode(in); got != ModeFixture {
			t.Fatalf("ResolveMode(%q)=%s want fixture when kubectl missing", in, got)
		}
	}
	if KubectlAvailable() {
		t.Fatal("kubectl should not be on PATH")
	}
}

func TestResolveModeAutoWithKubectl(t *testing.T) {
	putFakeKubectl(t)
	if !KubectlAvailable() {
		t.Fatal("fake kubectl should be found")
	}
	for _, in := range []string{"auto", ""} {
		if got := ResolveMode(in); got != ModeKubectl {
			t.Fatalf("ResolveMode(%q)=%s want kubectl", in, got)
		}
	}
	if got := ResolveMode("fixture"); got != ModeFixture {
		t.Fatalf("explicit fixture should win, got %s", got)
	}
}

func TestNewReader(t *testing.T) {
	r, err := NewReader(ModeFixture, fixtureDir(t), nil, nil)
	if err != nil || r.Mode() != ModeFixture {
		t.Fatalf("fixture reader: %v %v", r, err)
	}
	r, err = NewReader(ModeKubectl, "", nil, nil)
	if err != nil || r.Mode() != ModeKubectl {
		t.Fatalf("kubectl reader: %v %v", r, err)
	}
	if _, err = NewReader(Mode("weird"), "", nil, nil); err == nil {
		t.Fatal("unknown mode should fail")
	}
}

func TestQueryFromArgs(t *testing.T) {
	q := QueryFromArgs(map[string]string{"case_id": "oom", "ns": "prod", "name": "worker-0", "container": "app", "path": "app.log"})
	want := Query{Case: "oom", Namespace: "prod", Pod: "worker-0", Container: "app", Path: "app.log"}
	if q != want {
		t.Fatalf("got %+v want %+v", q, want)
	}
	q = QueryFromArgs(map[string]string{"case": "pending", "case_id": "oom", "namespace": "a", "ns": "b", "pod": "p", "name": "n"})
	if q.Case != "pending" || q.Namespace != "a" || q.Pod != "p" {
		t.Fatalf("primary keys should win: %+v", q)
	}
}

func TestFixtureReadsAndRejectsBadCase(t *testing.T) {
	f := NewFixture(fixtureDir(t))
	for _, bad := range []string{"../oom", "oom/..", "a/b", `a\b`} {
		if _, err := f.Events(t.Context(), Query{Case: bad}); err == nil || !strings.Contains(err.Error(), "bad case") {
			t.Fatalf("case %q: err=%v want bad case", bad, err)
		}
	}
	log, err := f.Log(t.Context(), Query{Case: "crashloop", Path: "/var/log/app.log"})
	if err != nil || log == "" {
		t.Fatalf("log by path: %v", err)
	}
	if _, err := f.Log(t.Context(), Query{Case: "crashloop", Path: "missing.log"}); err == nil {
		t.Fatal("missing.log should fail so the loop can retry")
	}
	m, err := f.Metrics(t.Context(), Query{Case: "no-such-case"})
	if err == nil || m != "" {
		t.Fatalf("missing metrics must not count as successful evidence: %q %v", m, err)
	}
	cases, err := f.ListCases()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"authfail", "crashloop", "imagepull", "incident-06", "incident-07", "oom", "pending"}
	if !reflect.DeepEqual(cases, want) {
		t.Fatalf("cases=%v want %v", cases, want)
	}
}

type call struct {
	name string
	args string
}

func recordingKubectl(calls *[]call, reply func(args string) (string, error)) *Kubectl {
	k := NewKubectl()
	k.Exec = func(_ context.Context, name string, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		*calls = append(*calls, call{name, joined})
		return reply(joined)
	}
	return k
}

func TestKubectlEventsArgs(t *testing.T) {
	var calls []call
	k := recordingKubectl(&calls, func(string) (string, error) { return "events", nil })
	out, err := k.Events(t.Context(), Query{Namespace: "prod", Pod: "api-0"})
	if err != nil || out != "events" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	want := "-n prod get events --sort-by=.lastTimestamp --field-selector involvedObject.name=api-0"
	if len(calls) != 1 || calls[0].name != "kubectl" || calls[0].args != want {
		t.Fatalf("calls=%+v want %q", calls, want)
	}

	calls = nil
	if _, err := k.Events(t.Context(), Query{}); err != nil {
		t.Fatal(err)
	}
	if calls[0].args != "-n default get events --sort-by=.lastTimestamp" {
		t.Fatalf("namespace-wide events: %q", calls[0].args)
	}
}

func TestKubectlLogArgsAndTruncate(t *testing.T) {
	var calls []call
	k := recordingKubectl(&calls, func(string) (string, error) { return "0123456789", nil })
	k.MaxLogBytes = 4
	out, err := k.Log(t.Context(), Query{Pod: "api-0", Container: "sidecar"})
	if err != nil {
		t.Fatal(err)
	}
	if out != "6789" {
		t.Fatalf("log=%q want tail 6789", out)
	}
	if calls[0].args != "-n default logs api-0 --tail=200 -c sidecar" {
		t.Fatalf("args=%q", calls[0].args)
	}
}

func TestKubectlRejectsBadPod(t *testing.T) {
	var calls []call
	k := recordingKubectl(&calls, func(string) (string, error) { return "", nil })
	for _, pod := range []string{"../x", "a b"} {
		if _, err := k.PodStatus(t.Context(), Query{Pod: pod}); err == nil {
			t.Fatalf("pod %q should be rejected", pod)
		}
	}
	if len(calls) != 0 {
		t.Fatalf("bad pod should not exec: %+v", calls)
	}
}

func TestKubectlPodStatusDescribeFailureKeepsGet(t *testing.T) {
	var calls []call
	k := recordingKubectl(&calls, func(args string) (string, error) {
		if strings.Contains(args, "describe") {
			return "", errors.New("forbidden")
		}
		return "NAME STATUS\napi-0 Running", nil
	})
	out, err := k.PodStatus(t.Context(), Query{Pod: "api-0"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "api-0 Running") || !strings.Contains(out, "describe failed: forbidden") {
		t.Fatalf("out=%q", out)
	}
	if calls[0].args != "-n default get pod api-0 -o wide" {
		t.Fatalf("get args=%q", calls[0].args)
	}
}

func TestKubectlPodStatusGetFailure(t *testing.T) {
	var calls []call
	k := recordingKubectl(&calls, func(string) (string, error) { return "", errors.New("not found") })
	if _, err := k.PodStatus(t.Context(), Query{Pod: "api-0"}); err == nil || !strings.Contains(err.Error(), "get pod") {
		t.Fatalf("err=%v", err)
	}
	if _, err := k.PodStatus(t.Context(), Query{}); err == nil {
		t.Fatal("missing pod should fail")
	}
}

func TestKubectlMetricsReportsErrors(t *testing.T) {
	var calls []call
	k := recordingKubectl(&calls, func(args string) (string, error) {
		if strings.Contains(args, "top pod") {
			return "", errors.New("metrics API not available")
		}
		return "NAME CPU\nnode1 100m", nil
	})
	out, err := k.Metrics(t.Context(), Query{Namespace: "prod", Pod: "api-0"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "pod metrics: metrics API not available") || !strings.Contains(out, "node1 100m") {
		t.Fatalf("out=%q", out)
	}
	if calls[0].args != "-n prod top pod api-0 --containers" || calls[1].args != "top nodes" {
		t.Fatalf("calls=%+v", calls)
	}
}

func TestKubectlOnlyReadVerbs(t *testing.T) {
	var calls []call
	k := recordingKubectl(&calls, func(string) (string, error) { return "ok", nil })
	q := Query{Namespace: "default", Pod: "api-0"}
	_, _ = k.PodStatus(t.Context(), q)
	_, _ = k.Events(t.Context(), q)
	_, _ = k.Log(t.Context(), q)
	_, _ = k.Metrics(t.Context(), q)
	allowed := map[string]bool{"get": true, "describe": true, "logs": true, "top": true}
	for _, c := range calls {
		fields := strings.Fields(c.args)
		verb := ""
		for i := 0; i < len(fields); i++ {
			if fields[i] == "-n" {
				i++
				continue
			}
			verb = fields[i]
			break
		}
		if !allowed[verb] {
			t.Fatalf("non read-only verb %q in %q", verb, c.args)
		}
	}
	if len(calls) != 6 {
		t.Fatalf("calls=%d want 6", len(calls))
	}
}

func TestKubectlMissingMetricsAreNotEvidence(t *testing.T) {
	k := NewKubectl()
	k.Exec = func(context.Context, string, ...string) (string, error) {
		return "", errors.New("metrics API unavailable")
	}
	if out, err := k.Metrics(t.Context(), Query{Pod: "web-0"}); err == nil || out != "" {
		t.Fatal("failure was counted as data")
	}
}
