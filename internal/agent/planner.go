package agent

import "context"

// Step is one planner decision.
type Step struct {
	Fallback bool
	// Kind is "tool_call" or "answer".
	Kind string
	// Tool + Args used when Kind == tool_call.
	Tool string
	Args map[string]string
	// Remaining parameterless calls in a validated model response. The loop
	// records them in order, charging one step for each observation.
	FollowingTools []string
	Usage          *ModelUsage
	// Answer used when Kind == answer.
	Answer string
	// Cause is a short likely-cause line for eval matching.
	Cause string
	// Scripted demo answers and exhausted sessions have no diagnosis code.
	Diagnosis Diagnosis
	Evidence  []Evidence
	// Commands are suggested follow-up kubectl/read commands (never applied).
	Commands []string
}

// Observation is what came back from the last tool call.
type Observation struct {
	Tool    string
	Args    map[string]string
	Output  string
	Err     string
	Attempt int
}

// PlanInput is everything the planner sees each turn.
type PlanInput struct {
	UserInput   string
	CaseID      string
	History     []Observation
	Hypotheses  []string
	ToolsCalled []string
	FailCounts  map[string]int
	MaxSteps    int
	StepIndex   int
	ToolNames   []string
	// FreePlan: model chooses tools from observations; stub sequence only as fallback for known cases.
	FreePlan bool
	// SourceMode is "fixture", "kubectl" or "client-go".
	SourceMode string
	// AvailableCases lists fixture ids when source is fixture.
	AvailableCases []string
	// Defaults are locator hints (case/pod/namespace) from the CLI.
	Defaults map[string]string
}

// ModelUsage records response metadata without storing any provider messages.
type ModelUsage struct {
	Model            string `json:"model"`
	Fingerprint      string `json:"system_fingerprint,omitempty"`
	CacheHits        int    `json:"prompt_cache_hit_tokens,omitempty"`
	ToolCalls        int    `json:"tool_calls"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
}

// Planner decides the next step.
type Planner interface {
	Plan(ctx context.Context, in PlanInput) (Step, error)
}
