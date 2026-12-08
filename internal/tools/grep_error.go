package tools

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
)

var knownPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)CrashLoopBackOff`),
	regexp.MustCompile(`(?i)ImagePullBackOff`),
	regexp.MustCompile(`(?i)ErrImagePull`),
	regexp.MustCompile(`(?i)OOMKilled`),
	regexp.MustCompile(`(?i)OutOfMemory`),
	regexp.MustCompile(`(?i)Back-off restarting failed container`),
	regexp.MustCompile(`(?i)Failed to pull image`),
	regexp.MustCompile(`(?i)pull access denied`),
	regexp.MustCompile(`(?i)manifest unknown`),
	regexp.MustCompile(`(?i)Insufficient (cpu|memory)`),
	regexp.MustCompile(`(?i)0/\d+ nodes are available`),
	regexp.MustCompile(`(?i)Unauthorized|401|Forbidden|403`),
	regexp.MustCompile(`(?i)configmap ["']?[\w-]+["']? not found`),
	regexp.MustCompile(`(?i)secret ["']?[\w-]+["']? not found`),
	regexp.MustCompile(`(?i)connection refused`),
	regexp.MustCompile(`(?i)timeout|deadline exceeded`),
	regexp.MustCompile(`(?i)exit code \d+`),
}

type GrepError struct {
	Fix fixtures.Root
}

func (t GrepError) Name() string { return "grep_error" }
func (t GrepError) Description() string {
	return "extract known error keywords from a log/events text or fixture case (read-only)"
}

func (t GrepError) Run(args map[string]string) (string, error) {
	text := args["text"]
	if text == "" {
		caseID := args["case"]
		if caseID == "" {
			caseID = args["case_id"]
		}
		if caseID == "" {
			return "", fmt.Errorf("grep_error: need text= or case=")
		}
		// concatenate available fixture files
		var parts []string
		for _, name := range []string{"app.log", "events.txt", "pod_status.txt"} {
			if s, err := t.Fix.ReadFile(caseID, name); err == nil {
				parts = append(parts, s)
			}
		}
		if len(parts) == 0 {
			return "", fmt.Errorf("grep_error: no fixture text for case %s", caseID)
		}
		text = strings.Join(parts, "\n")
	}

	seen := map[string]bool{}
	var hits []string
	for _, re := range knownPatterns {
		m := re.FindString(text)
		if m == "" {
			continue
		}
		key := strings.ToLower(m)
		if seen[key] {
			continue
		}
		seen[key] = true
		hits = append(hits, m)
	}
	if len(hits) == 0 {
		return "no known error keywords matched", nil
	}
	return "matched:\n- " + strings.Join(hits, "\n- "), nil
}
