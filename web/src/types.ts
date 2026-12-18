export interface Observation {
  tool: string
  args: Record<string, string>
  output: string
  err: string
  attempt: number
}

export interface Session {
  id: string
  created_at: string
  updated_at: string
  user_input: string
  case_id: string
  hypotheses: string[] | null
  tools_called: string[] | null
  fail_counts: Record<string, number> | null
  history: RawObservation[] | null
  diagnosis?: string
  evidence?: { observation: number; line: number; tool: string; quote: string }[]
  fallback_steps?: number[]
  learned_path?: string
  source_mode?: string
  final_answer?: string
  final_cause?: string
  commands?: string[]
  steps_used: number
  retried: boolean
}

// Observation has no json tags in Go, so saved sessions use capitalised keys.
export interface RawObservation {
  Tool?: string
  Args?: Record<string, string> | null
  Output?: string
  Err?: string
  Attempt?: number
  tool?: string
  args?: Record<string, string> | null
  output?: string
  err?: string
  attempt?: number
}

export interface RunResult {
  case: string
  session: Session
  answer: string
  cause: string
  trace: string[]
}

export interface ToolInfo {
  name: string
  description: string
}

export interface CaseInfo {
  id: string
  default_input: string
  files: Record<string, string>
}

export interface EvalCaseBrief {
  id: string
  input: string
  case: string
}

export interface Meta {
  source?: string
  pod?: string
  namespace?: string
  learned_dir?: string
  planner: string
  max_steps: number
  tools: ToolInfo[]
  cases: CaseInfo[]
  eval_cases: EvalCaseBrief[]
}

export interface SessionSummary {
  id: string
  created_at: string
  user_input: string
  case_id: string
  final_cause?: string
  steps_used: number
  retried: boolean
}

export interface EvalRow {
  id: string
  ok: boolean
  tool_hit: number
  cause_hit: boolean
  steps: number
  retried: boolean
  missing_tools: string[]
  cause: string
  err?: string
}

export interface EvalReport {
  total: number
  tool_hit_rate: number
  cause_hit_rate: number
  avg_steps: number
  retry_example: string
  planner: string
  results: EvalRow[]
  text: string
}

export function normalizeHistory(h: RawObservation[] | null | undefined): Observation[] {
  if (!h) return []
  return h.map((o) => ({
    tool: o.Tool ?? o.tool ?? '',
    args: o.Args ?? o.args ?? {},
    output: o.Output ?? o.output ?? '',
    err: o.Err ?? o.err ?? '',
    attempt: o.Attempt ?? o.attempt ?? 1,
  }))
}

// Same layout as the CLI's final output (formatFinal in internal/agent/loop.go).
export function formatFinal(sess: Session): string {
  let out = sess.final_answer ?? ''
  const cause = sess.final_cause ?? ''
  if (cause !== '' && !out.includes(cause)) {
    out += '\n\nlikely cause: ' + cause
  }
  const cmds = sess.commands ?? []
  if (cmds.length > 0) {
    out += '\n'
    for (const c of cmds) out += '  $ ' + c + '\n'
  }
  return out
}
