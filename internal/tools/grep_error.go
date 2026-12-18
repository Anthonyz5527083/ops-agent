package tools

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/Anthonyz5527083/ops-agent/internal/fixtures"
	"github.com/Anthonyz5527083/ops-agent/internal/source"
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
	Src source.Reader
	Fix fixtures.Root
}

func (t GrepError) Name() string { return "grep_error" }
func (t GrepError) Description() string {
	return "extract known error keywords from text= or from status/events/logs for case=/pod=; read-only"
}

func (t GrepError) Run(args map[string]string) (string, error) {
	text := args["text"]
	if text == "" {
		src := resolveSrc(t.Src, t.Fix)
		q := source.QueryFromArgs(args)
		var parts []string
		if s, err := src.Log(q); err == nil {
			parts = append(parts, s)
		}
		if s, err := src.Events(q); err == nil {
			parts = append(parts, s)
		}
		if s, err := src.PodStatus(q); err == nil {
			parts = append(parts, s)
		}
		if len(parts) == 0 {
			if q.Case == "" && q.Pod == "" {
				return "", fmt.Errorf("grep_error: need text= or case= or pod=")
			}
			return "", fmt.Errorf("grep_error: no text available for query")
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
