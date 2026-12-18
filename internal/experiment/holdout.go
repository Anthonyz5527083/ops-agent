// Package experiment compares the evidence available to a fixed model.
package experiment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/eval"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

const HoldoutPath = "testdata/holdout/v1.json"
const Digest = "0ebcf47dd108083839c15365ff3b83a3dbace21697bcda7a300b11ddbab43a43"

type incident struct {
	ID       string               `json:"id"`
	Input    string               `json:"input"`
	Status   string               `json:"status"`
	Events   string               `json:"events"`
	Log      string               `json:"log"`
	Expected agent.Diagnosis      `json:"expected"`
	Support  []eval.EvidenceCheck `json:"support"`
}

// Snapshot tools are immutable and carry only the three raw observations.
// Neither the identifier nor grading fields enter the registry.
type snapshotTool struct{ name, output string }

func (s snapshotTool) Name() string                                           { return s.name }
func (s snapshotTool) Description() string                                    { return s.name }
func (s snapshotTool) Run(context.Context, map[string]string) (string, error) { return s.output, nil }
func (c incident) sources() []tools.Tool {
	return []tools.Tool{
		snapshotTool{"get_pod_status", c.Status},
		snapshotTool{"get_events", c.Events},
		snapshotTool{"read_log", c.Log},
	}
}

func load(path string) ([]incident, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != Digest {
		return nil, fmt.Errorf("holdout v1 checksum mismatch")
	}
	var cases []incident
	if err := json.Unmarshal(raw, &cases); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, c := range cases {
		if c.ID == "" || seen[c.ID] || c.Input == "" || !c.Expected.Valid() || c.Expected != agent.Unknown && len(c.Support) == 0 {
			return nil, fmt.Errorf("invalid holdout case %q", c.ID)
		}
		seen[c.ID] = true
		reg := tools.NewRegistry(c.sources()...)
		for _, check := range c.Support {
			out, err := reg.Call(context.Background(), check.Tool, nil)
			if err != nil || check.Contains == "" || !strings.Contains(out, check.Contains) {
				return nil, fmt.Errorf("%s: invalid citation target", c.ID)
			}
		}
	}
	return cases, nil
}
