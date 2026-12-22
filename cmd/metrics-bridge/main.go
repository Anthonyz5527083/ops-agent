// metrics-bridge converts a Prometheus instant query of a range selector
// into a small merge patch. It has no kubeconfig, HTTP client or write access.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"time"
)

type binding struct {
	ID, Node, Metric string
	Match            map[string]string
}
type series struct {
	Metric map[string]string
	Values [][]json.RawMessage
}
type response struct {
	Status   string
	Warnings []string
	Data     struct {
		ResultType string
		Result     []series
	}
}
type reading struct {
	Node, Metric string
	Value        float64
	At           time.Time
	Simulated    bool
}

var names = map[string]string{
	"ipmi_temperature_celsius":      "inlet_c",
	"ipmi_fan_speed_rpm":            "fan_rpm",
	"DCGM_FI_DEV_ECC_DBE_VOL_TOTAL": "gpu_ecc_delta",
}
var slug = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,126}$")

func point(p []json.RawMessage) (time.Time, float64, error) {
	var stamp float64
	var text string
	if len(p) != 2 || json.Unmarshal(p[0], &stamp) != nil || stamp <= 0 || stamp > 1e11 || json.Unmarshal(p[1], &text) != nil {
		return time.Time{}, 0, errors.New("bad sample")
	}
	v, e := strconv.ParseFloat(text, 64)
	if e != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return time.Time{}, 0, errors.New("non-finite sample")
	}
	sec, frac := math.Modf(stamp)
	return time.Unix(int64(sec), int64(math.Round(frac*1000))*int64(time.Millisecond)).UTC(), v, nil
}
func convert(b binding, rows []series, now time.Time, sim bool) (reading, error) {
	var out reading
	metric := names[b.Metric]
	if metric == "" || !slug.MatchString(b.Node) || !slug.MatchString(b.ID) || b.Match["instance"] == "" {
		return out, errors.New("invalid metric, id, node or instance")
	}
	if metric == "gpu_ecc_delta" && b.Match["UUID"] == "" || metric != "gpu_ecc_delta" && b.Match["name"] == "" {
		return out, errors.New("pin sensor name or GPU UUID")
	}
	var hit *series
	for i := range rows {
		row := &rows[i]
		if row.Metric["__name__"] != b.Metric {
			continue
		}
		ok := true
		for k, v := range b.Match {
			if v == "" || row.Metric[k] != v {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if hit != nil {
			return out, errors.New("ambiguous match")
		}
		hit = row
	}
	if hit == nil || len(hit.Values) == 0 {
		return out, errors.New("missing series")
	}
	n := len(hit.Values)
	at, v, e := point(hit.Values[n-1])
	if e != nil || now.Sub(at) > 2*time.Minute || at.After(now.Add(10*time.Second)) {
		return out, errors.New("invalid or expired sample")
	}
	switch metric {
	case "gpu_ecc_delta":
		if n < 2 {
			return out, errors.New("need two ECC samples")
		}
		prev, x, e := point(hit.Values[n-2])
		if e != nil || !prev.Before(at) || at.Sub(prev) > 2*time.Minute || x < 0 || v < x || v >= 1<<53 || x != math.Trunc(x) || v != math.Trunc(v) || v-x > 1e9 {
			return out, errors.New("invalid ECC interval or counter reset")
		}
		v -= x
	case "inlet_c":
		if v < -50 || v > 110 {
			return out, errors.New("temperature outside range")
		}
	case "fan_rpm":
		if v < 0 || v > 150000 {
			return out, errors.New("fan speed outside range")
		}
	}
	return reading{b.Node, metric, v, at, sim}, nil
}

func build(mappings, raw []byte, now time.Time, sim bool) ([]byte, error) {
	var resp response
	var bindings []binding
	if json.Unmarshal(raw, &resp) != nil || resp.Status != "success" || resp.Data.ResultType != "matrix" || len(resp.Warnings) > 0 {
		return nil, errors.New("require a successful Prometheus matrix without warnings")
	}
	if json.Unmarshal(mappings, &bindings) != nil || len(bindings) < 1 || len(bindings) > 128 {
		return nil, errors.New("require 1..128 bindings")
	}
	data := map[string]string{}
	for i, b := range bindings {
		if _, ok := data[b.ID]; ok {
			return nil, errors.New("duplicate sensor id")
		}
		r, e := convert(b, resp.Data.Result, now, sim)
		if e != nil {
			return nil, fmt.Errorf("binding %d: %w", i+1, e)
		}
		payload, _ := json.Marshal(r)
		data[b.ID] = string(payload)
	}
	return json.Marshal(map[string]any{"data": data})
}
func read(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 4<<20+1))
	if len(b) > 4<<20 {
		return nil, errors.New("input exceeds 4 MiB")
	}
	return bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), e
}
func run() error {
	mapping := flag.String("map", "", "sensor bindings JSON")
	file := flag.String("input", "", "Prometheus range vector from /api/v1/query")
	live := flag.Bool("external", false, "mark a trusted external measurement (default simulation)")
	when := flag.String("at", "", "offline test clock (RFC3339, simulation only)")
	flag.Parse()
	now := time.Now()
	if *when != "" {
		t, e := time.Parse(time.RFC3339, *when)
		if e != nil || *live {
			return errors.New("-at requires RFC3339 and simulation mode")
		}
		now = t
	}
	m, e := read(*mapping)
	if e != nil {
		return e
	}
	raw, e := read(*file)
	if e != nil {
		return e
	}
	b, e := build(m, raw, now, !*live)
	if e != nil {
		return e
	}
	_, e = fmt.Println(string(b))
	return e
}
func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
