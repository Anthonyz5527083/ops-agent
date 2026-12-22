package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestHardwareInterlock(t *testing.T) {
	for _, tt := range []struct {
		name, node, metric string
		value              float64
		sim, block         bool
	}{
		{"external inlet", "worker", "inlet_c", 39.5, false, true},
		{"stopped fan", "worker", "fan_rpm", 0, false, true},
		{"ECC", "worker", "gpu_ecc_delta", 1, false, true},
		{"pressure", "worker", "node_pressure", 1, false, true},
		{"node down", "worker", "node_not_ready", 1, false, true},
		{"other worker", "worker-2", "inlet_c", 39.5, false, false},
		{"simulation", "worker", "inlet_c", 39.5, true, false},
		{"no hardware evidence", "worker", "container_restarts_delta", 4, false, false},
		{"normal", "worker", "inlet_c", 26, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			d, f, c := pending(t)
			payload, _ := json.Marshal(Reading{Node: tt.node, Metric: tt.metric, Value: &tt.value, At: d.Now, Simulated: tt.sim})
			f.sensors.Data["probe"] = string(payload)
			d.pods(t.Context()) // decision must re-read even if a prior poll was clean
			if tt.block {
				if c.State != "REVIEW" || f.writes != 0 || c.Plan != "" || !strings.Contains(c.History[len(c.History)-1], tt.metric) {
					t.Fatal("unsafe execution")
				}
				f.sensors.Data = nil
				d.cycle()
				if f.writes != 0 {
					t.Fatal("approval replayed after hazard")
				}
			} else if c.State != "VERIFYING" || f.writes != 1 {
				t.Fatal("unrelated evidence blocked action")
			}
		})
	}
}
func TestUnusableTelemetryAndStaleRisk(t *testing.T) {
	for _, stale := range []bool{true, false} {
		d, f, c := pending(t)
		if stale {
			v := 36.0
			d.ingest("probe", Reading{Node: "worker", Metric: "inlet_c", Value: &v, At: d.Now})
			d.Cases[1].SensorAt = d.Now.Add(-3 * time.Minute)
		} else {
			f.sensors.Data["probe"] = "malformed"
		}
		d.cycle()
		if c.State != "REVIEW" || f.writes != 0 {
			t.Fatal("unusable evidence allowed action")
		}
	}
}
