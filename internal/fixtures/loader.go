package fixtures

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Root is the fixtures directory (testdata/fixtures by default).
type Root struct {
	Dir string
}

func DefaultRoot() Root {
	return Root{Dir: filepath.Join("testdata", "fixtures")}
}

func (r Root) CaseDir(caseID string) string {
	return filepath.Join(r.Dir, caseID)
}

// ValidName permits one local component. Fixture trees must be trusted.
func ValidName(s string) bool {
	return filepath.IsLocal(s) && s != "." && !strings.ContainsAny(s, "/\\:\x00")
}

func (r Root) ReadFile(caseID, name string) (string, error) {
	if !ValidName(caseID) || !ValidName(name) {
		return "", fmt.Errorf("invalid fixture name")
	}
	p := filepath.Join(r.CaseDir(caseID), name)
	b, err := os.ReadFile(p)
	if err != nil {
		return "", fmt.Errorf("fixture %s/%s: %w", caseID, name, err)
	}
	return string(b), nil
}

func (r Root) ListCases() ([]string, error) {
	entries, err := os.ReadDir(r.Dir)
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

// ResolveCase picks a fixture folder from free-text input or an explicit id.
func ResolveCase(input, explicit string) string {
	if explicit != "" {
		return explicit
	}
	low := strings.ToLower(input)
	switch {
	case strings.Contains(low, "crashloop") || strings.Contains(low, "crash loop") ||
		strings.Contains(low, "back-off restarting") || strings.Contains(low, "configmap") && strings.Contains(low, "missing"):
		return "crashloop"
	case strings.Contains(low, "imagepull") || strings.Contains(low, "errimagepull") ||
		strings.Contains(low, "pull access denied") || strings.Contains(low, "manifest unknown"):
		return "imagepull"
	case strings.Contains(low, "oom") || strings.Contains(low, "oomkilled") ||
		strings.Contains(low, "out of memory") || strings.Contains(low, "memory limit"):
		return "oom"
	case strings.Contains(low, "pending") || strings.Contains(low, "unschedulable") ||
		strings.Contains(low, "insufficient cpu") || strings.Contains(low, "no nodes"):
		return "pending"
	case strings.Contains(low, "unauthorized") || strings.Contains(low, "401") ||
		strings.Contains(low, "forbidden") || strings.Contains(low, "rbac") ||
		strings.Contains(low, "auth"):
		return "authfail"
	default:
		return ""
	}
}
