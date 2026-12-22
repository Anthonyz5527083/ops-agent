package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/source"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	core "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
)

// Only the calls needed for the experiment are implemented. Any other call fails the test.
type cluster struct {
	core.CoreV1Interface
	pod                      v1.Pod
	cm, approval, sensors    v1.ConfigMap
	notes                    v1.ConfigMap
	warnings                 []v1.Event
	beforeWrite              func([]byte)
	writes, checks           int
	conflict, withdraw, down bool
}
type configs struct {
	core.ConfigMapInterface
	labAPI *cluster
}
type podsAPI struct {
	core.PodInterface
	labAPI *cluster
}
type eventsAPI struct {
	core.EventInterface
	labAPI *cluster
}

func (f *cluster) Pods(ns string) core.PodInterface {
	if ns != lab {
		panic(ns)
	}
	return podsAPI{labAPI: f}
}
func (f *cluster) Events(ns string) core.EventInterface {
	if ns != lab {
		panic(ns)
	}
	return eventsAPI{labAPI: f}
}
func (f *cluster) ConfigMaps(ns string) core.ConfigMapInterface {
	if ns != lab {
		panic(ns)
	}
	return configs{labAPI: f}
}
func (a podsAPI) List(context.Context, meta.ListOptions) (*v1.PodList, error) {
	if a.labAPI.down {
		return nil, errors.New("unavailable")
	}
	return &v1.PodList{Items: []v1.Pod{a.labAPI.pod}}, nil
}
func (a podsAPI) Get(_ context.Context, name string, _ meta.GetOptions) (*v1.Pod, error) {
	if name != "sample" {
		panic(name)
	}
	return a.labAPI.pod.DeepCopy(), nil
}
func (a eventsAPI) List(_ context.Context, opts meta.ListOptions) (*v1.EventList, error) {
	if opts.FieldSelector != "type=Warning" {
		panic(opts.FieldSelector)
	}
	return &v1.EventList{Items: a.labAPI.warnings}, nil
}
func (a configs) Get(_ context.Context, name string, _ meta.GetOptions) (*v1.ConfigMap, error) {
	f := a.labAPI
	switch name {
	case "demo-settings":
		return f.cm.DeepCopy(), nil
	case "opsdesk-sensors":
		return f.sensors.DeepCopy(), nil
	case "opsdesk-notes":
		return f.notes.DeepCopy(), nil
	case "opsdesk-decision":
		f.checks++
		if f.withdraw && f.checks > 1 {
			f.approval.ResourceVersion = "changed"
			f.approval.Data = nil
		}
		return f.approval.DeepCopy(), nil
	}
	panic(name)
}
func (a configs) Patch(_ context.Context, name string, pt types.PatchType, b []byte, _ meta.PatchOptions, sub ...string) (*v1.ConfigMap, error) {
	if name != "demo-settings" || pt != types.JSONPatchType || len(sub) > 0 {
		panic("unexpected patch")
	}
	f := a.labAPI
	f.writes++
	if f.beforeWrite != nil {
		f.beforeWrite(b)
	}
	if f.conflict {
		return nil, errors.New("conflict")
	}
	f.cm.Data["mode"] = "safe"
	f.cm.ResourceVersion = "12"
	return f.cm.DeepCopy(), nil
}

func fixture(t *testing.T) (*Desk, *cluster) {
	t.Helper()
	obj := func(name string) meta.ObjectMeta {
		return meta.ObjectMeta{Name: name, Namespace: lab, UID: types.UID(name + "-uid"), ResourceVersion: "11", Labels: map[string]string{allow: "mode-v1"}}
	}
	f := &cluster{}
	f.cm = v1.ConfigMap{ObjectMeta: obj("demo-settings"), Data: map[string]string{"service": "sample"}}
	f.approval = v1.ConfigMap{ObjectMeta: obj("opsdesk-decision"), Data: map[string]string{}}
	f.sensors = v1.ConfigMap{ObjectMeta: obj("opsdesk-sensors"), Data: map[string]string{}}
	f.pod = v1.Pod{ObjectMeta: obj("sample"), Status: v1.PodStatus{Phase: v1.PodPending}, Spec: v1.PodSpec{
		AutomountServiceAccountToken: new(bool),
		Containers:                   []v1.Container{{Name: "app", Image: "busybox:1.37.0", Command: []string{"sh", "-ec", sampleCmd}, VolumeMounts: []v1.VolumeMount{{Name: "cfg", MountPath: "/etc/app", ReadOnly: true}}}},
		Volumes:                      []v1.Volume{{Name: "cfg", VolumeSource: v1.VolumeSource{ConfigMap: &v1.ConfigMapVolumeSource{LocalObjectReference: v1.LocalObjectReference{Name: f.cm.Name}, Items: []v1.KeyToPath{{Key: "mode", Path: "mode"}}}}}},
	}}
	f.pod.Spec.NodeName = "worker"
	f.warnings = []v1.Event{{ObjectMeta: obj("event"), Type: "Warning", Reason: "FailedMount", Message: modeError, Count: 3, InvolvedObject: v1.ObjectReference{Kind: "Pod", Namespace: lab, UID: f.pod.UID, Name: "sample"}}}
	d := &Desk{K: f, Path: filepath.Join(t.TempDir(), "book.json"), Repair: true, Now: time.Now().UTC()}
	if e := d.load(lab); e != nil {
		t.Fatal(e)
	}
	return d, f
}
func pending(t *testing.T) (*Desk, *cluster, *Case) {
	t.Helper()
	d, f := fixture(t)
	if !d.pods(t.Context()) || len(d.Cases) != 1 || d.Cases[0].State != "PENDING" {
		t.Fatal("no pending case")
	}
	c := d.Cases[0]
	if c.Plan == "" || c.Until.Sub(d.Now) != 30*time.Minute {
		t.Fatal("invalid window")
	}
	f.approval.Data["approve"] = c.ID + "/" + c.Plan
	return d, f, c
}
func TestExactDecisionAndOneShotIntent(t *testing.T) {
	d, f, c := pending(t)
	f.beforeWrite = func(b []byte) {
		got := []op{}
		want := []op{{"test", "/metadata/uid", "demo-settings-uid"}, {"test", "/metadata/resourceVersion", "11"}, {"test", "/metadata/labels/opsdesk.demo~1repair", "mode-v1"}, {"test", "/data/service", "sample"}, {"add", "/data/mode", "safe"}}
		if json.Unmarshal(b, &got) != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("unexpected operation")
		}
		saved, err := os.ReadFile(d.Path)
		var book Book
		if err != nil || json.Unmarshal(saved, &book) != nil || len(book.Cases) != 1 || book.Cases[0].State != "EXECUTING" || book.Cases[0].Plan != "" {
			t.Fatal("missing durable intent")
		}
	}
	d.cycle()
	d.cycle()
	if f.writes != 1 || c.State != "VERIFYING" || c.Plan != "" || c.Count != 3 {
		t.Fatalf("writes=%d state=%s count=%d", f.writes, c.State, c.Count)
	}
}

func TestApprovalBoundaries(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		writes     int
		change     func(*Desk, *cluster, *Case)
	}{
		{"wrong case", "PENDING", 0, func(_ *Desk, f *cluster, c *Case) { f.approval.Data["approve"] = "other/" + c.Plan }},
		{"wrong plan", "PENDING", 0, func(_ *Desk, f *cluster, c *Case) { f.approval.Data["approve"] = c.ID + "/wrong" }},
		{"reject wins", "REJECTED", 0, func(_ *Desk, f *cluster, _ *Case) { f.approval.Data["reject"] = f.approval.Data["approve"] }},
		{"expired", "REVIEW", 0, func(d *Desk, _ *cluster, c *Case) { c.Until = d.Now }},
		{"disabled", "REVIEW", 0, func(d *Desk, _ *cluster, _ *Case) { d.Repair = false }},
		{"config replaced", "REVIEW", 0, func(_ *Desk, f *cluster, _ *Case) { f.cm.UID = "new" }},
		{"version changed", "REVIEW", 0, func(_ *Desk, f *cluster, _ *Case) { f.cm.ResourceVersion = "12" }},
		{"pod replaced", "GONE", 0, func(_ *Desk, f *cluster, _ *Case) { f.pod.UID = "new" }},
		{"existing mode", "REVIEW", 0, func(_ *Desk, f *cluster, _ *Case) { f.cm.Data["mode"] = "user" }},
		{"modified command", "REVIEW", 0, func(_ *Desk, f *cluster, _ *Case) { f.pod.Spec.Containers[0].Command = nil }},
		{"no opt in", "REVIEW", 0, func(_ *Desk, f *cluster, _ *Case) { f.pod.Labels = nil }},
		{"withdrawn", "REVIEW", 0, func(_ *Desk, f *cluster, _ *Case) { f.checks = 0; f.withdraw = true }},
		{"storage unavailable", "REVIEW", 0, func(d *Desk, _ *cluster, _ *Case) { d.Path = filepath.Join(d.Path, "missing") }},
		{"ambiguous write", "REVIEW", 1, func(_ *Desk, f *cluster, _ *Case) { f.conflict = true }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, f, c := pending(t)
			tt.change(d, f, c)
			d.pods(t.Context())
			d.pods(t.Context())
			if f.writes != tt.writes || c.State != tt.want {
				t.Fatalf("writes=%d state=%s", f.writes, c.State)
			}
		})
	}
}
func TestEventsRespectIdentityAndCounts(t *testing.T) {
	d, f := fixture(t)
	old := f.warnings[0]
	old.InvolvedObject.UID = "old"
	f.warnings[0].Message = "different warning"
	f.warnings = append(f.warnings, old)
	d.cycle()
	d.cycle()
	if len(d.Cases) != 1 || d.Cases[0].Count != 3 || d.Cases[0].State != "OPEN" {
		t.Fatal("duplicate or unrelated warning")
	}
	f.warnings[0].Count = 6
	d.cycle()
	if d.Cases[0].Count != 6 {
		t.Fatal("wrong aggregated count")
	}
}
func TestReadyRequiresFreshMarkerAndUninterruptedChecks(t *testing.T) {
	d, f, c := pending(t)
	d.cycle()
	f.pod.Status = v1.PodStatus{Phase: v1.PodRunning, Conditions: []v1.PodCondition{{Type: v1.PodReady, Status: v1.ConditionTrue}}}
	reader := func(log string) *source.ClientGo {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/log") {
				fmt.Fprintln(w, log)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(f.pod)
		}))
		t.Cleanup(s.Close)
		cl, e := source.NewClientGo(&rest.Config{Host: s.URL, QPS: 100, Burst: 50})
		if e != nil {
			t.Fatal(e)
		}
		return cl
	}
	d.Reader = reader("no mount-ok")
	d.cycle()
	d.cycle()
	if c.Verified != 0 || c.State != "VERIFYING" {
		t.Fatal("partial marker accepted")
	}
	d.Reader = reader("mount-ok")
	d.cycle()
	if c.Verified != 1 {
		t.Fatal("missing first check")
	}
	f.down = true
	d.cycle()
	f.down = false
	d.cycle()
	if c.Verified != 1 || c.State != "VERIFYING" {
		t.Fatal("outage did not break sequence")
	}
	d.cycle()
	if c.Verified != 2 || c.State != "RECOVERED" {
		t.Fatal("not verified")
	}
	restored := Desk{Path: d.Path}
	if e := restored.load(lab); e != nil || !reflect.DeepEqual(restored.Cases, d.Cases) {
		t.Fatal("archive changed")
	}
}

func TestInterruptedWriteDoesNotReplay(t *testing.T) {
	d, f, c := pending(t)
	c.Plan = ""
	d.change(c, "EXECUTING", "test")
	if e := d.save(); e != nil {
		t.Fatal(e)
	}
	restored := Desk{K: f, Path: d.Path, Now: d.Now, Repair: true}
	if e := restored.load(lab); e != nil {
		t.Fatal(e)
	}
	restored.cycle()
	if restored.Cases[0].State != "REVIEW" || f.writes != 0 {
		t.Fatal("replayed operation")
	}
	if (&Desk{Path: d.Path}).load("different") == nil {
		t.Fatal("accepted wrong namespace")
	}
	if e := os.WriteFile(d.Path, []byte("{"), 0600); e != nil {
		t.Fatal(e)
	}
	if (&Desk{Path: d.Path}).load(lab) == nil {
		t.Fatal("accepted corrupt archive")
	}
}
func TestSensorFreshnessAndIsolation(t *testing.T) {
	d, f := fixture(t)
	ingest := func(v float64, sim bool, delta time.Duration) bool {
		return d.ingest("rack", Reading{Node: "worker", Metric: "inlet_c", Value: &v, At: d.Now.Add(delta), Simulated: sim})
	}
	if ingest(39, true, -121*time.Second) || ingest(39, true, 11*time.Second) || ingest(math.NaN(), true, 0) || ingest(200, true, 0) {
		t.Fatal("accepted invalid data")
	}
	if !ingest(39.5, true, 0) || !ingest(39.5, true, 0) || !ingest(39, false, 0) || len(d.Cases) != 2 {
		t.Fatal("source mixup")
	}
	c := d.Cases[0]
	d.Now = d.Now.Add(time.Second)
	ingest(26, true, 0)
	ingest(26, true, 0)
	if c.Count != 1 || c.Verified != 1 || c.State != "OPEN" {
		t.Fatal("duplicate counted")
	}
	d.Now = d.Now.Add(3 * time.Minute)
	d.sensors(t.Context())
	if c.Verified != 0 || c.State != "STALE" {
		t.Fatal("stale did not interrupt sequence")
	}
	ingest(26, true, 0)
	if c.State != "OPEN" || c.Verified != 1 {
		t.Fatal("stale check reused")
	}
	d.Now = d.Now.Add(time.Second)
	ingest(27, true, 0)
	if c.State != "RECOVERED" || d.Cases[1].State != "STALE" || f.writes != 0 || c.Plan != "" {
		t.Fatal("bad recovery or sensor write")
	}
}
