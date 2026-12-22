package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
	"github.com/Anthonyz5527083/ops-agent/internal/why"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"strings"
	"time"
)

const lab = "opsdesk-lab-1223"
const modeError = "MountVolume.SetUp failed for volume \"cfg\" : configmap references non-existent config key: mode"
const fixHint = "仅限演示。核对配置后，为 demo-settings 新增 mode=safe。禁止覆盖现有值。"

func ready(p *v1.Pod) bool {
	if p.DeletionTimestamp != nil || p.Status.Phase != v1.PodRunning {
		return false
	}
	for _, v := range p.Status.Conditions {
		if v.Type == v1.PodReady {
			return v.Status == v1.ConditionTrue
		}
	}
	return false
}
func podIssue(p *v1.Pod) string {
	kind := why.Explain(p, nil, false, true).Kind
	switch kind {
	case "Ready", "Completed", "Terminating":
		return ""
	case "Unknown":
	default:
		return kind
	}
	if p.Status.Phase == v1.PodFailed {
		return "Failed"
	}
	return ""
}
func advice(r string) string {
	switch r {
	case "FailedMount", "CreateContainerConfigError":
		return "核对同命名空间中的配置对象、键、必选卷和挂载路径，再查看最新事件。"
	case "CrashLoopBackOff", "BackOff":
		return "对照上次退出码、前一实例日志、启动探针和最近版本，先确认退出原因。"
	case "ErrImagePull", "ImagePullBackOff":
		return "检查镜像名与标签、仓库连通性及拉取凭证授权。"
	case "FailedScheduling":
		return "核对资源请求、节点可分配量、亲和性与污点。"
	case "Unhealthy":
		return "核对探针地址、响应时间与上游依赖。"
	case "OOMKilled":
		return "对照容器内存上限和节点压力，先看内存曲线。"
	case "Exit137":
		return "仅凭退出码 137 不能判定 OOM。核对终止原因、节点压力和终止超时。"
	case "Evicted":
		return "核对节点磁盘、内存压力和驱逐记录。"
	}
	return "核对同 UID 的事件时间线、容器上次退出原因和本次发布差异，证据不足时人工排查。"
}

// PodStatus trims the final newline if the API has no container status yet.
func statusMatches(status string, p *v1.Pod) bool {
	_, body, ok := strings.Cut(status, "\n")
	row, _, _ := strings.Cut(body, "\n")
	fields := strings.Fields(row)
	return ok && len(fields) == 5 && fields[0] == p.Name && fields[4] == string(p.UID)
}

func (d *Desk) enrich(ctx context.Context, c *Case, p *v1.Pod) {
	if d.Reader == nil {
		return
	}
	l := agent.Loop{Planner: agent.RulesPlanner{}}
	t := agent.Target{Mode: source.ModeClientGo, Namespace: d.Namespace, Pod: p.Name, ClientGo: d.Reader}
	s, e := t.Prepare(&l, "", "")
	if e != nil {
		return
	}
	_, e = l.Run(ctx, s)
	if e != nil || len(s.History) < 3 || !statusMatches(s.History[0].Output, p) {
		return
	}
	// Store a bounded diagnosis and availability flags, not raw application text.
	logStatus := "不可用"
	if s.History[2].Err == "" {
		logStatus = "已读取"
	}
	// Older termination reasons from logs must not override current evidence.
	d.change(c, "OPEN", fmt.Sprintf("当前分类 %s · 按 UID 取证 · 应用日志%s，未落盘原文", c.Kind, logStatus))
}
func (d *Desk) resetCheck(c *Case) {
	if c.Verified != 0 {
		c.Verified = 0
		d.dirty = true
	}
}
func eventMark(v *v1.Event) string {
	return fmt.Sprintf("%s/%d/%d", v.UID, v.Count, seriesCount(v))
}
func seriesCount(v *v1.Event) int32 {
	if v.Series != nil {
		return v.Series.Count
	}
	return 0
}
func (d *Desk) pods(ctx context.Context) bool {
	ps, e := d.K.Pods(d.Namespace).List(ctx, meta.ListOptions{})
	if e != nil {
		return false
	}
	es, e := d.K.Events(d.Namespace).List(ctx, meta.ListOptions{FieldSelector: "type=Warning"})
	if e != nil {
		return false
	}
	live := map[string]*v1.Pod{}
	reading := map[string]bool{}
	touched := map[string]bool{}
	for i := range ps.Items {
		p := &ps.Items[i]
		if p.UID != "" && p.Namespace == d.Namespace {
			live[string(p.UID)] = p
		}
	}
	observe := func(p *v1.Pod, reason string, count int, fixed bool) {
		uid := string(p.UID)
		key := "pod/" + uid + "/" + reason
		c := d.active(key)
		if c == nil {
			c = d.record(key, reason, p.Name, p.Spec.NodeName, uid, "Pod "+string(p.Status.Phase)+" · "+reason, advice(reason), count)
			if len(reading) < 4 && !reading[uid] {
				reading[uid] = true
				d.enrich(ctx, c, p)
			}
		} else {
			c.Count += count
			c.Last = d.Now
			c.Verified = 0
			d.dirty = true
		}
		touched[key] = true
		if fixed && c.State == "OPEN" && d.Repair {
			d.offer(ctx, c, p)
		}
	}
	latest := map[string]*v1.Event{}
	for i := range es.Items {
		v := &es.Items[i]
		if v.Reason != "FailedMount" || v.Type != "Warning" || v.UID == "" || v.Namespace != d.Namespace || v.InvolvedObject.Namespace != d.Namespace || v.InvolvedObject.Kind != "Pod" {
			continue
		}
		uid := string(v.InvolvedObject.UID)
		if p := live[uid]; p != nil && p.Name == v.InvolvedObject.Name && why.CurrentWarning(p, v) && (latest[uid] == nil || why.Newer(v, latest[uid])) {
			latest[uid] = v
		}
	}
	for i := range es.Items {
		v := &es.Items[i]
		ref := v.InvolvedObject
		if v.Namespace != d.Namespace || ref.Kind != "Pod" || ref.Namespace != d.Namespace || v.Type != "Warning" || ref.UID == "" || v.UID == "" {
			continue
		}
		p := live[string(ref.UID)]
		if p == nil || p.Name != ref.Name {
			continue
		}
		mark := eventMark(v)
		id := "e/" + string(v.UID)
		if d.Seen[id] == mark {
			continue
		}
		count := max(1, int(max(v.Count, seriesCount(v))))
		if old, ok := d.Seen[id]; ok {
			var a, b int
			if _, tail, found := strings.Cut(old, "/"); found {
				fmt.Sscanf(tail, "%d/%d", &a, &b)
			}
			count = max(1, count-max(a, b))
		}
		d.Seen[id] = mark
		d.dirty = true
		uid := string(p.UID)
		key := "pod/" + uid + "/" + v.Reason
		if !why.CurrentWarning(p, v) {
			if d.active(key) != nil {
				touched[key] = true
			}
			continue
		}
		if reason := podIssue(p); reason != "" && (v.Reason == "BackOff" || v.Reason == "Failed" || v.Reason == "ErrImagePull") {
			observe(p, reason, count, false)
			continue
		}
		observe(p, v.Reason, count, latest[uid] == v && v.Message == modeError)
		if latest[uid] == v {
			d.active(key).Signature = why.MountKey(p, v.Message)
		}
	}
	for uid, p := range live {
		r := podIssue(p)
		if r != "" {
			key := "pod/" + uid + "/" + r
			if d.active(key) == nil {
				observe(p, r, 1, false)
			}
			touched[key] = true
		}
	}
	for _, c := range d.Cases {
		if !strings.HasPrefix(c.Key, "pod/") || c.closed() {
			continue
		}
		p := live[c.UID]
		if p == nil {
			c.Plan = ""
			d.resetCheck(c)
			d.change(c, "GONE", "原实例已消失。不能据此判定恢复。")
			continue
		}
		if p.Status.Phase == v1.PodSucceeded {
			c.Plan = ""
			c.Last = d.Now
			d.resetCheck(c)
			c.Next = "核对任务输出。"
			d.change(c, "COMPLETED", "任务已成功结束，未执行连续就绪复验。请独立核对任务输出。")
			continue
		}
		if p.Spec.NodeName != "" && c.Node != p.Spec.NodeName {
			c.Node = p.Spec.NodeName
			d.dirty = true
		}
		if c.State == "PENDING" {
			if v := latest[c.UID]; v == nil || v.Message != modeError {
				c.Plan = ""
				c.Next = advice("FailedMount")
				d.change(c, "REVIEW", "最近的挂载证据已变化或过期，请人工核查。")
			} else {
				d.decide(ctx, c, p)
			}
		}
		needsMarker := c.State == "VERIFYING" || (c.TargetUID != "" && c.Kind == "FailedMount")
		if !ready(p) || touched[c.Key] || (needsMarker && !d.hasMarker(ctx, p)) {
			d.resetCheck(c)
			continue
		}
		c.Verified++
		d.dirty = true
		if c.Verified >= 2 {
			msg := "同一 UID 连续两次 Ready，未发现新增同类告警。仍需检查业务指标。"
			if needsMarker {
				msg = "同一 UID 连续两次 Ready，且应用输出 mount-ok。业务可用性仍需单独确认。"
			}
			c.Plan = ""
			c.Last = d.Now
			d.change(c, "RECOVERED", msg)
		}
	}
	return true
}
func (d *Desk) hasMarker(ctx context.Context, p *v1.Pod) bool {
	if d.Reader == nil {
		return false
	}
	reader, e := source.NewReader(source.ModeClientGo, "", nil, d.Reader)
	if e != nil {
		return false
	}
	q := source.Query{Namespace: p.Namespace, Pod: p.Name}
	status, e := reader.PodStatus(ctx, q)
	if e != nil || !statusMatches(status, p) {
		return false
	}
	logs, e := reader.Log(ctx, q)
	if e != nil {
		return false
	}
	for _, line := range strings.Split(logs, "\n") {
		if strings.TrimSpace(line) == "mount-ok" {
			return true
		}
	}
	return false
}
func (d *Desk) offer(ctx context.Context, c *Case, p *v1.Pod) {
	cm, e := d.K.ConfigMaps(d.Namespace).Get(ctx, "demo-settings", meta.GetOptions{})
	if e != nil || !eligible(p, cm) {
		return
	}
	c.Plan = rand.Text()
	c.Version = cm.ResourceVersion
	c.TargetUID = string(cm.UID)
	c.Until = d.Now.Add(30 * time.Minute)
	c.Finding = "FailedMount · cfg 引用的 demo-settings 缺少 mode 键"
	c.Next = fixHint
	d.change(c, "PENDING", "待审批 · "+fixHint)
}
