package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Anthonyz5527083/ops-agent/internal/agent"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
)

func TestClientGoOptInAndLiveDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	t.Setenv("KUBECONFIG", path)
	t.Setenv("OPS_AGENT_LLM", "deepseek")
	t.Setenv("DEEPSEEK_API_KEY", "fake")
	config := `apiVersion: v1
kind: Config
clusters:
- name: test
  cluster:
    server: https://127.0.0.1:1
contexts:
- name: test
  context:
    cluster: test
    user: test
current-context: test
users:
- name: test
  user: {}
`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	target, planner, _, err := configure("client-go", "test", "app", "", "auto")
	if _, ok := planner.(agent.RulesPlanner); err != nil || !ok || target.Mode != source.ModeClientGo || target.ClientGo == nil {
		t.Fatalf("target=%s planner=%T err=%v", target.Mode, planner, err)
	}
	if _, err := target.Prepare(&agent.Loop{}, "", "oom"); err == nil {
		t.Fatal("accepted fixture case for live target")
	}
	if _, _, _, err := configure("client-go", "test", "../other", "", "auto"); err == nil {
		t.Fatal("accepted bad pod")
	}
	if cmdRun([]string{"-timeout=0"}) != 2 || cmdServe([]string{"-max-inflight=0"}) != 2 {
		t.Fatal("accepted invalid service limits")
	}
}
