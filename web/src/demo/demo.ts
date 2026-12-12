import raw from './sessions.json'
import { normalizeHistory } from '../types'
import type { CaseInfo, EvalCaseBrief, EvalReport, Meta, RunResult, Session, SessionSummary, ToolInfo } from '../types'
import cases from '../../../testdata/eval/cases.json'

const fixtureText = import.meta.glob<string>('./fixtures/*/*.txt', { query: '?raw', import: 'default', eager: true })
const fixtureLog = import.meta.glob<string>('./fixtures/*/*.log', { query: '?raw', import: 'default', eager: true })

interface DemoRecord {
  source: string
  session: Session
}

const records = raw as unknown as DemoRecord[]

export function demoSource(id: string): string {
  const r = records.find((x) => x.session.id === id)
  return r ? r.source : ''
}

// Tool descriptions copied from internal/tools/*.go.
const demoTools: ToolInfo[] = [
  { name: 'get_pod_status', description: 'Deployment/Pod status summary from fixture (read-only; not live kubectl)' },
  { name: 'get_events', description: 'return canned kubectl-like Warning/Normal events for a fixture case (read-only)' },
  { name: 'read_log', description: 'read a pod/container log snippet for a fixture case (read-only)' },
  { name: 'grep_error', description: 'extract known error keywords from a log/events text or fixture case (read-only)' },
  { name: 'get_metrics', description: 'simple CPU/memory snippet from fixture (read-only)' },
]

const order = ['crashloop', 'imagepull', 'oom', 'pending', 'authfail']

// Defaults used by "ops-agent run -case <id>".
const defaults: Record<string, string> = {
  crashloop: 'payment-api CrashLoopBackOff, configmap maybe missing',
  imagepull: 'checkout ImagePullBackOff Failed to pull image',
  oom: 'batch-worker OOMKilled exit 137',
  pending: 'ml-train Pending FailedScheduling Insufficient cpu',
  authfail: 'orders-gateway 401 Unauthorized Forbidden secret',
}

function demoCases(): CaseInfo[] {
  const byCase = new Map<string, CaseInfo>()
  for (const [path, text] of Object.entries({ ...fixtureText, ...fixtureLog })) {
    const parts = path.split('/')
    const id = parts[parts.length - 2]
    const name = parts[parts.length - 1]
    const c = byCase.get(id) ?? { id, default_input: defaults[id] ?? id, files: {} }
    c.files[name] = text
    byCase.set(id, c)
  }
  return [...byCase.values()].sort((a, b) => order.indexOf(a.id) - order.indexOf(b.id))
}

export function demoMeta(): Meta {
  const evalCases = (cases as { id: string; input: string; case: string }[]).map<EvalCaseBrief>((c) => ({
    id: c.id,
    input: c.input,
    case: c.case,
  }))
  return { planner: 'stub', max_steps: 8, tools: demoTools, cases: demoCases(), eval_cases: evalCases }
}

// Mirrors fixtures.ResolveCase in internal/fixtures/loader.go.
export function resolveCase(input: string, explicit: string): string {
  if (explicit !== '') return explicit
  const low = input.toLowerCase()
  const has = (...xs: string[]) => xs.some((x) => low.includes(x))
  if (has('crashloop', 'crash loop', 'back-off restarting') || (low.includes('configmap') && low.includes('missing'))) return 'crashloop'
  if (has('imagepull', 'errimagepull', 'pull access denied', 'manifest unknown')) return 'imagepull'
  if (has('oom', 'oomkilled', 'out of memory', 'memory limit')) return 'oom'
  if (has('pending', 'unschedulable', 'insufficient cpu', 'no nodes')) return 'pending'
  if (has('unauthorized', '401', 'forbidden', 'rbac', 'auth')) return 'authfail'
  return 'crashloop'
}

function preview(s: string, n: number): string {
  s = s.replaceAll('\n', ' ')
  return s.length <= n ? s : s.slice(0, n) + '...'
}

// Rebuilds the CLI trace lines from the recorded history.
function traceOf(s: Session): string[] {
  const lines: string[] = []
  normalizeHistory(s.history).forEach((o, i) => {
    lines.push('step ' + (i + 1) + ': tool_call ' + o.tool)
    if (o.err !== '') lines.push('  error: ' + o.err + ' (attempt ' + o.attempt + ')')
    else lines.push('  ok, ' + preview(o.output, 80))
  })
  if (s.final_answer) lines.push('step ' + s.steps_used + ': answer')
  return lines
}

export function demoRun(input: string, explicit: string): RunResult {
  const text = input.trim() !== '' ? input.trim() : defaults[explicit] ?? explicit
  const caseID = resolveCase(text, explicit)
  const rec = records.find((r) => r.session.case_id === caseID)
  if (!rec) throw new Error('演示数据里没有 ' + caseID + ' 的记录')
  const s: Session = rec.session
  return { case: caseID, session: s, answer: '', cause: s.final_cause ?? '', trace: traceOf(s) }
}

export function demoSessions(): SessionSummary[] {
  return records
    .map((r) => ({
      id: r.session.id,
      created_at: r.session.created_at,
      user_input: r.session.user_input,
      case_id: r.session.case_id,
      final_cause: r.session.final_cause,
      steps_used: r.session.steps_used,
      retried: r.session.retried,
    }))
    .sort((a, b) => b.created_at.localeCompare(a.created_at))
}

export function demoSession(id: string): Session {
  const r = records.find((x) => x.session.id === id)
  if (!r) throw new Error('session not found')
  return r.session
}

export function demoEval(): EvalReport {
  throw new Error('演示模式下没有评测结果，启动后端后可以运行评测')
}
