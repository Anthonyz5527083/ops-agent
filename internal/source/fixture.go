package source

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

// Fixture reads testdata/fixtures/<case>/ files.
type Fixture struct {
	Dir string
}

func NewFixture(dir string) *Fixture {
	if dir == "" {
		dir = filepath.Join("testdata", "fixtures")
	}
	return &Fixture{Dir: dir}
}

func (f *Fixture) Mode() Mode { return ModeFixture }

func (f *Fixture) caseDir(caseID string) string {
	return filepath.Join(f.Dir, caseID)
}

func (f *Fixture) readFile(caseID, name string) (string, error) {
	if caseID == "" {
		return "", fmt.Errorf("fixture: need case=")
	}
	if !fixtures.ValidName(caseID) || strings.Contains(caseID, "..") {
		return "", fmt.Errorf("fixture: bad case %q", caseID)
	}
	if !fixtures.ValidName(name) {
		return "", fmt.Errorf("fixture: invalid file name")
	}
	p := filepath.Join(f.caseDir(caseID), name)
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("fixture %s/%s: %w", caseID, name, err)
	}
	return string(b), nil
}

func (f *Fixture) PodStatus(_ context.Context, q Query) (string, error) {
	return f.readFile(q.Case, "pod_status.txt")
}

func (f *Fixture) Events(_ context.Context, q Query) (string, error) {
	return f.readFile(q.Case, "events.txt")
}

func (f *Fixture) Log(_ context.Context, q Query) (string, error) {
	name := "app.log"
	if q.Path != "" {
		base := q.Path
		if i := strings.LastIndex(q.Path, "/"); i >= 0 {
			base = q.Path[i+1:]
		}
		if base != "" {
			name = base
		}
	}
	return f.readFile(q.Case, name)
}

func (f *Fixture) Metrics(_ context.Context, q Query) (string, error) {
	return f.readFile(q.Case, "metrics.txt")
}

// ListCases returns fixture folder names.
func (f *Fixture) ListCases() ([]string, error) {
	entries, err := os.ReadDir(f.Dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
	}
	return out, nil
}
