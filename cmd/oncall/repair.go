package main

import (
	"context"
	"encoding/json"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"slices"
	"time"
)

const allow = "opsdesk.demo/repair"
const sampleCmd = `test "$(cat /etc/app/mode)" = safe && echo mount-ok && sleep 86400`

func eligible(p *v1.Pod, cm *v1.ConfigMap) bool {
	if p == nil || cm == nil || p.Namespace != lab || cm.Namespace != lab || p.Name != "sample" || cm.Name != "demo-settings" || cm.UID == "" || cm.ResourceVersion == "" || p.UID == "" {
		return false
	}
	if p.Labels[allow] != "mode-v1" || cm.Labels[allow] != "mode-v1" || p.DeletionTimestamp != nil || cm.DeletionTimestamp != nil || len(cm.OwnerReferences) > 0 || len(p.OwnerReferences) > 0 {
		return false
	}
	if p.Status.Phase != v1.PodPending || len(p.Spec.Containers) != 1 || p.Spec.Containers[0].Name != "app" || p.Spec.Containers[0].Image != "busybox:1.37.0" {
		return false
	}
	app := p.Spec.Containers[0]
	if len(p.Spec.InitContainers)+len(p.Spec.EphemeralContainers)+len(app.Args) != 0 ||
		p.Spec.AutomountServiceAccountToken == nil || *p.Spec.AutomountServiceAccountToken ||
		!slices.Equal(app.Command, []string{"sh", "-ec", sampleCmd}) ||
		len(p.Spec.Volumes) != 1 || len(app.VolumeMounts) != 1 {
		return false
	}
	if len(cm.Data) != 1 || cm.Data["service"] != "sample" || len(cm.BinaryData) > 0 || cm.Immutable != nil && *cm.Immutable {
		return false
	}
	for _, v := range p.Spec.Volumes {
		m := v.ConfigMap
		if v.Name == "cfg" && m != nil && m.Name == cm.Name && (m.Optional == nil || !*m.Optional) && len(m.Items) == 1 && m.Items[0].Key == "mode" && m.Items[0].Path == "mode" {
			for _, mnt := range p.Spec.Containers[0].VolumeMounts {
				if mnt.Name == "cfg" && mnt.MountPath == "/etc/app" && mnt.ReadOnly && mnt.SubPath == "" && mnt.SubPathExpr == "" {
					return true
				}
			}
		}
	}
	return false
}

type op struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value string `json:"value"`
}

func patch(c *Case) []byte {
	b, _ := json.Marshal([]op{{"test", "/metadata/uid", c.TargetUID}, {"test", "/metadata/resourceVersion", c.Version}, {"test", "/metadata/labels/opsdesk.demo~1repair", "mode-v1"}, {"test", "/data/service", "sample"}, {"add", "/data/mode", "safe"}})
	return b
}
func valid(c *Case, decision string, now time.Time) bool {
	return c.State == "PENDING" && c.Kind == "FailedMount" && c.Target == "sample" && c.Plan != "" && decision == c.ID+"/"+c.Plan && now.Before(c.Until)
}
func (d *Desk) decide(ctx context.Context, c *Case, p *v1.Pod) {
	stop := func(reason string) {
		c.Plan = ""
		c.Next = "请重新核对事件和配置，转人工处理。"
		d.change(c, "REVIEW", reason)
	}
	if !d.Repair || d.Namespace != lab || !d.Now.Before(c.Until) || p.Status.Phase != v1.PodPending || string(p.UID) != c.UID || p.Name != c.Target {
		stop("已关闭执行、窗口过期或现场变化。")
		return
	}
	maps := d.K.ConfigMaps(lab)
	decision, e := maps.Get(ctx, "opsdesk-decision", meta.GetOptions{})
	if e != nil {
		return
	}
	if valid(c, decision.Data["reject"], d.Now) {
		c.Plan = ""
		c.Next = "本次操作已拒绝，需人工核对。"
		d.change(c, "REJECTED", "审批记录拒绝了本次修复。")
		return
	}
	if len(decision.Data) != 1 || decision.DeletionTimestamp != nil || !valid(c, decision.Data["approve"], d.Now) {
		return
	}
	cur, e := maps.Get(ctx, "demo-settings", meta.GetOptions{})
	if e != nil {
		return
	}
	pod, e := d.K.Pods(lab).Get(ctx, "sample", meta.GetOptions{})
	if e != nil {
		return
	}
	if !eligible(pod, cur) || string(pod.UID) != c.UID || string(cur.UID) != c.TargetUID || cur.ResourceVersion != c.Version {
		stop("实例或配置已变化，原审批失效。")
		return
	}
	// A matching decision is necessary but not sufficient. Re-read the bridge
	// just before persisting intent. An empty bridge means no probe is configured.
	d.Now = time.Now().UTC()
	if !d.sensors(ctx) {
		stop("无法复核信号源，审批失效。请检查读数时间、格式和采集权限。")
		return
	}
	if reason := d.risk(pod.Spec.NodeName); reason != "" {
		stop("已暂停修复。" + reason)
		return
	}
	if !time.Now().Before(c.Until) {
		stop("超出批准期限。")
		return
	}
	// Persist a one-shot intent before writing. After a crash, require manual review.
	expected := c.ID + "/" + c.Plan
	c.Plan = ""
	c.Next = "检查同一实例是否 Ready，并核对 mount-ok。"
	d.change(c, "EXECUTING", "收到本案的实验审批记录，版本 "+decision.ResourceVersion)
	if d.save() != nil {
		stop("存储失败，未执行。")
		return
	}
	check, e := maps.Get(ctx, "opsdesk-decision", meta.GetOptions{})
	if e != nil || check.UID != decision.UID || check.ResourceVersion != decision.ResourceVersion || check.Data["approve"] != expected || !time.Now().Before(c.Until) {
		stop("执行前无法再次确认原审批或审批过期，未写入。")
		return
	}
	patchCtx, cancel := context.WithDeadline(ctx, c.Until)
	defer cancel()
	result, e := maps.Patch(patchCtx, "demo-settings", types.JSONPatchType, patch(c), meta.PatchOptions{FieldManager: "opsdesk-lab"})
	if e != nil || string(result.UID) != c.TargetUID || result.Data["mode"] != "safe" || result.Data["service"] != "sample" || len(result.Data) != 2 {
		stop("补丁冲突或结果不明，禁止自动重试。")
		return
	}
	c.Action = labAction
	d.change(c, "VERIFYING", "已补入 mode=safe · 配置版本 "+result.ResourceVersion+"。等待连续两次复核。")
}
