package tools

import (
	"fmt"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

type GetEvents struct {
	Fix fixtures.Root
}

func (t GetEvents) Name() string { return "get_events" }
func (t GetEvents) Description() string {
	return "return canned kubectl-like Warning/Normal events for a fixture case (read-only)"
}

func (t GetEvents) Run(args map[string]string) (string, error) {
	caseID := args["case"]
	if caseID == "" {
		caseID = args["case_id"]
	}
	if caseID == "" {
		return "", fmt.Errorf("get_events: need case=")
	}
	return t.Fix.ReadFile(caseID, "events.txt")
}
