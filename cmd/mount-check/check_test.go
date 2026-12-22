package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
)

// Retain real tool output. Only synthesize the session envelope and target args.
func replay(t *testing.T) request {
	t.Helper()
	r, err := demo()
	if err != nil {
		t.Fatal(err)
	}
	r.demo = false
	for i, s := range []*agent.Session{r.before, r.after} {
		s.SourceMode = "client-go"
		s.CreatedAt = time.Date(2026, 12, 1, 0, i, 0, 0, time.UTC)
		s.UpdatedAt = s.CreatedAt.Add(time.Second)
		for j := range s.History {
			s.History[j].Args = map[string]string{"namespace": "ops-lab", "pod": "sample"}
		}
	}
	return r
}

func TestCheck(t *testing.T) {
	t.Chdir("../..")
	cases := []struct {
		name, want string
		change     func(*request)
	}{
		{"replay", "startup_observed", func(q *request) {}},
		{"different-app", "inconclusive", func(q *request) {
			q.after.History[0].Output = strings.Replace(q.after.History[0].Output, "Container: app", "Container: other", 1)
		}},
		{"unconfirmed", "confirm_replacement", func(q *request) { q.confirmUID = "" }},
		{"wrong-confirmation", "confirm_replacement", func(q *request) { q.confirmUID = "other" }},
		{"stale", "inconclusive", func(q *request) { q.after.UpdatedAt = q.before.CreatedAt.Add(31 * time.Minute) }},
		{"overlap", "inconclusive", func(q *request) { q.after.CreatedAt = q.before.UpdatedAt }},
		{"same-session", "inconclusive", func(q *request) { q.after.ID = q.before.ID }},
		{"wrong-pod", "inconclusive", func(q *request) { q.after.History[1].Args["pod"] = "another" }},
		{"wrong-namespace", "inconclusive", func(q *request) { q.before.History[1].Args["namespace"] = "other" }},
		{"foreign-template", "inconclusive", func(q *request) { q.baseline.Namespace = "other" }},
		{"wrong-reference", "inconclusive", func(q *request) { q.current.Spec.Volumes[0].ConfigMap.Name = "typo" }},
		{"mount-changed", "inconclusive", func(q *request) { q.current.Spec.Containers[0].VolumeMounts[0].MountPath = "/opt" }},
		{"optional", "inconclusive", func(q *request) { b := true; q.current.Spec.Volumes[0].ConfigMap.Optional = &b }},
		{"two-problems", "inconclusive", func(q *request) { q.before.History[1].Output += "\nWarning FailedMount another failure" }},
		{"already-running", "inconclusive", func(q *request) {
			q.before.History[0].Output = strings.Replace(q.before.History[0].Output, "0/1 Pending", "1/1 Running", 1)
		}},
		{"fake-verdict", "inconclusive", func(q *request) { q.before.History[1].Output = "Normal Started" }},
		{"fixture-import", "inconclusive", func(q *request) { q.before.SourceMode = "fixture" }},
		{"error-after", "inconclusive", func(q *request) { q.after.History[2].Err = "cannot get logs" }},
		{"unknown-only", "inconclusive", func(q *request) { q.after.History[2].Output = "no mount-ok today" }},
		{"warning-after", "inconclusive", func(q *request) { q.after.History[1].Output += "\nWarning FailedMount timeout" }},
		{"empty-events", "inconclusive", func(q *request) { q.after.History[1].Output = "" }},
		{"restart", "inconclusive", func(q *request) {
			q.after.History[0].Output = strings.Replace(q.after.History[0].Output, "Running 0", "Running 1", 1)
		}},
		{"not-ready", "blocked", func(q *request) {
			q.after.History[0].Output = strings.Replace(q.after.History[0].Output, "1/1", "0/1", 1)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := replay(t)
			tc.change(&q)
			got := evaluate(q)
			if got.State != tc.want {
				t.Fatalf("want %s, got %+v", tc.want, got)
			}
		})
	}
}

func TestReview(t *testing.T) {
	t.Chdir("../..")
	q := replay(t)
	q.after = nil
	got := evaluate(q)
	if got.State != "review" || len(got.Patch) != 7 ||
		got.Patch[5] != (operation{"test", "/spec/volumes/0/configMap/name", "app-config"}) ||
		got.Patch[6] != (operation{"replace", "/spec/volumes/0/configMap/name", "app-config-v1"}) {
		t.Fatalf("bad review patch %+v", got)
	}
	q.baseline = q.current
	got = evaluate(q)
	if got.State != "review" || len(got.Patch) != 0 {
		t.Fatal("same reference should trigger config check only")
	}
}

func TestInputs(t *testing.T) {
	t.Chdir("../..")
	q := replay(t)
	tmp := t.TempDir()
	save := func(name string, v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		name = filepath.Join(tmp, name)
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
		return name
	}
	args := []string{"-current", save("cur", q.current), "-baseline", save("base", q.baseline), "-before", save("before", q.before), "-after", save("after", q.after), "-confirm-uid", q.confirmUID, "-marker", q.marker}
	parsed, err := parse(args)
	if err != nil {
		t.Fatal(err)
	}
	if got := evaluate(parsed); got.State != "startup_observed" {
		t.Fatalf("unexpected %+v", got)
	}
	for _, args := range [][]string{nil, {"-demo", "-before", "x"}, args[:8], append(args[:len(args)-1], " "), {"-before", "x", "-current", "x", "-baseline", "x"}} {
		if _, err := parse(args); err == nil {
			t.Fatalf("accepted invalid arguments: %v", args)
		}
	}
}
