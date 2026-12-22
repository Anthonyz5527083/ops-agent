package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestPrometheusInputs(t *testing.T) {
	now, _ := time.Parse(time.RFC3339, "2026-12-22T18:22:01Z")
	b, e := read("testdata/bindings.json")
	if e != nil {
		t.Fatal(e)
	}
	r, e := read("testdata/matrix.json")
	if e != nil {
		t.Fatal(e)
	}
	out, e := build(b, r, now, true)
	if e != nil {
		t.Fatal(e)
	}
	var result struct{ Data map[string]string }
	if json.Unmarshal(out, &result) != nil || len(result.Data) != 3 {
		t.Fatal("invalid merge patch")
	}
	for id, v := range map[string]float64{"rack-inlet": 39.5, "rack-fan": 300, "gpu-01": 1} {
		var s reading
		if json.Unmarshal([]byte(result.Data[id]), &s) != nil || s.Value != v || !s.Simulated || s.At != now.Add(-time.Second) || s.Node != "worker-01" {
			t.Fatalf("wrong sample: %s", id)
		}
	}
	if bytes.Contains(out, []byte("bmc-01")) {
		t.Fatal("unneeded labels carried into cluster")
	}
}
func TestRejectIncompleteOrUnsafeSeries(t *testing.T) {
	now, _ := time.Parse(time.RFC3339, "2026-12-22T18:22:01Z")
	b, _ := read("testdata/bindings.json")
	r, _ := read("testdata/matrix.json")
	for _, name := range []string{"stale", "future", "ambiguous", "missing", "counter reset", "unavailable", "duplicate id", "bad host", "partial response", "wrong type", "missing baseline", "invalid interval"} {
		t.Run(name, func(t *testing.T) {
			var resp response
			var rules []binding
			json.Unmarshal(b, &rules)
			json.Unmarshal(r, &resp)
			clock := now
			rows := resp.Data.Result
			switch name {
			case "stale":
				clock = now.Add(3 * time.Minute)
			case "future":
				clock = now.Add(-20 * time.Second)
			case "ambiguous":
				resp.Data.Result = append(rows, rows[0])
			case "missing":
				resp.Data.Result = rows[1:]
			case "counter reset":
				rows[2].Values[1][1] = json.RawMessage(`"0"`)
			case "unavailable":
				rows[1].Values[1][1] = json.RawMessage(`"NaN"`)
			case "duplicate id":
				rules[1].ID = rules[0].ID
			case "bad host":
				rules[1].Match["instance"] = ""
			case "partial response":
				resp.Warnings = []string{"partial"}
			case "wrong type":
				resp.Data.ResultType = "vector"
			case "missing baseline":
				rows[2].Values = rows[2].Values[1:]
			case "invalid interval":
				rows[2].Values[0] = rows[2].Values[1]
			}
			rr, _ := json.Marshal(resp)
			bb, _ := json.Marshal(rules)
			if out, e := build(bb, rr, clock, false); e == nil || out != nil {
				t.Fatal("expected rejection without patch")
			}
		})
	}
}
