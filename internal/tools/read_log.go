package tools

import (
	"fmt"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

type ReadLog struct {
	Fix fixtures.Root
}

func (t ReadLog) Name() string { return "read_log" }
func (t ReadLog) Description() string {
	return "read a pod/container log snippet for a fixture case (read-only)"
}

func (t ReadLog) Run(args map[string]string) (string, error) {
	caseID := args["case"]
	if caseID == "" {
		caseID = args["case_id"]
	}
	if caseID == "" {
		return "", fmt.Errorf("read_log: need case= or case_id=")
	}
	path := args["path"]
	name := "app.log"
	if path != "" {
		// only allow basename under the case dir
		base := path
		if i := strings.LastIndex(path, "/"); i >= 0 {
			base = path[i+1:]
		}
		if base != "" {
			name = base
		}
	}
	return t.Fix.ReadFile(caseID, name)
}
