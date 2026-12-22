// Package knowledge ranks past recoveries. Notes and matches are display-only.
package knowledge

import (
	"sort"
	"strings"
	"time"
)

const Window = 30 * 24 * time.Hour
const Version = 1

// Entry is deliberately separate from the private case archive: no UID, plan,
// raw event, application log or decision is part of the export.
type Entry struct {
	ID, Kind, Source, Target, Node string
	Signature                      string `json:",omitempty"`
	Action                         string `json:",omitempty"`
	Note                           string `json:",omitempty"`
	Proof                          string
	ResolvedAt                     time.Time
	Seconds                        int64
}
type Library struct {
	Version   int
	Namespace string
	Entries   []Entry
	Matches   map[string][]string `json:",omitempty"`
}
type Query struct {
	ID, Kind, Source, Target, Node, Signature string
	At                                        time.Time
}
type Result struct {
	Total      int
	WithAction int
	Recent     []Entry
}

// Match prefers the same failure signature and target. A count is per case,
// never the event series count. Only earlier, verified outcomes enter Entries.
func (l Library) Match(q Query) Result {
	type hit struct {
		rank int
		item Entry
	}
	var hits []hit
	var out Result
	for _, e := range l.Entries {
		if e.ID == "" || e.ID == q.ID || e.Kind != q.Kind || e.Source != q.Source || e.ResolvedAt.IsZero() || !e.ResolvedAt.Before(q.At) || q.At.Sub(e.ResolvedAt) > Window {
			continue
		}
		if strings.TrimSpace(e.Proof) == "" || e.Signature != q.Signature || (e.Kind == "FailedMount" && e.Signature == "") {
			continue
		}
		rank := 0
		if e.Signature != "" && e.Signature == q.Signature {
			rank += 8
		}
		if e.Target != "" && e.Target == q.Target {
			rank += 4
		}
		if e.Action != "" || e.Note != "" {
			rank += 2
			out.WithAction++
		}
		if e.Node != "" && e.Node == q.Node {
			rank++
		}
		hits = append(hits, hit{rank, e})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].rank != hits[j].rank {
			return hits[i].rank > hits[j].rank
		}
		return hits[i].item.ResolvedAt.After(hits[j].item.ResolvedAt)
	})
	out.Total = len(hits)
	for _, h := range hits[:min(len(hits), 3)] {
		out.Recent = append(out.Recent, h.item)
	}
	return out
}
