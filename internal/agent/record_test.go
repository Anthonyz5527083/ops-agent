package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRecordLearnedWritesEvidenceAndMeta(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "learned")
	sess := NewSession("rec-oom", "batch-worker OOMKilled", "oom")
	sess.SourceMode = "fixture"
	sess.FinalCause = "OOMKilled"
	sess.FinalAnswer = "limit 512Mi"
	sess.Commands = []string{"kubectl top pod batch-worker-0"}
	sess.ToolsCalled = []string{"get_pod_status", "get_events", "read_log", "get_metrics", "grep_error"}
	sess.History = []Observation{
		{Tool: "get_pod_status", Output: "Last State: OOMKilled"},
		{Tool: "get_events", Output: "Memory cgroup out of memory"},
		{Tool: "read_log", Output: "old log"},
		{Tool: "read_log", Err: "missing.log not found"},
		{Tool: "read_log", Output: "heap grew"},
		{Tool: "get_metrics", Output: "511Mi / 512Mi"},
		{Tool: "grep_error", Output: "matched: OOMKilled"},
	}

	out, err := RecordLearned(dir, sess)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(out) != dir {
		t.Fatalf("wrote to %s, want under %s", out, dir)
	}
	if !strings.HasSuffix(filepath.Base(out), "-oom") {
		t.Fatalf("dir name %s should end with -oom", filepath.Base(out))
	}

	want := map[string]string{
		"pod_status.txt": "Last State: OOMKilled",
		"events.txt":     "Memory cgroup out of memory",
		"app.log":        "heap grew",
		"metrics.txt":    "511Mi / 512Mi",
	}
	for name, body := range want {
		if got := readFile(t, filepath.Join(out, name)); got != body {
			t.Fatalf("%s=%q want %q", name, got, body)
		}
	}

	var meta LearnedMeta
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(out, "meta.json"))), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.ID != filepath.Base(out) || meta.CaseID != "oom" || meta.SourceMode != "fixture" {
		t.Fatalf("meta=%+v", meta)
	}
	if meta.Cause != "OOMKilled" || meta.SessionID != "rec-oom" || meta.UserInput != "batch-worker OOMKilled" {
		t.Fatalf("meta=%+v", meta)
	}
	if len(meta.Tools) != 5 || len(meta.Commands) != 1 {
		t.Fatalf("meta tools=%v commands=%v", meta.Tools, meta.Commands)
	}
	if len(meta.Files) != 4 {
		t.Fatalf("meta files=%v", meta.Files)
	}
	if _, ok := meta.Files["grep_error"]; ok {
		t.Fatal("grep_error has no evidence file")
	}
}

func TestRecordLearnedRejectsBadInput(t *testing.T) {
	sess := NewSession("x", "y", "oom")
	if _, err := RecordLearned("", sess); err == nil {
		t.Fatal("empty dir should fail")
	}
	if _, err := RecordLearned(t.TempDir(), nil); err == nil {
		t.Fatal("nil session should fail")
	}
	nested := filepath.Join(t.TempDir(), "testdata", "fixtures", "learned")
	if _, err := RecordLearned(nested, sess); err == nil {
		t.Fatal("nested testdata/fixtures should be refused")
	}
	if _, err := os.Stat(nested); err == nil {
		t.Fatal("refused path should not be created")
	}
}

func TestSlugFrom(t *testing.T) {
	cases := []struct {
		caseID string
		input  string
		want   string
	}{
		{"oom", "ignored", "oom"},
		{"", "Payment API: CrashLoopBackOff!", "payment-api-crashloopbackoff"},
		{"", "", "case"},
		{"", "内存不足", "case"},
		{"", strings.Repeat("a", 60), strings.Repeat("a", 40)},
	}
	for _, c := range cases {
		sess := NewSession("s", c.input, c.caseID)
		if got := slugFrom(sess); got != c.want {
			t.Fatalf("slugFrom(%q,%q)=%q want %q", c.caseID, c.input, got, c.want)
		}
	}
}

func TestLoopRecordDirSavesLearnedCase(t *testing.T) {
	reg := tools.RegistryFromFixtures(fixtures.Root{Dir: fixtureRootForTest(t)})
	learned := filepath.Join(t.TempDir(), "learned")
	loop := &Loop{
		Planner:   StubPlanner{},
		Tools:     reg,
		Store:     NewStore(t.TempDir()),
		MaxSteps:  8,
		LockCase:  true,
		RecordDir: learned,
	}
	sess := NewSession("loop-rec", "batch-worker OOMKilled exit 137", "oom")
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	if res.LearnedPath == "" || sess.LearnedPath != res.LearnedPath {
		t.Fatalf("learned path=%q session=%q", res.LearnedPath, sess.LearnedPath)
	}
	for _, name := range []string{"meta.json", "pod_status.txt", "events.txt"} {
		if _, err := os.Stat(filepath.Join(res.LearnedPath, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
	}
}

func TestLoopWithoutRecordDirWritesNothing(t *testing.T) {
	reg := tools.RegistryFromFixtures(fixtures.Root{Dir: fixtureRootForTest(t)})
	loop := &Loop{
		Planner:  StubPlanner{},
		Tools:    reg,
		Store:    NewStore(t.TempDir()),
		MaxSteps: 8,
		LockCase: true,
	}
	sess := NewSession("loop-norec", "batch-worker OOMKilled exit 137", "oom")
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	if res.LearnedPath != "" {
		t.Fatalf("learned path=%q, want empty", res.LearnedPath)
	}
}

func TestLoopRecordFailureDoesNotBreakAnswer(t *testing.T) {
	reg := tools.RegistryFromFixtures(fixtures.Root{Dir: fixtureRootForTest(t)})
	loop := &Loop{
		Planner:   StubPlanner{},
		Tools:     reg,
		Store:     NewStore(t.TempDir()),
		MaxSteps:  8,
		LockCase:  true,
		RecordDir: filepath.Join(t.TempDir(), "testdata", "fixtures"),
	}
	sess := NewSession("loop-recfail", "batch-worker OOMKilled exit 137", "oom")
	res, err := loop.Run(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	if res.LearnedPath != "" || res.Cause == "" {
		t.Fatalf("learned=%q cause=%q", res.LearnedPath, res.Cause)
	}
	found := false
	for _, line := range res.Trace {
		if strings.HasPrefix(line, "record learned:") {
			found = true
		}
	}
	if !found {
		t.Fatalf("trace should mention record failure: %v", res.Trace)
	}
}

func fixtureRootForTest(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "testdata", "fixtures")
}

func TestRecordingsDoNotShareEvidence(t *testing.T) {
	root := t.TempDir()
	sess := NewSession("first", "incident", "oom")
	sess.History = []Observation{{Tool: "read_log", Output: "first run"}}
	a, err := RecordLearned(root, sess)
	if err != nil {
		t.Fatal(err)
	}
	sess.History[0].Output = "second run"
	b, err := RecordLearned(root, sess)
	if err != nil {
		t.Fatal(err)
	}
	if a == b || readFile(t, filepath.Join(a, "app.log")) != "first run" {
		t.Fatal("recording overwritten")
	}
}
