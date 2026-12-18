<div align="center">

# ops-agent

**A K8s / service troubleshooting tool: paste an error, and it runs `plan → tool_call → observe → answer` with read-only tools and prints a likely cause plus suggested commands**

[中文](README.md) · English

![Go](https://img.shields.io/github/go-mod/go-version/Anthonyz5527083/ops-agent)
![License](https://img.shields.io/github/license/Anthonyz5527083/ops-agent)

</div>

A practice project. Failed tools retry, and sessions go under `data/`. Demo and eval use the data in `testdata/fixtures/`. Set `OPENAI_API_KEY` for an OpenAI-compatible planner (free plan, tools chosen from the evidence); otherwise the local stub runs. A read-only kubectl source is available. `-record` saves a diagnosis under `data/learned/`. See [docs/DESIGN.md](docs/DESIGN.md).

Tools are read-only. Args like `delete`, `apply`, and `kubectl exec` return an error.

## Run example

Output of `./bin/ops-agent run -case crashloop`:

```
case=crashloop session=sess-1796973184015846972 steps=6
step 1: tool_call get_pod_status
  ok, NAME                         READY   STATUS             RESTARTS   AGE payment-a...
step 2: tool_call get_events
  ok, LAST SEEN   TYPE      REASON      OBJECT                        MESSAGE 45s     ...
step 3: tool_call read_log
  error: fixture crashloop/missing.log: open testdata/fixtures/crashloop/missing.log: no such file or directory (attempt 1)
step 4: tool_call read_log
  ok, 2026-12-08T10:11:02Z level=info msg="starting payment-api" 2026-12-08T10:11:02Z ...
step 5: tool_call grep_error
  ok, matched: - CrashLoopBackOff - Back-off restarting failed container - configmap "...
step 6: answer
---
结论：CrashLoopBackOff，锅在配置而不是镜像。
证据：pod_status 显示 Last State=Error exit=1；events 有 configmap "payment-config" not found；日志 fatal refusing to start without DB_DSN。
建议（只读核对，别直接改生产）：

likely cause: CrashLoopBackOff：容器起不来，根因是缺失的 configmap payment-config（DB_DSN 没挂上），exit code 1
  $ kubectl -n default get pod payment-api-7d9f8b-xk2nq -o yaml | head
  $ kubectl -n default get configmap payment-config
  $ kubectl -n default describe pod payment-api-7d9f8b-xk2nq | sed -n '/Events/,+20p'


(session saved to data/sess-1796973184015846972.json)
```

At step 3 `read_log` fails to read `missing.log`; step 4 retries and reads `app.log`.

## Quick start

Go 1.22+ (tested locally on 1.27).

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent

make test    # unit tests
make demo    # crashloop / imagepull / oom
make eval    # 15 eval cases
```

Single run:

```bash
make build
./bin/ops-agent run -case crashloop
./bin/ops-agent run -input "batch-worker OOMKilled exit 137"
./bin/ops-agent eval
```

With a model:

```bash
export OPENAI_API_KEY=sk-...
# or OPS_AGENT_LLM=openai
# optional OPS_AGENT_MODEL / OPENAI_BASE_URL
./bin/ops-agent run -case crashloop
```

## Web UI

The React frontend is in `web/`. Needs Node 20+.

```bash
cd web
npm install
npm run build
cd ..

make build
./bin/ops-agent serve        # http://127.0.0.1:8080
```

The page has three parts: diagnose, sessions, and eval. Diagnose shows the pod status in the scenario, each tool call with its output, and the conclusion; sessions reads the JSON under `data/`. When the backend is not connected, the page replays saved sessions from `web/src/demo/sessions.json` and marks them as demo data.

For frontend work, run `./bin/ops-agent serve` and, in another terminal, `cd web && npm run dev`, then open http://127.0.0.1:5173.

## How the loop works

```mermaid
flowchart LR
  in["Error input"] --> plan["planner<br/>picks tool_call or answer"]
  plan -- tool_call --> tool["Read-only tool<br/>reads fixtures / local files"]
  tool --> obs["Result goes into the session<br/>hypotheses · tools called · failures"]
  obs --> plan
  plan -- answer --> out["Answer<br/>likely cause + suggested commands"]
```

The loop keeps going until it gives an answer or hits max steps (default 8). The default planner is the stub, which orders the tools by case (crashloop / imagepull / oom / …). With an API key it plans through an OpenAI-compatible API.

## Tools

| Tool | What it does | Data source |
|---|---|---|
| `get_pod_status` | Deployment/Pod status summary | fixture `pod_status.txt` |
| `get_events` | Sample kubectl events | fixture `events.txt` |
| `read_log` | Reads a log excerpt | fixture `app.log` (or a given file name) |
| `grep_error` | Pulls out keywords like CrashLoopBackOff / OOMKilled | logs / events / status |
| `get_metrics` | CPU / memory excerpt | fixture `metrics.txt` |

## Eval

How it was measured: 15 cases in `testdata/eval/cases.json`; each gives an input, the expected tool subset, and cause keywords; run with the stub + fixtures. A tool hit is counted against the expected set (extra calls still pass), and one matching cause keyword is enough.

Latest local run (`make eval`, no API key):

| | |
|---|---|
| cases | 15 |
| tool-hit rate | **100%** |
| cause-hit rate | **100%** |
| avg steps | **5.33** |
| retry example | crashloop: `read_log` first hits the missing `missing.log`, then reads `app.log` after the failure |

Scenarios:

| case | scenario |
|---|---|
| **crashloop** | missing configmap, `DB_DSN` not mounted, exit 1 |
| **imagepull** | pull access denied / manifest unknown |
| **oom** | 512Mi limit, cgroup OOM, exit 137 |
| **pending** | Insufficient cpu, 0/3 nodes |
| **authfail** | upstream 401, RBAC secret read fails |

## Layout

```
cmd/ops-agent/          CLI: run / eval / serve
internal/server/        HTTP API used by serve
internal/agent/         loop, session, stub / openai planner
internal/tools/         read-only tools
internal/source/        evidence source: fixture / kubectl
docs/DESIGN.md          design notes for the connectable version
internal/fixtures/      case parsing
internal/eval/          eval
testdata/fixtures/      five scenarios
testdata/eval/          cases.json
data/                   session JSON (gitignored)
web/                    React frontend
```

## Troubleshooting

- **No make**: `go test ./...`, or `go build -o bin/ops-agent ./cmd/ops-agent`
- **demo can't find fixtures**: run from the repo root
- **See a failed retry**: `./bin/ops-agent run -case crashloop`
- **Force the stub**: unset `OPENAI_API_KEY` and `OPS_AGENT_LLM`
- **refused write-like arg**: args contain apply / delete / exec

## Open issues

This version stays as it is. These are still open.

- If a model returns a number in `args`, such as `tail: 100`, JSON parsing fails and that step falls back to the stub. This happened on a DeepSeek crashloop run.
- After a model call fails, the run falls back to the stub or EvidencePlanner, and the output still says `planner=openai`. The same happens when `OPS_AGENT_LLM=openai` is set without a key.
- The web `serve` tools still read fixtures, even when `source` is kubectl. `/api/run` also does not write `data/learned/`.
- `data/learned/` only stores a diagnosis. Later runs do not read those records back.
- Without a model, the kubectl path uses EvidencePlanner, which still collects status, events, logs, metrics, then keywords, in that order.
- The read-only kubectl path has not been run against a real cluster.

## License

MIT
