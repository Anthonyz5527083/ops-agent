package why

import (
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"strings"
	"testing"
	"time"
)

func TestStatusAndWarnings(t *testing.T) {
	for _, tt := range []struct{ reason, want string }{{"ErrImagePull", "ImagePullBackOff"}, {"CreateContainerConfigError", "CreateContainerConfigError"}, {"PodInitializing", "Unknown"}} {
		p := &v1.Pod{Status: v1.PodStatus{Phase: v1.PodPending, InitContainerStatuses: []v1.ContainerStatus{{Name: "init", State: v1.ContainerState{Waiting: &v1.ContainerStateWaiting{Reason: tt.reason}}}}}}
		if r := Explain(p, nil, false, false); r.Kind != tt.want {
			t.Fatal(r.Kind)
		}
	}
	p := &v1.Pod{ObjectMeta: meta.ObjectMeta{Namespace: "ns", UID: "one", Name: "test"}, Status: v1.PodStatus{Phase: v1.PodPending}}
	event := v1.Event{ObjectMeta: meta.ObjectMeta{Namespace: "ns"}, InvolvedObject: v1.ObjectReference{Namespace: "ns", UID: "one", Kind: "Pod", Name: "test"}, Reason: "FailedScheduling", Type: "Warning"}
	if r := Explain(p, []v1.Event{event}, false, false); r.Kind != "FailedScheduling" {
		t.Fatal(r.Kind)
	}
	p.Spec.NodeName = "worker"
	if r := Explain(p, []v1.Event{event}, false, false); r.Kind != "Unknown" {
		t.Fatal("stale scheduling event")
	}
	p.Status.Phase = v1.PodRunning
	event.Reason = "Unhealthy"
	if r := Explain(p, []v1.Event{event}, false, false); r.Kind != "Unhealthy" {
		t.Fatal(r.Kind)
	}
	p.Status.ContainerStatuses = []v1.ContainerStatus{{State: v1.ContainerState{Running: &v1.ContainerStateRunning{StartedAt: meta.Now()}}}}
	event.LastTimestamp = meta.NewTime(time.Now().Add(-time.Hour))
	if r := Explain(p, []v1.Event{event}, false, false); r.Kind != "Unknown" {
		t.Fatal("probe predates running container")
	}
	p.Status.Phase = v1.PodSucceeded
	if r := Explain(p, []v1.Event{event}, false, false); r.Kind != "Completed" {
		t.Fatal(r.Kind)
	}
}
func TestSignalsAndCounterexample(t *testing.T) {
	r, _ := Example("mount", true)
	if r.Signature != "config-key:mode@checkout-settings" || !strings.Contains(strings.Join(r.Evidence, " "), "checkout-settings") {
		t.Fatal(r)
	}
	a, _ := Example("oom", false)
	b, _ := Example("exit137", false)
	if a.Kind != "OOMKilled" || b.Kind != "Exit137" || a.Restarts != 8 || b.Restarts != 8 {
		t.Fatal("unreliable exit code diagnosis")
	}
}
