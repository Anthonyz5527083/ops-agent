// Package why explains a single Pod without replaying untrusted log or event text.
package why

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/knowledge"
	v1 "k8s.io/api/core/v1"
)

type Report struct {
	Namespace, Pod, Node, Phase string
	Ready                       bool
	Restarts                    int32
	Kind, Summary, Next         string
	Signature                   string `json:",omitempty"`
	Evidence                    []string
	Partial                     bool
	History                     *knowledge.Result `json:",omitempty"`
}

var missingKey = regexp.MustCompile(`configmap references non-existent config key: ([A-Za-z0-9._-]{1,253})$`)

func Signature(kind, message string) string {
	if kind == "FailedMount" {
		if m := missingKey.FindStringSubmatch(message); len(m) > 1 {
			return "config-key:" + m[1]
		}
	}
	return ""
}

// MountKey only identifies a fix when a required key maps to one ConfigMap.
func MountKey(p *v1.Pod, message string) string {
	sig := Signature("FailedMount", message)
	if sig == "" {
		return ""
	}
	var name string
	for _, v := range p.Spec.Volumes {
		if m := v.ConfigMap; m != nil && (m.Optional == nil || !*m.Optional) {
			for _, item := range m.Items {
				if "config-key:"+item.Key == sig {
					if name != "" && name != m.Name {
						return ""
					}
					name = m.Name
				}
			}
		}
	}
	if name == "" {
		return ""
	}
	return sig + "@" + name
}

// CurrentWarning rejects signals from an earlier container or Pod lifecycle.
func CurrentWarning(p *v1.Pod, e *v1.Event) bool {
	if p.DeletionTimestamp != nil || ready(p) || p.Status.Phase == v1.PodSucceeded {
		return false
	}
	when := observed(e)
	if when.Before(p.CreationTimestamp.Time) {
		return false
	}
	switch e.Reason {
	case "FailedScheduling":
		return p.Status.Phase == v1.PodPending && p.Spec.NodeName == ""
	case "FailedMount":
		return p.Status.Phase == v1.PodPending
	case "Unhealthy":
		if p.Status.Phase != v1.PodRunning {
			return false
		}
		for _, s := range p.Status.ContainerStatuses {
			if s.State.Running != nil && when.Before(s.State.Running.StartedAt.Time) {
				return false
			}
		}
		for _, c := range p.Status.Conditions {
			if c.Type == v1.PodReady && when.Before(c.LastTransitionTime.Time) {
				return false
			}
		}
	}
	return true
}

func Newer(a, b *v1.Event) bool {
	x, y := observed(a), observed(b)
	if x.Equal(y) {
		return a.UID > b.UID
	}
	return x.After(y)
}
func observed(e *v1.Event) time.Time {
	if e.Series != nil && !e.Series.LastObservedTime.IsZero() {
		return e.Series.LastObservedTime.Time
	}
	if !e.LastTimestamp.IsZero() {
		return e.LastTimestamp.Time
	}
	if !e.EventTime.IsZero() {
		return e.EventTime.Time
	}
	return e.CreationTimestamp.Time
}
func ready(p *v1.Pod) bool {
	if p.DeletionTimestamp != nil || p.Status.Phase != v1.PodRunning {
		return false
	}
	for _, c := range p.Status.Conditions {
		if c.Type == v1.PodReady {
			return c.Status == v1.ConditionTrue
		}
	}
	return false
}

type explanation struct{ en, zh, nextEn, nextZh string }

var reasons = map[string]explanation{
	"Ready":                      {"Pod is currently Ready.", "Pod 当前已就绪。", "Confirm request success and latency before closing the incident.", "关单前请独立核对请求成功率与延迟。"},
	"Completed":                  {"Pod completed successfully.", "Pod 已正常完成。", "Check the job result if more work was expected.", "如仍有未完成任务，检查 Job 结果。"},
	"Terminating":                {"Pod is being deleted.", "Pod 正在终止。", "Inspect the owning workload and replacement Pod.", "核对控制器和替代实例。"},
	"FailedMount":                {"A required volume could not be mounted.", "卷挂载失败。", "Check the named volume, its source and required keys in this namespace.", "核对卷、来源对象与同命名空间下的必选配置键。"},
	"ImagePullBackOff":           {"The image pull failed and Kubernetes is backing off.", "镜像拉取失败，正在退避重试。", "Check image name, tag, registry access and pull credentials.", "核对镜像名、标签、仓库访问和拉取凭据。"},
	"FailedScheduling":           {"The scheduler could not place the Pod.", "调度器暂时无法放置这个 Pod。", "Compare requests with capacity, taints and affinity constraints.", "核对资源请求、节点容量、污点和亲和性。"},
	"CrashLoopBackOff":           {"The container is repeatedly exiting.", "容器反复退出。", "Check the previous container logs, probes and recent changes.", "检查上一轮容器日志、探针和发布变更。"},
	"OOMKilled":                  {"Kubernetes recorded an out-of-memory termination.", "Kubernetes 记录了内存不足导致的终止。", "Compare memory usage with limits and node pressure before changing resources.", "调整资源前先对照容器内存曲线、上限和节点压力。"},
	"CreateContainerConfigError": {"The container configuration is invalid or missing.", "容器配置无效或缺失。", "Verify referenced ConfigMaps, Secrets and required keys.", "核对引用的 ConfigMap、Secret 和必选键。"},
	"Unhealthy":                  {"A container probe failed.", "容器探针失败。", "Check the probe path, timeouts and upstream dependencies.", "核对探针地址、超时和上游依赖。"},
	"Evicted":                    {"Kubernetes evicted this Pod.", "实例已被驱逐。", "Inspect node memory and disk pressure.", "检查节点内存和磁盘压力。"},
	"Unknown":                    {"Insufficient evidence for a specific cause.", "证据不足，暂不能确定原因。", "Check the latest Pod conditions, events and previous container logs.", "检查最新 Pod 状态、事件与前一次容器日志。"},
	"Exit137":                    {"Exit 137 alone does not prove an OOM kill.", "仅凭退出码 137 不能判定 OOM。", "Check termination reason, node pressure and termination deadlines.", "核对终止原因、节点压力和终止超时。"},
}

func Explain(p *v1.Pod, events []v1.Event, partial, zh bool) Report {
	r := Report{Namespace: p.Namespace, Pod: p.Name, Node: p.Spec.NodeName, Phase: string(p.Status.Phase), Ready: ready(p), Partial: partial}
	add := func(s string, args ...any) { r.Evidence = append(r.Evidence, fmt.Sprintf(s, args...)) }
	add("phase=%s ready=%t", p.Status.Phase, r.Ready)
	var warnings []*v1.Event
	for i := range events {
		e := &events[i]
		ref := e.InvolvedObject
		if p.UID != "" && e.Type == "Warning" && e.Namespace == p.Namespace && ref.Kind == "Pod" && ref.Namespace == p.Namespace && ref.Name == p.Name && ref.UID == p.UID {
			warnings = append(warnings, e)
		}
	}
	sort.SliceStable(warnings, func(i, j int) bool { return Newer(warnings[i], warnings[j]) })
	kind := "Unknown"
	if p.DeletionTimestamp != nil {
		kind = "Terminating"
	} else if p.Status.Phase == v1.PodSucceeded {
		kind = "Completed"
	} else if r.Ready {
		kind = "Ready"
	} else if p.Status.Reason == "Evicted" {
		kind = "Evicted"
	}
	terminal := kind != "Unknown"
	for _, group := range [][]v1.ContainerStatus{p.Status.InitContainerStatuses, p.Status.ContainerStatuses} {
		for _, s := range group {
			r.Restarts += s.RestartCount
			if terminal || s.Ready {
				continue
			}
			w := s.State.Waiting
			candidate := ""
			if w != nil {
				switch w.Reason {
				case "ErrImagePull", "ImagePullBackOff":
					candidate = "ImagePullBackOff"
				case "CrashLoopBackOff", "CreateContainerConfigError":
					candidate = w.Reason
				}
				if candidate != "" || w.Reason == "ContainerCreating" || w.Reason == "PodInitializing" {
					add("%s waiting=%s", s.Name, w.Reason)
				}
			}
			term := s.State.Terminated
			if term == nil && candidate == "CrashLoopBackOff" {
				term = s.LastTerminationState.Terminated
			}
			if term != nil {
				add("%s exit=%d", s.Name, term.ExitCode)
				if term.Reason == "OOMKilled" {
					candidate = "OOMKilled"
					add("%s reason=OOMKilled", s.Name)
				} else if term.ExitCode == 137 {
					candidate = "Exit137"
				}
			}
			if candidate != "" && kind == "Unknown" {
				kind = candidate
			}
		}
	}
	if len(warnings) > 0 && terminal {
		add("historical warnings=%d (ignored)", len(warnings))
	}
	if !terminal && kind == "Unknown" && !partial {
		for _, e := range warnings {
			if CurrentWarning(p, e) && (e.Reason == "FailedMount" || e.Reason == "FailedScheduling" || e.Reason == "Unhealthy") {
				kind = e.Reason
				count := max(int32(1), e.Count)
				if e.Series != nil {
					count = max(count, e.Series.Count)
				}
				add("Warning %s × %d", e.Reason, count)
				if sig := Signature(kind, e.Message); sig != "" {
					r.Signature = MountKey(p, e.Message)
					key := strings.TrimPrefix(sig, "config-key:")
					add("missing ConfigMap key=%s", key)
					for _, v := range p.Spec.Volumes {
						if m := v.ConfigMap; m != nil && (m.Optional == nil || !*m.Optional) {
							for _, it := range m.Items {
								if it.Key == key {
									add("volume=%s configMap=%s key=%s", v.Name, m.Name, key)
								}
							}
						}
					}
				}
				break
			}
		}
	}
	r.Kind = kind
	desc := reasons[kind]
	r.Summary, r.Next = desc.en, desc.nextEn
	if zh {
		r.Summary, r.Next = desc.zh, desc.nextZh
	}
	if partial {
		add("events unavailable (partial evidence)")
	}
	return r
}
