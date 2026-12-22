package main

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
	v1 "k8s.io/api/core/v1"
)

type operation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value string `json:"value"`
}

type report struct {
	Demo           bool        `json:"demo"`
	Scope          string      `json:"scope"`
	State          string      `json:"state"`
	Next           string      `json:"next"`
	Target         string      `json:"target,omitempty"`
	BeforeUID      string      `json:"before_uid,omitempty"`
	AfterUID       string      `json:"after_uid,omitempty"`
	Volume         string      `json:"volume,omitempty"`
	Referenced     string      `json:"referenced,omitempty"`
	Baseline       string      `json:"baseline,omitempty"`
	Evidence       []string    `json:"evidence,omitempty"`
	Recommendation string      `json:"recommendation,omitempty"`
	Patch          []operation `json:"review_only_local_json_patch,omitempty"`
}

func (r report) finish(state, next string) report {
	r.State, r.Next = state, next
	return r
}

var (
	status      = regexp.MustCompile(`^([a-z0-9.-]+) ([01])/1 ([A-Za-z]+) ([0-9]+) ([a-zA-Z0-9-]{1,128})$`)
	failedMount = regexp.MustCompile(`^Warning FailedMount MountVolume\.SetUp failed for volume "([a-z0-9-]+)" *: *configmap "([a-z0-9.-]+)" not found$`)
	waiting     = regexp.MustCompile(`(?m)^Reason: (ContainerCreating|PodInitializing)$`)
	warning     = regexp.MustCompile(`(?m)^Warning[ \t]`)
)

type sample struct {
	uid, ready, phase, restarts string
	events, logs                string
	verdict                     agent.Step
}

// Bind every observation to the same namespace and name. Re-evaluate history
// with the local rules instead of accepting the original answer as evidence.
func inspect(s *agent.Session, p *v1.Pod, demo bool) (sample, bool) {
	var out sample
	if s == nil || s.Exhausted || !s.Diagnosis.Valid() || len(s.History) != 3 || s.ID == "" {
		return out, false
	}
	if demo {
		if s.SourceMode != "fixture" {
			return out, false
		}
	} else if s.SourceMode != "client-go" || s.CreatedAt.IsZero() || s.UpdatedAt.Before(s.CreatedAt) {
		return out, false
	}
	for i, name := range []string{"get_pod_status", "get_events", "read_log"} {
		o := s.History[i]
		if o.Tool != name || (i != 2 && o.Err != "") {
			return out, false
		}
		if !demo && (o.Args["namespace"] != p.Namespace || o.Args["pod"] != p.Name || o.Args["container"] != "") {
			return out, false
		}
	}
	rows := agent.VisibleLines(s.History[0])
	if len(rows) < 3 || rows[0] != "NAME READY STATUS RESTARTS UID" || len(p.Spec.Containers) != 1 {
		return out, false
	}
	// client-go emits init containers first, then the application container.
	// Check the observed application name instead of trusting the plan alone.
	app := ""
	for _, line := range rows[2:] {
		if strings.HasPrefix(line, "Container: ") {
			app = strings.TrimPrefix(line, "Container: ")
		}
	}
	if app == "" || app != p.Spec.Containers[0].Name {
		return out, false
	}
	m := status.FindStringSubmatch(rows[1])
	if m == nil || m[1] != p.Name {
		return out, false
	}
	out.ready, out.phase, out.restarts, out.uid = m[2], m[3], m[4], m[5]
	out.events = strings.ReplaceAll(s.History[1].Output, "\r\n", "\n")
	if s.History[2].Err == "" {
		out.logs = strings.ReplaceAll(s.History[2].Output, "\r\n", "\n")
	}
	step, err := (agent.RulesPlanner{}).Plan(context.Background(), agent.PlanInput{History: s.History})
	if err != nil || step.Diagnosis != s.Diagnosis {
		return out, false
	}
	out.verdict = step
	return out, true
}

// Only compare a required, direct ConfigMap volume of a single-container Pod.
// Deliberately avoid guessing names from similarity or suggesting live mutations.
func ref(p *v1.Pod, name string) (int, *v1.ConfigMapVolumeSource, *v1.VolumeMount) {
	if p.APIVersion != "v1" || p.Kind != "Pod" || p.UID != "" || len(p.OwnerReferences) > 0 || len(p.Spec.Containers) != 1 {
		return -1, nil, nil
	}
	var mount *v1.VolumeMount
	for i, m := range p.Spec.Containers[0].VolumeMounts {
		if m.Name != name {
			continue
		}
		if mount != nil || m.MountPath == "" {
			return -1, nil, nil
		}
		mount = &p.Spec.Containers[0].VolumeMounts[i]
	}
	idx := -1
	for i, v := range p.Spec.Volumes {
		if v.Name != name {
			continue
		}
		if idx >= 0 || v.ConfigMap == nil || (v.ConfigMap.Optional != nil && *v.ConfigMap.Optional) || source.ValidateTarget(p.Namespace, v.ConfigMap.Name) != nil {
			return -1, nil, nil
		}
		idx = i
	}
	if idx < 0 || mount == nil {
		return -1, nil, nil
	}
	return idx, p.Spec.Volumes[idx].ConfigMap, mount
}

func evaluate(q request) report {
	r := report{Demo: q.demo, Scope: "只复核快照中的单个 Pod 启动信号，未执行变更，未验证业务可用性。"}
	if q.demo {
		r.Scope += " K3s 归档回放，清单、复核确认和部分反例为模拟输入。"
	}
	cur, base := &q.current, &q.baseline
	if source.ValidateTarget(cur.Namespace, cur.Name) != nil || cur.Name != base.Name || cur.Namespace != base.Namespace {
		return r.finish("inconclusive", "请提供同一命名空间、同一 Pod 的故障清单和已知可用版本。")
	}
	r.Target = cur.Namespace + "/" + cur.Name
	before, ok := inspect(q.before, cur, q.demo)
	if !ok || before.phase != "Pending" || before.ready != "0" || before.verdict.Diagnosis != agent.ConfigMissing || len(before.verdict.Evidence) != 1 || !waiting.MatchString(strings.ReplaceAll(q.before.History[0].Output, "\r\n", "\n")) {
		return r.finish("inconclusive", "无法确认单一挂载故障。请核对 Pod、等待原因和三次工具取证记录。")
	}
	r.BeforeUID = before.uid
	e := before.verdict.Evidence[0]
	match := failedMount.FindStringSubmatch(e.Quote)
	if match == nil || e.Observation != 2 || len(warning.FindAllString(before.events, -1)) != 1 {
		return r.finish("inconclusive", "请人工核对挂载事件。有多条告警或事件格式不受支持。")
	}
	r.Volume, r.Referenced = match[1], match[2]
	r.Evidence = []string{"before [1:2 get_pod_status] 0/1 Pending", fmt.Sprintf("before [2:%d get_events] %s", e.Line, e.Quote)}
	i, now, cm := ref(cur, r.Volume)
	_, last, bm := ref(base, r.Volume)
	if i < 0 || last == nil || now.Name != r.Referenced || !reflect.DeepEqual(cm, bm) || !reflect.DeepEqual(now.Items, last.Items) || cur.Spec.Containers[0].Name != base.Spec.Containers[0].Name {
		return r.finish("inconclusive", "请检查两份本地 Pod 清单的卷名、必选项、容器、挂载路径和键映射。观测与清单未对齐。")
	}
	r.Baseline = last.Name
	if now.Name == last.Name {
		r.Recommendation = "两个版本引用相同。请配置负责人核对同命名空间对象、键及发布顺序，按批准的配置源恢复缺失对象。"
	} else {
		path := fmt.Sprintf("/spec/volumes/%d", i)
		r.Recommendation = "引用名发生变化。请核对旧配置的存在性和兼容性。若误改，评审下列本地清单补丁。若有意改名，先补齐新配置。"
		r.Patch = []operation{
			{"test", "/apiVersion", "v1"}, {"test", "/kind", "Pod"},
			{"test", "/metadata/namespace", cur.Namespace}, {"test", "/metadata/name", cur.Name},
			{"test", path + "/name", r.Volume}, {"test", path + "/configMap/name", now.Name},
			{"replace", path + "/configMap/name", last.Name},
		}
	}
	if q.after == nil {
		return r.finish("review", "请通过已有发布流程评审变更，再录制一次会话复核启动。")
	}
	after, ok := inspect(q.after, cur, q.demo)
	if !ok || q.after.ID == q.before.ID || (!q.demo && (!q.after.CreatedAt.After(q.before.UpdatedAt) || q.after.UpdatedAt.Sub(q.before.CreatedAt) > 30*time.Minute)) {
		return r.finish("inconclusive", "复核会话的目标、时间或来源不一致。请在同次事故 30 分钟内按顺序重新采集。")
	}
	r.AfterUID = after.uid
	if (before.uid != after.uid || q.confirmUID != "") && q.confirmUID != after.uid {
		return r.finish("confirm_replacement", "请从发布记录确认新 UID 属于同一工作负载，再传入 -confirm-uid。")
	}
	r.Evidence = append(r.Evidence, fmt.Sprintf("after [1:2 get_pod_status] %s/1 %s · restarts %s", after.ready, after.phase, after.restarts))
	if after.phase != "Running" || after.ready != "1" {
		return r.finish("blocked", "复核时容器仍未就绪，请保留事故并排查最新事件。")
	}
	if after.restarts != "0" || after.verdict.Diagnosis != agent.Unknown || len(after.verdict.Evidence) != 0 || warning.MatchString(after.events) || strings.TrimSpace(after.events) == "" {
		return r.finish("inconclusive", "复核出现重启、告警、已知故障或事件缺失，需继续人工判断。")
	}
	for j, line := range strings.Split(after.logs, "\n") {
		if line == q.marker && strings.TrimSpace(line) != "" {
			r.Evidence = append(r.Evidence, fmt.Sprintf("after [3:%d read_log] 指定挂载成功标记整行匹配", j+1))
			return r.finish("startup_observed", "容器已启动，日志出现挂载成功标记。请继续复核业务探针和错误率。")
		}
	}
	return r.finish("inconclusive", "缺少指定挂载成功标记。仅凭 Running 或 unknown 无法确认启动结果。")
}
