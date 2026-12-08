package tools

import (
	"fmt"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

type GetPodStatus struct {
	Fix fixtures.Root
}

func (t GetPodStatus) Name() string { return "get_pod_status" }
func (t GetPodStatus) Description() string {
	return "Deployment/Pod status summary from fixture (read-only; not live kubectl)"
}

func (t GetPodStatus) Run(args map[string]string) (string, error) {
	caseID := args["case"]
	if caseID == "" {
		caseID = args["case_id"]
	}
	if caseID == "" {
		return "", fmt.Errorf("get_pod_status: need case=")
	}
	return t.Fix.ReadFile(caseID, "pod_status.txt")
}
