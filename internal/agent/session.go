package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Session is persisted investigation state.
type Session struct {
	FallbackSteps []int          `json:"fallback_steps,omitempty"`
	ModelUsage    []ModelUsage   `json:"model_usage,omitempty"`
	ID            string         `json:"id"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	UserInput     string         `json:"user_input"`
	CaseID        string         `json:"case_id"`
	SourceMode    string         `json:"source_mode,omitempty"`
	LearnedPath   string         `json:"learned_path,omitempty"`
	Hypotheses    []string       `json:"hypotheses"`
	ToolsCalled   []string       `json:"tools_called"`
	FailCounts    map[string]int `json:"fail_counts"`
	History       []Observation  `json:"history"`
	FinalAnswer   string         `json:"final_answer,omitempty"`
	FinalCause    string         `json:"final_cause,omitempty"`
	Diagnosis     Diagnosis      `json:"diagnosis,omitempty"`
	Evidence      []Evidence     `json:"evidence,omitempty"`
	Commands      []string       `json:"commands,omitempty"`
	Exhausted     bool           `json:"exhausted,omitempty"`
	StepsUsed     int            `json:"steps_used"`
	Retried       bool           `json:"retried"`
}

// Store writes sessions as JSON under Dir.
type Store struct {
	Dir string
}

func NewStore(dir string) *Store {
	return &Store{Dir: dir}
}

func (s *Store) path(id string) string {
	return filepath.Join(s.Dir, id+".json")
}

func (s *Store) Save(sess *Session) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	sess.UpdatedAt = time.Now()
	b, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path(sess.ID) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path(sess.ID))
}

func (s *Store) Load(id string) (*Session, error) {
	b, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal(b, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

func NewSession(id, input, caseID string) *Session {
	now := time.Now()
	if id == "" {
		id = fmt.Sprintf("sess-%d", now.UnixNano())
	}
	return &Session{
		ID:         id,
		CreatedAt:  now,
		UpdatedAt:  now,
		UserInput:  input,
		CaseID:     caseID,
		FailCounts: map[string]int{},
	}
}
