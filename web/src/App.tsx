import { useEffect, useMemo, useRef, useState } from 'react'
import type { CaseInfo, EvalReport, Meta, Observation, RunResult, Session, SessionSummary } from './types'
import { formatFinal, normalizeHistory } from './types'
import { getSession, listSessions, loadMeta, runDiagnosis, runEval, type Mode } from './api'
import { demoSource } from './demo/demo'

type Tab = 'diagnose' | 'sessions' | 'eval'

const caseLabels: Record<string, string> = {
  crashloop: '缺 configmap，DB_DSN 没挂上',
  imagepull: '镜像拉取失败',
  oom: '内存超 512Mi limit',
  pending: 'CPU 不足，调度不上',
  authfail: '上游 401 / RBAC',
  'incident-06': '待诊断样例 06',
  'incident-07': '待诊断样例 07',
}

const toolLabels: Record<string, string> = {
  get_pod_status: 'Pod 状态',
  get_events: '事件',
  read_log: '日志',
  grep_error: '错误关键词',
  get_metrics: '指标',
}

const fileLabels: Record<string, string> = {
  'pod_status.txt': 'Pod 状态',
  'events.txt': '事件',
  'app.log': '日志',
  'metrics.txt': '指标',
}

function fmtTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString('zh-CN', { hour12: false })
}

function podSummary(status: string | undefined): { name: string; ready: string; status: string; restarts: string } | null {
  if (!status) return null
  const lines = status.split('\n').filter((l) => l.trim() !== '')
  if (lines.length < 2) return null
  const cols = lines[1].trim().split(/\s+/)
  if (cols.length < 4) return null
  return { name: cols[0], ready: cols[1], status: cols[2], restarts: cols.slice(3, cols.length - 1).join(' ') }
}

function statusTone(status: string): string {
  if (status === 'Running') return 'warn'
  return 'bad'
}

export default function App() {
  const [mode, setMode] = useState<Mode | null>(null)
  const [meta, setMeta] = useState<Meta | null>(null)
  const [tab, setTab] = useState<Tab>('diagnose')

  useEffect(() => {
    loadMeta().then(({ mode, meta }) => {
      setMode(mode)
      setMeta(meta)
    })
  }, [])

  if (!mode || !meta) {
    return <div className="loading">加载中…</div>
  }

  return (
    <div className="app">
      <header className="topbar">
        <div className="brand">
          <span className="logo" aria-hidden="true">
            oa
          </span>
          <div>
            <h1>ops-agent</h1>
            <p>只读 K8s 排障：输入报错，按步骤调工具，给出可能原因和建议命令</p>
          </div>
        </div>
        <div className="topbar-right">
          <span className="pill">planner: {meta.planner}</span>
          {mode === 'demo' ? <span className="pill pill-demo">演示数据</span> : <span className="pill pill-live">已连接后端</span>}
        </div>
      </header>

      {mode === 'demo' && (
        <div className="banner" role="status">
          演示数据：后端没有连上，页面回放仓库里保存的会话记录，结果来自这些记录。启动 <code>ops-agent serve</code> 后会改为实时运行。
        </div>
      )}
      {mode === 'live' && (
        <div className="banner banner-live" role="status">
          {meta.source === 'kubectl' || meta.source === 'client-go'
            ? <>通过 {meta.source} 只读排查 <code>{meta.namespace}/{meta.pod}</code>。评测仍使用本地样例。</>
            : '已连接后端，工具读取本地场景文件。'}
        </div>
      )}

      <nav className="tabs" aria-label="页面">
        <button className={tab === 'diagnose' ? 'active' : ''} onClick={() => setTab('diagnose')}>
          排障
        </button>
        <button className={tab === 'sessions' ? 'active' : ''} onClick={() => setTab('sessions')}>
          会话记录
        </button>
        <button className={tab === 'eval' ? 'active' : ''} onClick={() => setTab('eval')}>
          评测
        </button>
      </nav>

      <main>
        {tab === 'diagnose' && <Diagnose mode={mode} meta={meta} />}
        {tab === 'sessions' && <Sessions mode={mode} meta={meta} />}
        {tab === 'eval' && <EvalView mode={mode} />}
      </main>

      <footer className="footer">
        工具只读，参数里带 apply / delete / exec 会返回错误。会话保存为 <code>data/sess-*.json</code>。
      </footer>
    </div>
  )
}

function Diagnose({ mode, meta }: { mode: Mode; meta: Meta }) {
  const livePod = meta.source === 'kubectl' || meta.source === 'client-go'
  const [record, setRecord] = useState(false)
  const [caseID, setCaseID] = useState<string>(meta.cases[0]?.id ?? '')
  const [input, setInput] = useState<string>('')
  const [running, setRunning] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<RunResult | null>(null)
  const [shown, setShown] = useState(0)
  const timer = useRef<number | null>(null)

  const current: CaseInfo | undefined = meta.cases.find((c) => c.id === caseID)
  const history = useMemo(() => (result ? normalizeHistory(result.session.history) : []), [result])
  const totalSteps = history.length + (result ? 1 : 0)
  const done = result !== null && shown >= totalSteps

  useEffect(() => {
    return () => {
      if (timer.current !== null) window.clearInterval(timer.current)
    }
  }, [])

  function play(total: number) {
    if (timer.current !== null) window.clearInterval(timer.current)
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    if (reduce) {
      setShown(total)
      return
    }
    setShown(0)
    timer.current = window.setInterval(() => {
      setShown((n) => {
        if (n + 1 >= total) {
          if (timer.current !== null) window.clearInterval(timer.current)
          timer.current = null
          return total
        }
        return n + 1
      })
    }, 450)
  }

  async function start(explicit: string, text: string) {
    setRunning(true)
    setError('')
    try {
      const res = await runDiagnosis(mode, text, explicit, record)
      setResult(res)
      if (record && !res.session.learned_path) setError('录制失败，请检查目录权限或排障步数。诊断结果仍可查看。')
      const n = normalizeHistory(res.session.history).length + 1
      play(n)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setRunning(false)
    }
  }

  function pickCase(id: string) {
    setCaseID(id)
    setInput('')
  }

  const workloadCase = result ? meta.cases.find((c) => c.id === result.case) : current
  const summary = podSummary(workloadCase?.files['pod_status.txt'] ?? history.find((o) => o.tool === 'get_pod_status')?.output)

  return (
    <div className="diagnose">
      <section className="card input-card">
        <h2>开始排障</h2>
        {!livePod && <div className="case-grid" role="radiogroup" aria-label="场景">
          {meta.cases.map((c) => (
            <button
              key={c.id}
              role="radio"
              aria-checked={caseID === c.id && input === ''}
              className={'case-chip' + (caseID === c.id && input === '' ? ' selected' : '')}
              onClick={() => pickCase(c.id)}
            >
              <span className="case-name">{c.id}</span>
              <span className="case-desc">{caseLabels[c.id] ?? ''}</span>
            </button>
          ))}
        </div>}
        <label className="field">
          <span>{livePod ? '补充故障现象（可选）' : '或者输入一段报错'}</span>
          <textarea
            value={input}
            onChange={(e) => setInput(e.target.value)}
            placeholder={livePod ? '例如 Pod 一直未就绪' : '例如 batch-worker OOMKilled exit 137'}
            rows={2}
          />
        </label>
        <div className="actions">
          <button className="primary" disabled={running} onClick={() => start(input.trim() === '' ? caseID : '', input)}>
            {running ? '运行中…' : '开始排障'}
          </button>
          {result && !done && (
            <button className="ghost" onClick={() => setShown(totalSteps)}>
              显示全部步骤
            </button>
          )}
          {mode === 'live' && meta.learned_dir && (
            <label><input type="checkbox" checked={record} disabled={running} onChange={(e) => setRecord(e.target.checked)} /> 另存回放样例</label>
          )}
          <span className="hint">
            {livePod ? meta.namespace + '/' + meta.pod : input.trim() === '' && current ? '已选 ' + current.id : '按输入内容匹配场景'}
          </span>
        </div>
        {error && <p className="error">{error}</p>}
      </section>

      <div className="cols">
        <section className="card workload">
          <h2>
            工作负载状态
            {workloadCase && <span className="muted"> · {workloadCase.id}</span>}
          </h2>
          {summary && (
            <div className="pod-head">
              <div>
                <div className="pod-name">{summary.name}</div>
                <div className="muted">READY {summary.ready} · RESTARTS {summary.restarts}</div>
              </div>
              <span className={'status status-' + statusTone(summary.status)}>{summary.status}</span>
            </div>
          )}
          {workloadCase && <FixtureTabs files={workloadCase.files} />}
          <h3 className="sub">工具</h3>
          <ul className="tools">
            {meta.tools.map((t) => (
              <li key={t.name}>
                <code>{t.name}</code>
                <span>{toolLabels[t.name] ?? ''}</span>
              </li>
            ))}
          </ul>
        </section>

        <section className="card steps">
          <h2>
            排障步骤
            {result && (
              <span className="muted">
                {' '}
                · {result.session.id} · {result.session.steps_used} 步
              </span>
            )}
          </h2>
          {!result && <p className="empty">{livePod ? '点击「开始排障」读取 Pod 状态。' : '选一个场景或输入报错，点「开始排障」。'}</p>}
          {result && (
            <>
              {mode === 'demo' && <p className="demo-note">演示数据，来自 {demoSource(result.session.id)}</p>}
              <ol className="timeline">
                {history.slice(0, shown).map((o, i) => (
                  <StepItem key={i} index={i + 1} obs={o} />
                ))}
                {shown > history.length && (
                  <li className="step step-answer">
                    <div className="step-head">
                      <span className="step-no">{history.length + 1}</span>
                      <span className="step-kind">answer</span>
                    </div>
                    <div className="step-body">给出结论</div>
                  </li>
                )}
              </ol>
              {done && <Conclusion session={result.session} />}
            </>
          )}
        </section>
      </div>
    </div>
  )
}

function StepItem({ index, obs }: { index: number; obs: Observation }) {
  const failed = obs.err !== ''
  const args = Object.entries(obs.args)
    .map(([k, v]) => k + '=' + v)
    .join(' ')
  return (
    <li className={'step' + (failed ? ' step-failed' : '')}>
      <div className="step-head">
        <span className="step-no">{index}</span>
        <span className="step-kind">tool_call</span>
        <code className="step-tool">{obs.tool}</code>
        <span className="muted">{toolLabels[obs.tool] ?? ''}</span>
        {obs.attempt > 1 && <span className="tag tag-retry">重试 #{obs.attempt}</span>}
        <span className={'tag ' + (failed ? 'tag-bad' : 'tag-ok')}>{failed ? '失败' : 'ok'}</span>
      </div>
      {args && <div className="step-args">args: {args}</div>}
      <pre className="output">{failed ? obs.err : obs.output.trimEnd()}</pre>
    </li>
  )
}

function Conclusion({ session }: { session: Session }) {
  const lines = (session.final_answer ?? '').split('\n').filter((l) => l.trim() !== '')
  return (
    <div className="conclusion">
      <h3>诊断结论 {session.diagnosis && <code>{session.diagnosis}</code>}</h3>
      {!!session.fallback_steps?.length && <p className="demo-note">第 {session.fallback_steps.join('、')} 步使用了离线兜底。</p>}
      {session.final_cause && <p className="cause">{session.final_cause}</p>}
      <div className="answer">
        {lines.map((l, i) => (
          <p key={i}>{l}</p>
        ))}
      </div>
      {session.evidence?.map((e) => (
        <div key={e.observation + '-' + e.line}>
          <h4>第 {e.observation} 次取证 · {e.tool} · 第 {e.line} 行</h4>
          <pre className="output">{e.quote}</pre>
        </div>
      ))}
      {session.learned_path && <p>已录制到 <code>{session.learned_path}</code></p>}
      {session.commands && session.commands.length > 0 && (
        <>
          <h4>建议命令（执行前请人工核对）</h4>
          <pre className="output commands">{session.commands.map((c) => '$ ' + c).join('\n')}</pre>
        </>
      )}
      <details className="cli">
        <summary>命令行输出</summary>
        <pre className="output">{formatFinal(session)}</pre>
      </details>
      <dl className="facts">
        <div>
          <dt>已调工具</dt>
          <dd>{(session.tools_called ?? []).join(', ') || '—'}</dd>
        </div>
        <div>
          <dt>失败次数</dt>
          <dd>
            {session.fail_counts && Object.keys(session.fail_counts).length > 0
              ? Object.entries(session.fail_counts)
                  .map(([k, v]) => k + ' × ' + v)
                  .join(', ')
              : '0'}
          </dd>
        </div>
        <div>
          <dt>输入</dt>
          <dd>{session.user_input}</dd>
        </div>
      </dl>
    </div>
  )
}

function FixtureTabs({ files }: { files: Record<string, string> }) {
  const names = ['pod_status.txt', 'events.txt', 'app.log', 'metrics.txt'].filter((n) => files[n] !== undefined)
  const [active, setActive] = useState(names[0] ?? '')
  const current = names.includes(active) ? active : names[0]
  if (names.length === 0) return <p className="empty">没有场景数据</p>
  return (
    <div className="fixtures">
      <div className="seg" role="tablist">
        {names.map((n) => (
          <button key={n} role="tab" aria-selected={n === current} className={n === current ? 'active' : ''} onClick={() => setActive(n)}>
            {fileLabels[n] ?? n}
          </button>
        ))}
      </div>
      <pre className="output">{files[current].trimEnd()}</pre>
    </div>
  )
}

function Sessions({ mode, meta }: { mode: Mode; meta: Meta }) {
  const [list, setList] = useState<SessionSummary[] | null>(null)
  const [sel, setSel] = useState<Session | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    listSessions(mode)
      .then(setList)
      .catch((e) => setError(String(e)))
  }, [mode])

  async function open(id: string) {
    try {
      setSel(await getSession(mode, id))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  return (
    <div className="cols sessions">
      <section className="card">
        <h2>会话记录</h2>
        <p className="muted small">{mode === 'demo' ? '演示数据：仓库里保存的会话记录' : '来自 data/ 目录下的会话 JSON'}</p>
        {error && <p className="error">{error}</p>}
        {list && list.length === 0 && <p className="empty">还没有会话。先在「排障」里运行一次。</p>}
        <ul className="session-list">
          {list?.map((s) => (
            <li key={s.id}>
              <button className={'session-item' + (sel?.id === s.id ? ' selected' : '')} onClick={() => open(s.id)}>
                <div className="session-row">
                  <span className="case-name">{s.case_id}</span>
                  <span className="muted small">{fmtTime(s.created_at)}</span>
                </div>
                <div className="session-input">{s.user_input}</div>
                <div className="muted small">
                  {s.steps_used} 步{s.retried ? ' · 有重试' : ''} · {s.id}
                </div>
              </button>
            </li>
          ))}
        </ul>
      </section>
      <section className="card">
        {!sel && <p className="empty">选一条会话查看步骤和结论。</p>}
        {sel && (
          <>
            <h2>
              {sel.case_id}
              <span className="muted"> · {sel.id}</span>
            </h2>
            {mode === 'demo' && <p className="demo-note">演示数据，来自 {demoSource(sel.id)}</p>}
            <ol className="timeline">
              {normalizeHistory(sel.history).map((o, i) => (
                <StepItem key={i} index={i + 1} obs={o} />
              ))}
            </ol>
            <Conclusion session={sel} />
            <details className="cli">
              <summary>场景数据</summary>
              {meta.cases.find((c) => c.id === sel.case_id) && <FixtureTabs files={meta.cases.find((c) => c.id === sel.case_id)!.files} />}
            </details>
          </>
        )}
      </section>
    </div>
  )
}

function EvalView({ mode }: { mode: Mode }) {
  const [rep, setRep] = useState<EvalReport | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function run() {
    setBusy(true)
    setError('')
    try {
      setRep(await runEval(mode))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card">
      <h2>评测</h2>
      <p className="muted small">
        <code>testdata/eval/cases.json</code> 里的 15 条用例，用 stub planner 跑，结果写到 <code>data/eval/</code>。
      </p>
      <div className="actions">
        <button className="primary" onClick={run} disabled={busy || mode === 'demo'}>
          {busy ? '运行中…' : '运行评测'}
        </button>
        {mode === 'demo' && <span className="hint">演示模式下没有评测结果，启动后端后可以运行。</span>}
      </div>
      {error && <p className="error">{error}</p>}
      {rep && (
        <>
          <div className="stats">
            <div className="stat">
              <div className="stat-v">{rep.total}</div>
              <div className="stat-k">cases</div>
            </div>
            <div className="stat">
              <div className="stat-v">{(rep.tool_hit_rate * 100).toFixed(1)}%</div>
              <div className="stat-k">tool-hit rate</div>
            </div>
            <div className="stat">
              <div className="stat-v">{(rep.cause_hit_rate * 100).toFixed(1)}%</div>
              <div className="stat-k">cause-hit rate</div>
            </div>
            <div className="stat">
              <div className="stat-v">{rep.avg_steps.toFixed(2)}</div>
              <div className="stat-k">avg steps</div>
            </div>
          </div>
          {rep.retry_example && <p className="small">retry 样例：{rep.retry_example}</p>}
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>用例</th>
                  <th>结果</th>
                  <th>工具命中</th>
                  <th>原因命中</th>
                  <th>步数</th>
                  <th>重试</th>
                </tr>
              </thead>
              <tbody>
                {rep.results.map((r) => (
                  <tr key={r.id}>
                    <td>
                      <code>{r.id}</code>
                    </td>
                    <td>
                      <span className={'tag ' + (r.ok ? 'tag-ok' : 'tag-bad')}>{r.ok ? 'PASS' : 'FAIL'}</span>
                    </td>
                    <td>{Math.round(r.tool_hit * 100)}%</td>
                    <td>{r.cause_hit ? '是' : '否'}</td>
                    <td>{r.steps}</td>
                    <td>{r.retried ? '是' : ''}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </section>
  )
}
