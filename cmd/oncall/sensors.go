package main

import (
	"context"
	"encoding/json"
	"fmt"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"math"
	"regexp"
	"strings"
	"time"
)

type Reading struct {
	Node, Metric string
	Value        *float64
	At           time.Time
	Simulated    bool
}
type rule struct {
	min, max, limit float64
	low             bool
	unit, hint      string
}

var policy = map[string]rule{
	"inlet_c":                  {-50, 110, 32, false, "°C", "核对进风温度与相邻探头，检查风道和制冷。联系机房，勿依据单一读数重启。"},
	"fan_rpm":                  {0, 150000, 500, true, "rpm", "核对风扇型号、停转策略和冗余风扇。请机房检查风扇及转速采集。"},
	"gpu_ecc_delta":            {0, 1e9, 1, false, "次", "核对 GPU UUID、时间窗内新增的不可纠正 ECC 和驱动事件。联系硬件值班员。"},
	"node_not_ready":           {0, 1, 1, false, "", "核对节点心跳、kubelet、容器运行时与网络状态。"},
	"node_pressure":            {0, 1, 1, false, "", "核对内存、磁盘、PID 压力及同节点受影响的 Pod。"},
	"container_restarts_delta": {0, 1e6, 1, false, "次", "检查容器退出原因和节点网络初始化日志。仅凭重启不能归因于硬件。"},
}
var slug = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,126}$")

func (d *Desk) ingest(id string, r Reading) bool {
	rule, ok := policy[r.Metric]
	if !ok || !slug.MatchString(id) || !slug.MatchString(r.Node) || r.Value == nil || math.IsNaN(*r.Value) || *r.Value < rule.min || *r.Value > rule.max || r.At.After(d.Now.Add(10*time.Second)) || d.Now.Sub(r.At) > 2*time.Minute {
		return false
	}
	key := fmt.Sprintf("sensor/%s/%s/%s/%t", id, r.Node, r.Metric, r.Simulated)
	last, _ := time.Parse(time.RFC3339Nano, d.Seen[key])
	if !r.At.After(last) {
		return true
	}
	d.Seen[key] = r.At.UTC().Format(time.RFC3339Nano)
	d.dirty = true
	alert := *r.Value >= rule.limit
	if rule.low {
		alert = *r.Value < rule.limit
	}
	c := d.active(key)
	if c != nil && (r.At.Sub(c.SensorAt) > 2*time.Minute || d.Now.Sub(c.SensorAt) > 2*time.Minute) {
		d.resetCheck(c)
	}
	tag := "外部读数"
	if r.Simulated {
		tag = "模拟信号"
	}
	note := fmt.Sprintf("%s · %s %g %s · 阈值 %g", tag, r.Metric, *r.Value, rule.unit, rule.limit)
	if alert {
		count := 1
		if c != nil {
			count = c.Count + 1
		}
		c = d.record(key, r.Metric, id, r.Node, "", note, rule.hint, count)
		if c.State == "STALE" {
			d.change(c, "OPEN", note)
		}
		c.Verified = 0
	} else if c != nil {
		c.Verified++
		c.Last = d.Now
		if c.Verified >= 2 {
			d.change(c, "RECOVERED", "连续两次新读数正常。"+note)
		} else {
			d.change(c, "OPEN", "第一次正常，等待新的读数。"+note)
		}
	}
	if c != nil {
		c.SensorAt = r.At
		c.Source = tag
	}
	return true
}
func (d *Desk) sensors(ctx context.Context) bool {
	cm, e := d.K.ConfigMaps(d.Namespace).Get(ctx, "opsdesk-sensors", meta.GetOptions{})
	ok := e == nil
	if ok {
		for id, b := range cm.Data {
			var r Reading
			if len(b) > 2048 || json.Unmarshal([]byte(b), &r) != nil || !d.ingest(id, r) {
				ok = false
			}
		}
	}
	for _, c := range d.Cases {
		if c.State == "OPEN" && !c.SensorAt.IsZero() && d.Now.Sub(c.SensorAt) > 2*time.Minute {
			c.Verified = 0
			d.change(c, "STALE", "读数超过两分钟未刷新，无法判断是否恢复。")
		}
	}
	return ok
}

// risk blocks an approved lab write, without claiming what caused a Pod failure.
// A demo probe cannot grant permission or mask a live alarm.
func (d *Desk) risk(node string) string {
	for _, s := range d.Cases {
		if !strings.HasPrefix(s.Key, "sensor/") || s.Node != node || strings.HasSuffix(s.Key, "/true") || s.State == "RECOVERED" {
			continue
		}
		switch s.Kind {
		case "fan_rpm", "inlet_c", "gpu_ecc_delta", "node_pressure", "node_not_ready":
			return "同节点外部信号尚未复验（" + s.Kind + "，案例 " + s.ID + "），请先核对节点与机房。"
		}
	}
	return ""
}
