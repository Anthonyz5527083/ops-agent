<div align="center">

# ops-agent

**K8s / 服务排障小工具：输入一段报错，按 `plan → tool_call → observe → answer` 调只读工具，给出可能原因和建议命令**

中文 · [English](README.en.md)

![Go](https://img.shields.io/github/go-mod/go-version/Anthonyz5527083/ops-agent)
![License](https://img.shields.io/github/license/Anthonyz5527083/ops-agent)

</div>

练手项目。工具失败会重试，会话状态写在 `data/`。demo 和 eval 用 `testdata/fixtures/` 里的数据。设 `OPENAI_API_KEY` 可走 OpenAI-compatible 规划（free plan，按证据选型），否则用本地 stub。可接 kubectl 只读源；`-record` 把诊断落到 `data/learned/`。说明见 [docs/DESIGN.md](docs/DESIGN.md)。

工具只读。`delete` / `apply` / `kubectl exec` 这类参数会直接返回错误。

## 运行示例

`./bin/ops-agent run -case crashloop` 的输出：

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

第 3 步 `read_log` 读 `missing.log` 失败，第 4 步重试后读到 `app.log`。

## 快速开始

Go 1.22+（本机测的是 1.27）。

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
# 可选 OPS_AGENT_MODEL / OPENAI_BASE_URL
./bin/ops-agent run -case crashloop
```

## 网页界面

React 前端在 `web/`。需要 Node 20+。

```bash
cd web
npm install
npm run build
cd ..

make build
./bin/ops-agent serve        # http://127.0.0.1:8080
```

页面有排障、会话记录、评测三部分。排障会显示场景里的 Pod 状态、每一步工具调用和输出，以及诊断结论；会话记录读 `data/` 下的 JSON。后端没连上时，页面回放 `web/src/demo/sessions.json` 里保存的会话，并标明「演示数据」。

改前端时可以分开跑：`./bin/ops-agent serve`，另开一个终端 `cd web && npm run dev`，打开 http://127.0.0.1:5173。

## 干净电脑演示

电脑上还没有这个项目时，按下面做。需要 Git、Go 1.22+、Node 20+。

先确认：

```bash
git --version
go version
node -v
npm -v
```

没有 Git、Go 或 Node 时，先安装再继续。

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent

cd web
npm install
npm run build
cd ..

go build -o bin/ops-agent ./cmd/ops-agent
./bin/ops-agent serve
```

打开 http://127.0.0.1:8080 。右上角显示「已连接后端」再开始演示。显示「演示数据」说明后端没连上，页面回放的是保存过的会话。

Windows 如果没有 `make`，用上面的 `go build`。生成的文件是 `bin/ops-agent.exe`，启动命令改成：

```bash
.\bin\ops-agent.exe serve
```

网页起不来时，可以只跑命令行：

```bash
./bin/ops-agent run -case crashloop
./bin/ops-agent eval
```

## 循环怎么转

```mermaid
flowchart LR
  user["<b>使用者</b><br/>[使用者]<br/>输入一段报错<br/>或指定 case"]

  subgraph oa["ops-agent [Go 命令行]"]
    direction LR
    loop["<b>loop</b><br/>[组件: Go]<br/>循环调度<br/>plan → tool_call<br/>→ observe → answer<br/>默认最多 8 步"]
    planner["<b>planner</b><br/>[组件: Go]<br/>选 tool_call 或 answer<br/>默认 stub<br/>有 API key 时用 LLM"]
    tools["<b>只读 tools</b><br/>[组件: Go]<br/>get_pod_status · get_events<br/>read_log · grep_error<br/>get_metrics"]
    store["<b>session</b><br/>[组件: Go]<br/>假设 · 已调工具<br/>失败次数 · 历史"]

    loop -- "请求下一步" --> planner
    loop -- "执行 tool_call" --> tools
    tools -- "结果" --> store
    store -- "历史和状态" --> loop
  end

  llm["<b>OpenAI-compatible 接口</b><br/>[外部系统]<br/>可选规划"]
  fix[("<b>testdata/fixtures/</b><br/>[文件]<br/>pod_status · events<br/>app.log · metrics")]
  data[("<b>data/</b><br/>[文件]<br/>会话 JSON")]
  out["<b>答案</b><br/>[输出]<br/>可能原因<br/>+ 建议命令"]

  user -- "run -case / -input" --> oa
  planner -. "请求规划" .-> llm
  tools -- "读取" --> fix
  store -- "每步保存" --> data
  loop -- "answer" --> out

  classDef person fill:#08427b,stroke:#052e56,color:#ffffff
  classDef sys fill:#1168bd,stroke:#0b4884,color:#ffffff
  classDef ext fill:#8a8a8a,stroke:#6b6b6b,color:#ffffff
  class user person
  class loop,planner,tools,store,fix,data sys
  class llm,out ext
  style oa fill:#fafafa,stroke:#8a8a8a,stroke-dasharray:6 4
```

循环一直转到给出答案，或跑到 max steps（默认 8）。默认 planner 是 stub，按 case（crashloop / imagepull / oom / …）排工具顺序。有 API key 时用 OpenAI-compatible 接口做规划。

## 工具

| 工具 | 干什么 | 数据从哪来 |
|---|---|---|
| `get_pod_status` | Deployment/Pod 状态摘要 | fixture `pod_status.txt` |
| `get_events` | kubectl events 样例 | fixture `events.txt` |
| `read_log` | 读日志片段 | fixture `app.log`（或指定文件名） |
| `grep_error` | 抽 CrashLoopBackOff / OOMKilled 一类关键词 | 日志 / events / status |
| `get_metrics` | CPU / 内存片段 | fixture `metrics.txt` |

## 评测

怎么测的：`testdata/eval/cases.json` 15 条；每条给输入、期望工具子集、原因关键词；跑 stub + fixture。工具命中按期望集合算（多调也算过），原因关键词命中一个即可。

本机刚跑的结果（`make eval`，无 API key）：

| | |
|---|---|
| cases | 15 |
| tool-hit rate | **100%** |
| cause-hit rate | **100%** |
| avg steps | **5.33** |
| retry 样例 | crashloop：`read_log` 先打到不存在的 `missing.log`，失败后再读 `app.log` |

剧本：

| case | 场景 |
|---|---|
| **crashloop** | 缺 configmap，`DB_DSN` 没挂上，exit 1 |
| **imagepull** | pull access denied / manifest unknown |
| **oom** | 512Mi limit，cgroup OOM，exit 137 |
| **pending** | Insufficient cpu，0/3 nodes |
| **authfail** | 上游 401，RBAC 读 secret 失败 |

## 目录

```
cmd/ops-agent/          CLI：run / eval / serve
internal/server/        serve 用的 HTTP 接口
internal/agent/         循环、session、stub / openai planner
internal/tools/         只读工具
internal/source/        证据来源：fixture / kubectl
docs/DESIGN.md          可接入版的设计说明
internal/fixtures/      case 解析
internal/eval/          评测
testdata/fixtures/      五个场景
testdata/eval/          cases.json
data/                   会话 JSON（gitignore）
web/                    React 前端
```

## 常见排障

- **没有 make**：`go test ./...`，或 `go build -o bin/ops-agent ./cmd/ops-agent`
- **demo 找不到 fixture**：在仓库根目录跑
- **看失败重试**：`./bin/ops-agent run -case crashloop`
- **强制 stub**：清空 `OPENAI_API_KEY` 和 `OPS_AGENT_LLM`
- **refused write-like arg**：args 里带了 apply / delete / exec

## 待办

这一版先保持现状，下面这些问题还没改。

- 模型返回的 `args` 里如果有数字，例如 `tail: 100`，JSON 解析会失败，这一步会退回 stub。用 DeepSeek 跑 crashloop 时出现过。
- 模型调用失败后会退回 stub 或 EvidencePlanner，输出仍显示 `planner=openai`。设了 `OPS_AGENT_LLM=openai` 但没有 key 时也一样。
- 网页 `serve` 的工具仍读 fixture，即使 `source` 是 kubectl。`/api/run` 也不会写入 `data/learned/`。
- `data/learned/` 只保存诊断，之后的运行不会读回这些记录。
- 没有模型时，kubectl 路径用 EvidencePlanner，收集顺序仍是状态、事件、日志、指标、关键词。
- kubectl 只读路径还没有在真实集群上跑过。

## License

MIT
