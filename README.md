# ops-agent

中文 · [English](README.en.md)

练手写的排障小工具。丢一段 K8s / 服务报错进来，按 `plan → tool_call → observe → answer` 转几圈，调只读工具，最后给出可能原因和建议命令。工具失败会重试；会话状态写在 `data/`。

demo / eval 用 `testdata/fixtures/` 里的数据。可选设 `OPENAI_API_KEY` 走 OpenAI-compatible 规划，没有 key 时用本地 stub。

工具只读，不接受 `delete` / `apply` / `kubectl exec` 这类参数。

## 循环怎么转

```
输入报错
  → planner 决定下一步（tool_call 或 answer）
  → 只读 tool 跑在 fixture / 本地文件上
  → observe 写进 session（假设、已调过哪些工具、失败次数）
  → 出答案，或顶到 max steps（默认 8）
```

默认 planner 是 stub：按 case（crashloop / imagepull / oom / …）排工具顺序。接 OpenAI-compatible 接口时只拿来规划。

## 工具

| 工具 | 干什么 | 数据从哪来 |
|---|---|---|
| `get_pod_status` | Deployment/Pod 状态摘要 | fixture `pod_status.txt` |
| `get_events` | kubectl events 样例 | fixture `events.txt` |
| `read_log` | 读日志片段 | fixture `app.log`（或指定文件名） |
| `grep_error` | 抽 CrashLoopBackOff / OOMKilled 一类关键词 | 日志/events/status |
| `get_metrics` | CPU/内存片段 | fixture `metrics.txt` |

## 跑起来

Go 1.22+（本机 1.27）。

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent

make test    # 单测
make demo    # crashloop / imagepull / oom
make eval    # 15 条评测
```

单条：

```bash
make build
./bin/ops-agent run -case crashloop
./bin/ops-agent run -input "batch-worker OOMKilled exit 137"
./bin/ops-agent eval
```

接模型：

```bash
export OPENAI_API_KEY=sk-...
# 或 OPS_AGENT_LLM=openai
# 可选：OPS_AGENT_MODEL / OPENAI_BASE_URL
./bin/ops-agent run -case crashloop
```

## 评测

`testdata/eval/cases.json` 15 条。每条有输入、期望工具子集、原因关键词。跑 stub + fixture。工具命中按期望集合算（多调不扣分），原因关键词命中一个即可。

本机 `make eval`（无 API key）：

| | |
|---|---|
| cases | 15 |
| tool-hit rate | **100%** |
| cause-hit rate | **100%** |
| avg steps | **5.33** |
| retry 样例 | crashloop：`read_log` 先打到不存在的 `missing.log`，失败后再读 `app.log` |

剧本：

- **crashloop** — 缺 configmap，`DB_DSN` 没挂上，exit 1
- **imagepull** — pull access denied / manifest unknown
- **oom** — 512Mi limit，cgroup OOM，exit 137
- **pending** — Insufficient cpu，0/3 nodes
- **authfail** — 上游 401 + RBAC 读不了 secret

## 目录

```
cmd/ops-agent/          CLI：run / eval
internal/agent/         循环、session、stub / 可选 openai planner
internal/tools/         只读工具
internal/fixtures/      case 解析
internal/eval/          评测
testdata/fixtures/      五个场景
testdata/eval/          cases.json
data/                   会话 JSON（gitignore）
```

## 常见排障

- **没有 make**：`go test ./...` / `go build -o bin/ops-agent ./cmd/ops-agent`
- **demo 找不到 fixture**：在仓库根目录跑
- **看失败重试**：`./bin/ops-agent run -case crashloop`
- **强制 stub**：清掉 `OPENAI_API_KEY`，不要设 `OPS_AGENT_LLM=openai`
- **refused write-like arg**：工具只读，args 里不要带 apply/delete/exec

## License

MIT
