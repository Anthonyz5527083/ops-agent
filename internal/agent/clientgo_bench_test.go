package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/Anthonyz5527083/ops-agent/internal/source"
	"k8s.io/client-go/rest"
)

// Limit the planner to its next requested tool. The same rules, reader,
// evidence, log UID recheck and four steps run in both benchmark arms.
type serialRules struct{ RulesPlanner }

func (p serialRules) Plan(ctx context.Context, in PlanInput) (Step, error) {
	step, err := p.RulesPlanner.Plan(ctx, in)
	step.FollowingTools = nil
	return step, err
}

func BenchmarkClientGo(b *testing.B) {
	const podPath = "/api/v1/namespaces/lab/pods/sample"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case podPath:
			time.Sleep(3 * time.Millisecond)
			fmt.Fprint(w, `{"metadata":{"name":"sample","namespace":"lab","uid":"one"},"spec":{"containers":[{"name":"worker"}]},"status":{"phase":"Failed","containerStatuses":[{"name":"worker","state":{"terminated":{"reason":"OOMKilled","exitCode":137}}}]}}`)
		case "/api/v1/namespaces/lab/events":
			time.Sleep(20 * time.Millisecond)
			fmt.Fprint(w, `{"items":[]}`)
		case podPath + "/log":
			time.Sleep(20 * time.Millisecond)
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "last checkpoint")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	// Isolate overlap of the two reads from shared rate limiting and disk I/O.
	client, err := source.NewClientGo(&rest.Config{Host: server.URL, QPS: -1})
	if err != nil {
		b.Fatal(err)
	}
	target := Target{Mode: source.ModeClientGo, ClientGo: client, Namespace: "lab", Pod: "sample"}
	for _, arm := range []struct {
		name    string
		planner Planner
	}{
		{"serial", serialRules{}}, {"parallel", RulesPlanner{}},
	} {
		b.Run(arm.name, func(b *testing.B) {
			durations := make([]time.Duration, 0, b.N)
			for b.Loop() {
				start := time.Now()
				loop := &Loop{Planner: arm.planner, MaxSteps: 4}
				s, err := target.Prepare(loop, "", "")
				if err != nil {
					b.Fatal(err)
				}
				if _, err := loop.Run(b.Context(), s); err != nil {
					b.Fatal(err)
				}
				durations = append(durations, time.Since(start))
				if s.Diagnosis != OOMKilled || s.StepsUsed != 4 || len(s.Evidence) != 1 ||
					s.Evidence[0].Observation != 1 || s.Evidence[0].Line != 4 || s.Evidence[0].Quote != "Reason: OOMKilled" ||
					len(s.ToolsCalled) != 3 || s.History[2].Output != "last checkpoint" {
					b.Fatalf("unexpected evidence: %+v", s)
				}
			}
			slices.Sort(durations)
			for _, p := range []int{50, 95} {
				i := (len(durations)*p+99)/100 - 1
				b.ReportMetric(float64(durations[i])/float64(time.Millisecond), fmt.Sprintf("p%d-ms", p))
			}
		})
	}
}
