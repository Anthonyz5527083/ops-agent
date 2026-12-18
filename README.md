# ops-agent

中文 · [English](README.en.md)

用 Go 实现的 Kubernetes 只读排障 Agent。它读取本地模拟的 Pod 状态、事件和日志，输出故障类别、复核建议和可以回查的证据。支持 DeepSeek 函数调用和离线规则，调查记录写入 `data/`。

```bash
go run ./cmd/ops-agent run -planner rules -case oom
go run ./cmd/ops-agent run -planner rules -case incident-06
go run ./cmd/ops-agent eval -planner rules
```

前两条都有退出码 137。第一条还记录了 `Reason: OOMKilled`，输出 `oom_killed` 并引用 `[1:9 get_pod_status]`，表示第一次工具调用的第 9 行。第二条只记录了 `Reason: Error`，输出 `unknown`。两条都可以离线复现。

## 循环怎么转

```
输入报错
  → planner 选下一步（tool_call 或 answer）
  → 只读 tool 读 fixture / 本地文件
  → 结果写进 session（假设、已调工具、失败次数）
  → 给出答案，或跑到 max steps（默认 8）
```

| 模式 | 行为 |
|---|---|
| `rules` | 每次按顺序读 Pod 状态、事件、日志。只匹配对应来源的信号。没有匹配或出现多类信号时返回 `unknown`，所有来源都不可用时返回错误。 |
| `deepseek` | 直接使用 DeepSeek。显式选择时禁用回退。 |
| `openai` | 保留通用 Chat Completions 兼容配置。显式选择时禁用回退。 |
| `auto` | 仅用于 `run`，也是其默认模式。设置 `OPS_AGENT_LLM=deepseek` 时使用 DeepSeek，否则沿用 `OPENAI_API_KEY` 或 `OPS_AGENT_LLM=openai`。无配置时用规则。模型失败时当步回退到规则，并标明回退步骤。 |
| `stub` | 按场景名选择预设工具和答案，保留作流程回归和重试演示。是 `eval` 的默认模式。 |

`-case` 选择本地目录。`-input` 单独使用时仅按关键词选择模拟场景，无法匹配会要求明确指定场景。程序不会访问集群或执行修复命令。工具拒绝带有 `delete`、`apply`、`kubectl exec` 等写操作的参数。

## 工具

| 工具 | 干什么 | 数据从哪来 |
|---|---|---|
| `get_pod_status` | Deployment/Pod 状态摘要 | fixture `pod_status.txt` |
| `get_events` | kubectl events 样例 | fixture `events.txt` |
| `read_log` | 读日志片段 | fixture `app.log`（或指定文件名） |
| `grep_error` | 抽 CrashLoopBackOff / OOMKilled 一类关键词 | 日志 / events / status |
| `get_metrics` | CPU / 内存片段 | fixture `metrics.txt` |

## 跑起来

Go 1.22+（本机测的是 1.27）。

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent

make test    # 单测
make demo    # crashloop / imagepull / oom
make eval    # stub 流程回归
make evidence  # rules 证据评测
```

### DeepSeek

在启动 CLI 的同一个环境里设置 `DEEPSEEK_API_KEY`。程序读取进程环境变量，不会自动加载 `.env`。默认使用 [DeepSeek 官方接口](https://api-docs.deepseek.com/zh-cn/) 的 `deepseek-flash`，用 `DEEPSEEK_MODEL` 可覆盖。仅设置密钥不会触发自动调用。以下命令会把输入和工具观察发送给模型并产生费用，只使用获准外发的脱敏样例。

```bash
go run ./cmd/ops-agent run -planner deepseek -case oom
go run ./cmd/ops-agent eval -planner deepseek -data data/deepseek
```

如果已通过 `OPENAI_API_KEY`、`OPENAI_BASE_URL` 和 `OPS_AGENT_MODEL` 配置兼容服务，仍可选 `-planner openai`。两套配置各用各的密钥。

### 引用如何校验

模型每轮可以请求多个不同的无参函数。宿主先检查整批的注册名、参数、重复项和剩余步数，再按顺序执行，每个工具占一步。宿主负责选择样例和文件。发给模型的请求省略场景 ID、预期工具、参考答案和工具错误路径。每次观察仅展示前 1200 字节内的完整非空行，保留原始行号。至少一次调用成功后才接受模型的最终诊断。

会话 JSON 中的 `model_usage` 记录模型请求的工具数和 API 返回的 Token 用量。只要能解析 API 响应外层，最终诊断校验失败也保留用量。一次响应可产生多条工具观察，因此模型请求数与 `steps_used` 可能不同。网络错误、API 未报告用量等情况会导致统计不完整，实际费用以服务商账单为准。

`rules` 和模型共用引用校验。除 `unknown` 外，结论必须引用 1 到 5 个不同位置。宿主根据观察序号和行号提取原文，拒绝越界、失败、空白或不可见的行。可在会话 JSON 的 `diagnosis`、`evidence` 和 `history` 中复核。有效行号只能证明原文存在，因果关系仍需复核。会话包含工具原始输出，务必使用可信目录和脱敏数据。

## 评测

### K3s 现场回放

在隔离的 K3s 单节点上运行 6 个实验 Pod，按 Pod UID 采集状态、事件和应用日志，然后在相同快照上比较两种规划器。下列命令离线回放，详见[采集说明与已知限制](testdata/k3s/README.md)。

```bash
go run ./cmd/ops-agent eval -planner rules -fixtures testdata/k3s -cases testdata/eval/k3s.json -data data/k3s-rules
go test ./internal/eval -run TestK3sReplay -v
```

### 模拟场景

```bash
go run ./cmd/ops-agent eval -planner rules
go test ./internal/eval -run 'TestSwappedFixtures|TestDeepSeekGrounding' -v
go run ./cmd/ops-agent eval -planner stub
go run ./cmd/ops-agent eval -planner rules -cases testdata/eval/blind.json
```

| 数据集 | 检查内容 | 离线回归结果 |
|---|---|---|
| `grounded.json` | 相同告警下的 5 类故障、证据不足和冲突两类反例。要求诊断码完全一致，并逐项核对引用来源和原文片段。 | rules 通过 7/7，6 条带引用要求的样例通过 6/6，平均 4 步 |
| `blind.json` | 5 条相同模糊告警，按所需工具和原因关键词计分。 | rules 通过 5/5 |
| `cases.json` | 15 条不同表述，检查预设工具和原因关键词，包括日志重试。 | stub 通过 15/15，平均 5.33 步 |

`rules`、`deepseek` 和 `openai` 默认使用 `grounded.json`，`stub` 默认使用 `cases.json`。旧数据集只在原因字段中匹配关键词，仍可能误判否定句。工具按期望子集计分。运行错误计零分，步数耗尽判失败。模型评测禁用离线回退。

`TestSwappedFixtures` 交换 OOM 和 CPU 不足样例的文件内容，保留目录名和输入，验证诊断和持久化引用跟随证据变化。`TestDeepSeekGrounding` 在本地模拟 API，分别检查正确引用、引用表头和虚构行号。上述数字仅描述已知模拟样例，不代表线上准确率或真实模型表现。

## 目录

```
cmd/ops-agent/          CLI：run / eval
internal/agent/         循环、会话、规划器与证据校验
internal/tools/         只读工具
internal/fixtures/      case 解析
internal/eval/          评测
testdata/fixtures/      五类故障和两组反例
testdata/eval/          cases.json、blind.json、grounded.json
data/                   会话 JSON（gitignore）
```

## 常见排障

- **没有 make**：`go test ./...`，或 `go build -o bin/ops-agent ./cmd/ops-agent`
- **demo 找不到 fixture**：在仓库根目录跑
- **看失败重试** 运行 `go run ./cmd/ops-agent run -planner stub -case crashloop`，第一次读取 missing.log，随后改读 app.log。
- **强制离线** 显式传入 `-planner rules` 或 `-planner stub`。
- **refused write-like arg**：args 里带了 apply / delete / exec

## License

MIT
