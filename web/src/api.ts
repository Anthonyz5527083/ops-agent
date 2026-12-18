import type { EvalReport, Meta, RunResult, Session, SessionSummary } from './types'
import { demoEval, demoMeta, demoRun, demoSession, demoSessions } from './demo/demo'

export type Mode = 'live' | 'demo'

async function getJSON<T>(url: string): Promise<T> {
  const res = await fetch(url)
  const body = await res.json().catch(() => null)
  if (!res.ok) {
    const msg = body && typeof body.error === 'string' ? body.error : 'HTTP ' + res.status
    throw new Error(msg)
  }
  return body as T
}

export async function loadMeta(): Promise<{ mode: Mode; meta: Meta }> {
  try {
    const meta = await getJSON<Meta>('/api/meta')
    return { mode: 'live', meta }
  } catch {
    return { mode: 'demo', meta: demoMeta() }
  }
}

export async function runDiagnosis(mode: Mode, input: string, caseID: string, record = false): Promise<RunResult> {
  if (mode === 'demo') return demoRun(input, caseID)
  const res = await fetch('/api/run', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ input, case: caseID, record }),
  })
  const body = await res.json().catch(() => null)
  if (!res.ok) {
    const msg = body && typeof body.error === 'string' ? body.error : 'HTTP ' + res.status
    throw new Error(msg)
  }
  return body as RunResult
}

export async function listSessions(mode: Mode): Promise<SessionSummary[]> {
  if (mode === 'demo') return demoSessions()
  return getJSON<SessionSummary[]>('/api/sessions')
}

export async function getSession(mode: Mode, id: string): Promise<Session> {
  if (mode === 'demo') return demoSession(id)
  return getJSON<Session>('/api/sessions/' + encodeURIComponent(id))
}

export async function runEval(mode: Mode): Promise<EvalReport> {
  if (mode === 'demo') return demoEval()
  return getJSON<EvalReport>('/api/eval')
}
