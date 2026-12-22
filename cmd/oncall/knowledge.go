package main

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Anthonyz5527083/ops-agent/internal/knowledge"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func sourceOf(c *Case) string {
	if strings.HasPrefix(c.Key, "pod/") {
		return "pod"
	}
	if strings.HasSuffix(c.Key, "/true") {
		return "simulated"
	}
	return "sensor"
}

func entry(c *Case) (knowledge.Entry, bool) {
	var e knowledge.Entry
	if c.State != "RECOVERED" || c.Verified < 2 {
		return e, false
	}
	at, proof := c.ResolvedAt, c.Proof
	legacy := at.IsZero()
	if legacy && len(c.History) > 0 {
		when, old, ok := strings.Cut(c.History[len(c.History)-1], "  RECOVERED · ")
		if !ok {
			return e, false
		}
		at, _ = time.Parse(time.RFC3339, when)
		proof = old
	}
	if at.IsZero() || proof == "" {
		return e, false
	}
	e = knowledge.Entry{ID: c.ID, Kind: c.Kind, Source: sourceOf(c), Target: c.Target, Node: c.Node, Signature: c.Signature,
		ResolvedAt: at, Seconds: max(int64(0), at.Unix()-c.First.Unix()), Proof: proof, Action: c.Action, Note: c.Note}
	// A v0.1 archive recorded the confirmed patch in history, not in a dedicated field.
	if legacy && c.Kind == "FailedMount" && c.Target == "sample" && c.TargetUID != "" && strings.Contains(proof, "mount-ok") {
		for _, row := range c.History {
			if strings.Contains(row, "  VERIFYING · 已补入 mode=safe · 配置版本 ") {
				e.Action = labAction
				e.Signature = "config-key:mode@demo-settings"
				break
			}
		}
	}
	return e, true
}

const labAction = "在 demo-settings 中补入 mode=safe，保留原有配置。"

func (b Book) library() knowledge.Library {
	lib := knowledge.Library{Version: knowledge.Version, Namespace: b.Namespace, Entries: []knowledge.Entry{}, Matches: map[string][]string{}}
	for _, c := range b.Cases {
		if e, ok := entry(c); ok {
			lib.Entries = append(lib.Entries, e)
		}
	}
	sort.SliceStable(lib.Entries, func(i, j int) bool { return lib.Entries[i].ResolvedAt.After(lib.Entries[j].ResolvedAt) })
	for _, c := range b.Cases {
		if c.closed() {
			continue
		}
		result := lib.Match(knowledge.Query{ID: c.ID, Source: sourceOf(c), Target: c.Target, Kind: c.Kind, Node: c.Node, Signature: c.Signature, At: c.First})
		for _, e := range result.Recent {
			lib.Matches[c.ID] = append(lib.Matches[c.ID], e.ID)
		}
	}
	return lib
}

func (d *Desk) knowledgeJSON() ([]byte, error) {
	d.mu.RLock()
	snapshot := d.public
	d.mu.RUnlock()
	var b Book
	if err := json.Unmarshal(snapshot, &b); err != nil {
		return nil, err
	}
	return json.Marshal(b.library())
}

// Only a separate curator can patch the notes ConfigMap. The collector has get
// access. Blank annotations are ignored; a single "-" explicitly retracts a note.
func (d *Desk) readNotes(ctx context.Context) bool {
	cm, err := d.K.ConfigMaps(d.Namespace).Get(ctx, "opsdesk-notes", meta.GetOptions{})
	if err != nil {
		return false
	}
	ok := true
	for _, c := range d.Cases {
		value, present := cm.Data[c.ID]
		if !present {
			continue
		}
		if _, verified := entry(c); !verified {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" || utf8.RuneCountInString(value) > 300 || strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
			ok = false
			continue
		}
		if value == "-" {
			value = ""
		}
		if value != c.Note {
			c.Note = value
			d.dirty = true
		}
	}
	return ok
}
