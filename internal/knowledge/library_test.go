package knowledge

import (
	"testing"
	"time"
)

func TestPriorVerifiedCases(t *testing.T) {
	now := time.Now()
	sample := Entry{Kind: "FailedMount", Source: "pod", Target: "app", Node: "node", Signature: "key:mode", Proof: "Ready x2", ResolvedAt: now.Add(-time.Hour)}
	q := Query{Kind: sample.Kind, Source: sample.Source, Target: sample.Target, Node: sample.Node, Signature: sample.Signature, At: now, ID: "self"}
	l := Library{}
	for _, id := range []string{"self", "future", "expired", "other", "simulated", "recent", "different", "best", "old", "unconfirmed", "other-kind"} {
		e := sample
		e.ID = id
		switch id {
		case "future":
			e.ResolvedAt = now
		case "expired":
			e.ResolvedAt = now.Add(-Window - time.Second)
		case "other":
			e.Signature = "key:host"
		case "other-kind":
			e.Kind = "FailedScheduling"
		case "simulated":
			e.Source = "simulated"
		case "different":
			e.Target = "xyz"
			e.Note = "manual"
		case "best":
			e.Action = "added mode"
			e.ResolvedAt = now.Add(-Window)
		case "old":
			e.ResolvedAt = now.Add(-time.Hour * 2)
		case "unconfirmed":
			e.ResolvedAt = time.Time{}
		}
		l.Entries = append(l.Entries, e)
	}
	got := l.Match(q)
	if got.Total != 4 || got.WithAction != 2 || len(got.Recent) != 3 || got.Recent[0].ID != "best" || got.Recent[1].ID != "recent" {
		t.Fatalf("%+v", got)
	}
	q.Signature = ""
	if l.Match(q).Total != 0 {
		t.Fatal("unrelated volume failure matched a named key")
	}
}
