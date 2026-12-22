package why

import (
	"fmt"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Example uses the same classifier as a live read, with no kubeconfig access.
func Example(name string, zh bool) (Report, error) {
	p := &v1.Pod{ObjectMeta: meta.ObjectMeta{Namespace: "sandbox", UID: "fixture", Name: "checkout-7d9c"}, Spec: v1.PodSpec{NodeName: "worker-02"}, Status: v1.PodStatus{Phase: v1.PodRunning}}
	var events []v1.Event
	s := v1.ContainerStatus{Name: "app"}
	switch name {
	case "mount":
		p.Status.Phase = v1.PodPending
		s.State.Waiting = &v1.ContainerStateWaiting{Reason: "ContainerCreating"}
		p.Spec.Volumes = []v1.Volume{{Name: "cfg", VolumeSource: v1.VolumeSource{ConfigMap: &v1.ConfigMapVolumeSource{LocalObjectReference: v1.LocalObjectReference{Name: "checkout-settings"}, Items: []v1.KeyToPath{{Key: "mode", Path: "mode"}}}}}}
		events = []v1.Event{{ObjectMeta: meta.ObjectMeta{Namespace: p.Namespace}, InvolvedObject: v1.ObjectReference{Kind: "Pod", Namespace: p.Namespace, Name: p.Name, UID: p.UID}, Reason: "FailedMount", Type: "Warning", Count: 13, Message: "configmap references non-existent config key: mode"}}
	case "oom", "exit137":
		p.Name = "worker-58c4"
		s.RestartCount = 8
		s.State.Waiting = &v1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}
		reason := "Error"
		if name == "oom" {
			reason = "OOMKilled"
		}
		s.LastTerminationState.Terminated = &v1.ContainerStateTerminated{Reason: reason, ExitCode: 137}
	case "image":
		p.Name = "catalog-9f7a"
		p.Status.Phase = v1.PodPending
		s.State.Waiting = &v1.ContainerStateWaiting{Reason: "ImagePullBackOff"}
	default:
		return Report{}, fmt.Errorf("choose --demo mount, oom, exit137 or image")
	}
	p.Status.ContainerStatuses = []v1.ContainerStatus{s}
	return Explain(p, events, false, zh), nil
}
