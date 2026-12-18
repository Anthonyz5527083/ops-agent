package agent

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
	"github.com/Anthonyz5527083/ops-agent/internal/tools"
)

const DefaultInput = "服务实例状态待确认，请结合证据判断原因。"

// Target is configured by the CLI or server operator, never by an HTTP client.
type Target struct {
	Fix            fixtures.Root
	Mode           source.Mode
	Namespace, Pod string
	Kubectl        *source.Kubectl
	ClientGo       *source.ClientGo
}

// Prepare binds a fresh, per-request loop to its evidence source.
func (t Target) Prepare(l *Loop, input, caseID string) (*Session, error) {
	input, caseID = strings.TrimSpace(input), strings.TrimSpace(caseID)
	if t.Mode == "" {
		t.Mode = source.ModeFixture
	}
	reader, err := source.NewReader(t.Mode, t.Fix.Dir, t.Kubectl, t.ClientGo)
	if err != nil {
		return nil, err
	}
	l.Tools = tools.RegistryFrom(reader)
	l.SourceMode = string(t.Mode)
	if t.Mode.Live() {
		if caseID != "" {
			return nil, fmt.Errorf("cannot combine a fixture case with %s", t.Mode)
		}
		if t.Namespace == "" {
			t.Namespace = "default"
		}
		if err := source.ValidateTarget(t.Namespace, t.Pod); err != nil {
			return nil, err
		}
		l.FreePlan = true
		l.DefaultArgs = map[string]string{"pod": t.Pod, "namespace": t.Namespace}
	} else {
		if input == "" && caseID == "" {
			return nil, fmt.Errorf("need case or input")
		}
		cases, err := t.Fix.ListCases()
		if err != nil {
			return nil, err
		}
		if p, ok := l.Planner.(*OpenAIPlanner); ok && p.LegacyJSON {
			l.FreePlan = true
			l.AvailableCases = cases
		} else {
			caseID = fixtures.ResolveCase(input, caseID)
			l.LockCase = true
		}
		if (!l.FreePlan || caseID != "") && (!fixtures.ValidName(caseID) || !slices.Contains(cases, caseID)) {
			return nil, fmt.Errorf("cannot select fixture %q, specify a valid case", caseID)
		}
	}
	if input == "" {
		input = DefaultInput
	}
	return NewSession("", input, caseID), nil
}
