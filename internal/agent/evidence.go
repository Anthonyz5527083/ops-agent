package agent

import (
	"fmt"
	"strings"
)

// Diagnosis is the machine-readable verdict. An empty code means no verdict.
type Diagnosis string

const (
	ConfigMissing   Diagnosis = "config_missing"
	ImagePullFailed Diagnosis = "image_pull_failed"
	OOMKilled       Diagnosis = "oom_killed"
	InsufficientCPU Diagnosis = "insufficient_cpu"
	SecretForbidden Diagnosis = "secret_forbidden"
	Unknown         Diagnosis = "unknown"
)

func (d Diagnosis) Valid() bool {
	switch d {
	case ConfigMissing, ImagePullFailed, OOMKilled, InsufficientCPU, SecretForbidden, Unknown:
		return true
	}
	return false
}

// Reference points to a one-based observation and a one-based physical line.
// Only the host may supply the source and the quoted text.
type Reference struct {
	Observation int `json:"observation"`
	Line        int `json:"line"`
}

type Evidence struct {
	Reference
	Tool  string `json:"tool"`
	Quote string `json:"quote"`
}

// VisibleLines returns the complete lines the model can cite.
// The prompt and the resolver share one window. Never complete a citation
// using an unseen suffix or expose local paths from tool errors.
func VisibleLines(o Observation) []string {
	if o.Err != "" || o.Output == "" {
		return nil
	}
	const limit = 1200
	s := o.Output
	if len(s) > limit {
		end := strings.LastIndexByte(s[:limit], '\n')
		if end < 0 {
			return nil
		}
		// Keep the newline for CRLF normalization at the cutoff.
		s = s[:end+1]
	}
	return strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}

func groundedAnswer(history []Observation, code Diagnosis, cause, answer string, refs []Reference) (Step, error) {
	if !code.Valid() {
		return Step{}, fmt.Errorf("invalid final diagnosis: missing or unsupported code")
	}
	if strings.TrimSpace(answer) == "" || strings.TrimSpace(cause) == "" {
		return Step{}, fmt.Errorf("invalid final diagnosis: empty answer or cause")
	}
	if code != Unknown && len(refs) == 0 {
		return Step{}, fmt.Errorf("diagnosis requires cited evidence")
	}
	if len(refs) > 5 {
		return Step{}, fmt.Errorf("too many evidence references")
	}
	s := Step{Kind: "answer", Diagnosis: code, Cause: cause, Answer: answer}
	if code == Unknown {
		s.Cause = "unknown"
	}
	seen := make(map[Reference]bool)
	for _, ref := range refs {
		if ref.Observation < 1 || ref.Observation > len(history) || seen[ref] {
			return Step{}, fmt.Errorf("invalid or duplicate evidence reference %v", ref)
		}
		seen[ref] = true
		o := history[ref.Observation-1]
		lines := VisibleLines(o)
		if ref.Line < 1 || ref.Line > len(lines) || strings.TrimSpace(lines[ref.Line-1]) == "" {
			return Step{}, fmt.Errorf("evidence line unavailable at %v", ref)
		}
		s.Evidence = append(s.Evidence, Evidence{Reference: ref, Tool: o.Tool, Quote: lines[ref.Line-1]})
	}
	return s, nil
}
