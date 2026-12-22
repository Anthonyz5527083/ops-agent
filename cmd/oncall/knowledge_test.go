package main

import (
	"encoding/json"
	"github.com/Anthonyz5527083/ops-agent/internal/knowledge"
	"github.com/Anthonyz5527083/ops-agent/internal/why"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"strings"
	"testing"
	"time"
)

func TestKnowledgeArchiveAndLookup(t *testing.T) {
	d, f, c := pending(t)
	d.cycle()
	if c.Action != labAction {
		t.Fatal("missing executed action")
	}
	if n := len(d.Book.library().Entries); n != 0 {
		t.Fatal("execution is not recovery")
	}
	c.Verified = 2
	c.Action = "" // simulate v0.1 book
	c.Signature = ""
	d.change(c, "RECOVERED", "同一 UID 两次 Ready 且应用输出 mount-ok")
	c.ResolvedAt, c.Proof = time.Time{}, ""
	d.Now = d.Now.Add(10 * time.Minute)
	next := d.record("pod/other/FailedMount", "FailedMount", c.Target, c.Node, "other", "details", "advice", 13)
	next.Plan = "PRIVATE"
	next.Signature = "config-key:mode@demo-settings"
	f.notes.Data = map[string]string{c.ID: "核对发布清单", next.ID: "should not be used"}
	if !d.readNotes(t.Context()) || c.Note != "核对发布清单" || next.Note != "" {
		t.Fatal("note attribution")
	}
	if err := d.save(); err != nil {
		t.Fatal(err)
	}
	restored := Desk{Path: d.Path, Now: d.Now}
	if e := restored.load(lab); e != nil {
		t.Fatal(e)
	}
	raw, e := restored.knowledgeJSON()
	var lib knowledge.Library
	if e != nil || json.Unmarshal(raw, &lib) != nil || len(lib.Entries) != 1 || len(lib.Matches[next.ID]) != 1 {
		t.Fatal("missing lookup after restart")
	}
	got := lib.Entries[0]
	if got.Action != labAction || got.Note != c.Note || got.Signature != next.Signature || strings.Contains(string(raw), "PRIVATE") || strings.Contains(string(raw), "TargetUID") {
		t.Fatal("bad projection")
	}
	next.Signature = "config-key:other"
	if len(d.Book.library().Matches) != 0 {
		t.Fatal("different key matched")
	}
	f.notes.Data[c.ID] = "bad\nrecord"
	if d.readNotes(t.Context()) || c.Note != "核对发布清单" {
		t.Fatal("invalid annotation accepted")
	}
	f.notes.Data[c.ID] = "-"
	d.readNotes(t.Context())
	if c.Note != "" {
		t.Fatal("note not withdrawn")
	}
}

func TestHistoricalWarningAndSharedDiagnosis(t *testing.T) {
	d, f := fixture(t)
	f.pod.Status = v1.PodStatus{Phase: v1.PodRunning, Conditions: []v1.PodCondition{{Type: v1.PodReady, Status: v1.ConditionTrue}}}
	for range 3 {
		d.cycle()
	}
	if len(d.Cases) != 0 {
		t.Fatal("historical warning opened incident")
	}
	f.pod.Status.Conditions[0].Status = v1.ConditionFalse
	f.pod.Status.ContainerStatuses = []v1.ContainerStatus{{Name: "app", State: v1.ContainerState{Waiting: &v1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}, LastTerminationState: v1.ContainerState{Terminated: &v1.ContainerStateTerminated{ExitCode: 137, Reason: "OOMKilled"}}}}
	f.warnings[0].Reason = "BackOff"
	f.warnings[0].Count++
	d.cycle()
	r := why.Explain(&f.pod, f.warnings, false, false)
	if len(d.Cases) != 1 || r.Kind != "OOMKilled" || d.Cases[0].Kind != r.Kind {
		t.Fatal("inconsistent or duplicate diagnosis")
	}
	f.pod.Status.Conditions[0].Status = v1.ConditionTrue
	d.cycle()
	d.cycle()
	lib := d.Book.library()
	if lib.Match(knowledge.Query{Kind: r.Kind, Source: "pod", Target: r.Pod, At: d.Now.Add(time.Second)}).Total != 1 {
		t.Fatal("lost recovery")
	}
}
func TestMountUsesNewestEvent(t *testing.T) {
	d, f := fixture(t)
	second := f.warnings[0]
	second.UID = "unrelated"
	second.LastTimestamp = meta.NewTime(time.Now())
	second.Message = "cannot attach volume"
	f.warnings = []v1.Event{second, f.warnings[0]}
	d.cycle()
	if len(d.Cases) != 1 || d.Cases[0].Plan != "" || d.Cases[0].Signature != "" {
		t.Fatal("stale configuration evidence")
	}
}
func TestRecoveryWithoutConfirmedAction(t *testing.T) {
	d, _ := fixture(t)
	c := d.record("sensor/temp/x/inlet_c/true", "inlet_c", "probe", "x", "", "warm", "check fan", 1)
	d.change(c, "RECOVERED", "normal")
	if _, ok := entry(c); ok {
		t.Fatal("missing verification")
	}
	c.Verified = 2
	c.History = nil // new evidence does not depend on timeline text
	item, ok := entry(c)
	if !ok || item.Action != "" || item.Source != "simulated" {
		t.Fatal("invented action or wrong source")
	}
	d.change(c, "GONE", "removed")
	if _, ok := entry(c); ok {
		t.Fatal("disappearance is not recovery")
	}
}
func TestSuccessClosesJobWithoutCreatingARecovery(t *testing.T) {
	d, f := fixture(t)
	f.pod.Spec.NodeName = ""
	f.warnings[0].Reason = "FailedScheduling"
	d.cycle()
	if len(d.Cases) != 1 {
		t.Fatal("expected scheduling case")
	}
	c := d.Cases[0]
	f.pod.Status.Phase = v1.PodSucceeded
	d.cycle()
	d.cycle()
	if c.State != "COMPLETED" || d.active(c.Key) != nil || len(d.Book.library().Entries) != 0 || c.Verified != 0 {
		t.Fatal("completed job is active or considered recovered")
	}
}
func TestCurrentConfigErrorAfterOldOOM(t *testing.T) {
	d, f := fixture(t)
	f.warnings = nil
	f.pod.Status.ContainerStatuses = []v1.ContainerStatus{{Name: "app", State: v1.ContainerState{Waiting: &v1.ContainerStateWaiting{Reason: "CreateContainerConfigError"}}, LastTerminationState: v1.ContainerState{Terminated: &v1.ContainerStateTerminated{ExitCode: 137, Reason: "OOMKilled"}}}}
	d.cycle()
	if len(d.Cases) != 1 || d.Cases[0].Kind != "CreateContainerConfigError" || d.Cases[0].Next != advice("CreateContainerConfigError") {
		t.Fatal("old OOM obscured config error")
	}
}
