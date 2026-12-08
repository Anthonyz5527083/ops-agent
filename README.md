# ops-agent

中文 · [English](README.en.md)

练手写的排障小工具。丢一段 K8s / 服务报错进来，它自己转几圈：挑只读工具 → 看结果 → 给出可能原因和建议命令。工具挂了会再试；中间状态扔在 `data/`。

默认吃 `testdata/fixtures/` 里的假数据，不连真集群，也不要 API key。想接模型就设 `OPENAI_API_KEY`（可选），挂了退回本地 stub。

工具是只读的：args 里塞 `delete` / `apply` / `kubectl exec` 会被拒。别指望它改集群。

数字是本机 `make eval` 跑的，别当成线上准确率。

## 循环怎么转

```
输入报错
  → planner 决定下一步（tool_call 或 answer）
  → 只读 tool 跑在 fixture / 本地文件上
  → observe 写进 session（假设、已调过哪些工具、失败次数）
  → 出答案，或顶到 max steps（默认 8）
```

默认 planner 是写死的 stub：按 case（crashloop / imagepull / oom / …）排工具顺序，没网也能复现。接 OpenAI-compatible 接口时只拿来规划，没绑框架。

## 工具

| 工具 | 干什么 | 数据从哪来 |
|---|---|---|
| `get_pod_status` | Deployment/Pod 状态摘要 | fixture `pod_status.txt` |
| `get_events` | 假的 kubectl events | fixture `events.txt` |
| `read_log` | 读日志片段 | fixture `app.log`（或指定文件名） |
| `grep_error` | 抽 CrashLoopBackOff / OOMKilled 一类关键词 | 日志/events/status 拼起来扫 |
| `get_metrics` | 简单 CPU/内存片段 | fixture `metrics.txt` |

## 跑起来

要 Go 1.22+（我这边测的是 1.27）。

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent

make test    # 单测，无网络
make demo    # crashloop / imagepull / oom 三条
make eval    # 15 条评测
```

单条：

```bash
make build
./bin/ops-agent run -case crashloop
./bin/ops-agent run -input "batch-worker OOMKilled exit 137"
./bin/ops-agent eval
```

可选接模型（没 key 时和 stub 一样）：

```bash
export OPENAI_API_KEY=sk-...
# 或 OPS_AGENT_LLM=openai
# 可选：OPS_AGENT_MODEL / OPENAI_BASE_URL
./bin/ops-agent run -case crashloop
```

## 评测

`testdata/eval/cases.json` 一共 15 条。每条：输入、期望用到的工具（子集即可）、原因关键词。跑 stub + fixture。工具命中按期望集合算（多调不扣分），原因关键词命中一个就算。

本机刚跑（`make eval`，没 API key）：

| | |
|---|---|
| cases | 15 |
| tool-hit rate | **100%** |
| cause-hit rate | **100%** |
| avg steps | **5.33** |
| retry 样例 | crashloop：`read_log` 先打到不存在的 `missing.log`，失败后再读 `app.log` |

这是 stub 对假数据的分，换真集群或真模型会掉，简历里别写成线上指标。

内置剧本：

- **crashloop** — 缺 configmap，`DB_DSN` 没挂上，exit 1
- **imagepull** — 镜像 pull access denied / manifest unknown
- **oom** — 512Mi limit，cgroup OOM，exit 137
- **pending** — Insufficient cpu，0/3 nodes
- **authfail** — 上游 401 + RBAC 读不了 secret

## 目录

```
cmd/ops-agent/          CLI：run / eval
internal/agent/         循环、session、stub / 可选 openai planner
internal/tools/         只读工具 + 拒绝写操作
internal/fixtures/      case 解析、读 testdata
internal/eval/          评测跑分
testdata/fixtures/      五个假场景
testdata/eval/          cases.json
data/                   会话 JSON（gitignore）
```

## 常见排障

- **`make` 没有**：装 make，或直接 `go test ./...` / `go build -o bin/ops-agent ./cmd/ops-agent`。
- **demo 找不到 fixture**：在仓库根目录跑，相对路径是 `testdata/fixtures`。
- **想看失败重试**：跑 `-case crashloop`，trace 里会有一次 `read_log` error 再成功。
- **设了 API key 但想强制 stub**：清掉 `OPENAI_API_KEY`，也别设 `OPS_AGENT_LLM=openai`。
- **工具报 refused write-like arg**：只读保护在拦，别往 args 里塞 apply/delete/exec。

## License

MIT
