package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// LearnedMeta is stored beside captured evidence under data/learned/<id>/.
type LearnedMeta struct {
	ID         string            `json:"id"`
	CreatedAt  time.Time         `json:"created_at"`
	UserInput  string            `json:"user_input"`
	CaseID     string            `json:"case_id,omitempty"`
	SourceMode string            `json:"source_mode,omitempty"`
	Cause      string            `json:"cause,omitempty"`
	Answer     string            `json:"answer,omitempty"`
	Commands   []string          `json:"commands,omitempty"`
	Tools      []string          `json:"tools,omitempty"`
	SessionID  string            `json:"session_id,omitempty"`
	Files      map[string]string `json:"files,omitempty"`
}

var nonSlug = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// RecordLearned writes evidence from a finished session into dir/<id>/.
// It never writes under testdata/fixtures.
func RecordLearned(dir string, sess *Session) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("record: empty dir")
	}
	if sess == nil {
		return "", fmt.Errorf("record: nil session")
	}
	clean := filepath.Clean(dir)
	if strings.Contains(clean, "testdata"+string(filepath.Separator)+"fixtures") {
		return "", fmt.Errorf("record: refusing to write into testdata/fixtures")
	}

	files := map[string]string{}
	for _, obs := range sess.History {
		if obs.Err != "" || strings.TrimSpace(obs.Output) == "" {
			continue
		}
		switch obs.Tool {
		case "get_pod_status":
			files["pod_status.txt"] = obs.Output
		case "get_events":
			files["events.txt"] = obs.Output
		case "read_log":
			files["app.log"] = obs.Output
		case "get_metrics":
			files["metrics.txt"] = obs.Output
		}
	}

	if err := os.MkdirAll(clean, 0o700); err != nil {
		return "", err
	}
	// Concurrent HTTP runs can share a slug and second. Never mix their evidence.
	outDir, err := os.MkdirTemp(clean, time.Now().Format("20060102-150405")+"-*-"+slugFrom(sess))
	if err != nil {
		return "", err
	}
	id := filepath.Base(outDir)

	written := map[string]string{}
	for name, body := range files {
		p := filepath.Join(outDir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			return "", err
		}
		written[name] = name
	}

	meta := LearnedMeta{
		ID:         id,
		CreatedAt:  time.Now(),
		UserInput:  sess.UserInput,
		CaseID:     sess.CaseID,
		SourceMode: sess.SourceMode,
		Cause:      sess.FinalCause,
		Answer:     sess.FinalAnswer,
		Commands:   sess.Commands,
		Tools:      append([]string{}, sess.ToolsCalled...),
		SessionID:  sess.ID,
		Files:      written,
	}
	b, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(outDir, "meta.json"), b, 0o600); err != nil {
		return "", err
	}
	return outDir, nil
}

func slugFrom(sess *Session) string {
	base := sess.CaseID
	if base == "" {
		base = sess.UserInput
	}
	if base == "" {
		base = "case"
	}
	base = strings.ToLower(base)
	base = nonSlug.ReplaceAllString(base, "-")
	base = strings.Trim(base, "-")
	if len(base) > 40 {
		base = base[:40]
	}
	if base == "" {
		base = "case"
	}
	return base
}
