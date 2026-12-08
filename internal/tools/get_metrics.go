package tools

import (
	"fmt"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

type GetMetrics struct {
	Fix fixtures.Root
}

func (t GetMetrics) Name() string { return "get_metrics" }
func (t GetMetrics) Description() string {
	return "simple CPU/memory snippet from fixture (read-only)"
}

func (t GetMetrics) Run(args map[string]string) (string, error) {
	caseID := args["case"]
	if caseID == "" {
		caseID = args["case_id"]
	}
	if caseID == "" {
		return "", fmt.Errorf("get_metrics: need case=")
	}
	s, err := t.Fix.ReadFile(caseID, "metrics.txt")
	if err != nil {
		return "no metrics fixture for this case", nil
	}
	return s, nil
}
