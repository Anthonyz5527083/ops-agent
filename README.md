# ops-agent

中文 · [English](README.en.md)

练手的只读排障 Agent：把一段 K8s / 服务报错或日志贴进来，它按 `plan → tool_call → observe → answer` 转几圈，调用只读工具收证据，最后给出可能原因和建议命令。工具失败会重试一次；会话状态落在 `data/` 里。

**默认不连集群、不需要 API key。** demo / eval 走 `testdata/fixtures/` 里的罐头数据。真要接 LLM 再设 `OPENAI_API_KEY`（可选，薄封装，挂了会退回 stub）。

工具刻意做成只读：传 `delete` / `apply` / `kubectl exec` 这类参数会被直接拒掉。别当成能改集群的运维机器人。

数字都是本机 `make eval` 跑出来的，别当成线上准确率。

## 循环怎么转

```
输入报错
  → planner 决定下一步（tool_call 或 answer）
  → 只读 tool 跑在 fixture / 本地文件上
  → observe 写进 session（假设、已调用工具、失败次数）
  → 到答案，或撞上 max steps（默认 8）
```

默认 planner 是确定性 stub：按 case（crashloop / imagepull / oom / …）映射工具序列，所以没网也能复现。可选 OpenAI-compatible chat 只负责规划，不绑框架。

## 工具

| 工具 | 干什么 | 数据从哪来 |
|---|---|---|
| `get_pod_status` | Deployment/Pod 状态摘要 | fixture `pod_status.txt` |
| `get_events` | 罐头 kubectl events | fixture `events.txt` |
| `read_log` | 读日志片段 | fixture `app.log`（或指定文件名） |
| `grep_error` | 抽 CrashLoopBackOff / OOMKilled 等关键词 | 日志/events/status 拼接 |
| `get_metrics` | 简单 CPU/内存片段 | fixture `metrics.txt` |

## 跑起来

要 Go 1.22+（本机测的是 1.27）。

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent

make test    # fixture 单测，无网络
make demo    # crashloop / imagepull / oom 三条
make eval    # 15 条评测集
```

单条：

```bash
make build
./bin/ops-agent run -case crashloop
./bin/ops-agent run -input "batch-worker OOMKilled exit 137"
./bin/ops-agent eval
```

可选 LLM（没有 key 时行为与 stub 相同）：

```bash
export OPENAI_API_KEY=sk-...
# 或 OPS_AGENT_LLM=openai
# 可选：OPS_AGENT_MODEL / OPENAI_BASE_URL
./bin/ops-agent run -case crashloop
```

## 评测

怎么测的：`testdata/eval/cases.json` 15 条；每条给输入、期望工具子集、原因关键词；跑 stub planner + fixture。工具命中按期望集合算（多调不扣分），原因关键词命中任一即可。

本机刚跑的结果（`make eval`，无 API key）：

| | |
|---|---|
| cases | 15 |
| tool-hit rate | **100%** |
| cause-hit rate | **100%** |
| avg steps | **5.33** |
| retry 样例 | crashloop：`read_log` 先打到不存在的 `missing.log`，失败后改 `app.log` 再读一次 |

这是离线 stub 对准 fixture 的分数，换真集群 / 真 LLM 数字会掉，别直接写进简历当线上指标。

内置剧本（fixture）：

- **crashloop** — 缺 configmap，`DB_DSN` 没挂上，exit 1
- **imagepull** — 镜像 pull access denied / manifest unknown
- **oom** — 512Mi limit，cgroup OOM，exit 137
- **pending** — Insufficient cpu，0/3 nodes
- **authfail** — 上游 401 + RBAC 读不了 secret

## 目录

```
cmd/ops-agent/          CLI：run / eval
internal/agent/         循环、session、stub / 可选 openai planner
internal/tools/         只读工具 + 写操作拒绝
internal/fixtures/      case 解析、读 testdata
internal/eval/          评测跑分
testdata/fixtures/      五个罐头场景
testdata/eval/          cases.json
data/                   会话 JSON（gitignore）
```

## 常见排障

- **`make` 没有**：装一下 `make`，或直接 `go test ./...` / `go build -o bin/ops-agent ./cmd/ops-agent`。
- **demo 找不到 fixture**：在仓库根目录跑，相对路径是 `testdata/fixtures`。
- **想看失败重试**：跑 `-case crashloop`，trace 里会有一次 `read_log` error 再成功。
- **设了 API key 但想强制 stub**：把 `OPENAI_API_KEY` 清掉，且不要设 `OPS_AGENT_LLM=openai`。
- **工具报 refused write-like arg**：就是只读保护在干活，别往 args 里塞 apply/delete/exec。

## License

MIT
