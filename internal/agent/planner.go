package agent

import "context"

// Step is one planner decision.
type Step struct {
	// Kind is "tool_call" or "answer".
	Kind string
	// Tool + Args used when Kind == tool_call.
	Tool string
	Args map[string]string
	// Answer used when Kind == answer.
	Answer string
	// Cause is a short likely-cause line for eval matching.
	Cause string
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
	// SourceMode is "fixture" or "kubectl".
	SourceMode string
	// AvailableCases lists fixture ids when source is fixture.
	AvailableCases []string
	// Defaults are locator hints (case/pod/namespace) from the CLI.
	Defaults map[string]string
}

// Planner decides the next step. Stub is default; OpenAI is optional.
type Planner interface {
	Plan(ctx context.Context, in PlanInput) (Step, error)
}
