# ops-agent

中文 · [English](README.en.md)

Go 编写的 Kubernetes 只读排障 Agent，支持本地样例、真实集群取证和录制回放。CLI 和 Web 界面共用同一套取证与诊断逻辑。可用离线规则或 DeepSeek 分析故障，按工具调用序号和行号回查原文。

```bash
go run ./cmd/ops-agent run -planner rules -case oom
go run ./cmd/ops-agent run -planner rules -case incident-06
go run ./cmd/ops-agent eval -planner rules
```

前两条都有退出码 137。第一条还记录了 `Reason: OOMKilled`，输出 `oom_killed` 并引用 `[1:9 get_pod_status]`，表示第一次工具调用的第 9 行。第二条只记录了 `Reason: Error`，输出 `unknown`。两条都可以离线复现。

## 开发阶段与计划

**阶段 5 已完成。** 新增原生 Kubernetes 数据源。实测同名 Pod 重建后，集群仍保留旧挂载告警，新实例的取证结果已排除该告警。[查看复现与权限说明](docs/CLIENT_GO.md)。

| 阶段 | 状态 | 交付与验收 |
|---|---|---|
| 1 · Go 排障循环 | 已完成 | CLI、只读工具注册、步数限制、失败重试与会话落盘。用 `make eval` 验证 15 条脚本用例。 |
| 2 · 模型规划与证据校验 | 已完成 | 支持 DeepSeek 函数调用、批量工具校验、结构化诊断和证据引用。`make evidence` 覆盖 5 类故障及 2 条反例。 |
| 3 · 集群取证与回放 | 已完成 | kubectl、HTTP、React 页面共用排障逻辑。隔离 K3s 上实测 6 个 Pod，逐例比对录制前后的诊断码和引用。用 `make replay` 复跑仓库中的 6 组快照。 |
| 4 · 模型与 Agent 对照实验 | 已完成 | 冻结 14 个合成样例，完成两轮 DeepSeek 实测，提供[逐例结果与失败分析](docs/EXPERIMENT.md)和离线复核。 |
| 5 · Go 服务可靠性 | 已完成 | client-go 按 Pod UID 取证，提供[只读 RBAC](deploy/rbac.yaml)。隔离 K3s 验证挂载失败、重建和拒绝访问。并发测试覆盖取消、限流和会话隔离。用 `make replay-client-go` 回放。 |
| 6 · 多源排障 | 下一阶段 | 接入 Prometheus 和 Loki，按故障时间窗关联指标与日志。用缺失、过期、冲突的观测验证降级与拒答，保存可回放的失败样例。 |

### Agent 给诊断带来了什么？

2026-12-18，使用同一 `deepseek-flash` 后端、相同告警和 Token 预算跑两轮，禁用回退。每组 28 次试验来自 14 个合成样例，每个样例重复两次。

| 组别 | 诊断码正确 | 误报 | 正确拒答 | 有效引用达标 | P50 | 总 Token |
|---|---:|---:|---:|---:|---:|---:|
| A · 只给告警 | 14/28 | 0/8 | 8/8 | — | 856 ms | 7,776 |
| B · 一次提供状态、事件、日志 | 28/28 | 0/8 | 8/8 | 22/22 | 833 ms | 12,706 |
| C · 模型自行调用只读工具 | 18/28 | 2/8 | 4/8 | 14/22 | 1,450 ms | 40,177 |
| rules · 离线规则 | 28/28 | 0/8 | 8/8 | 22/22 | <1 ms | 0 |

**同一轮配对比较**显示，补齐证据后 B 比 A 多答对 14 次。C 比 B 少答对 10 次，其中 7 次引用行号不可用，1 次 JSON 字段类型不符，2 次把节点污点误标为 CPU 不足。C 使用了 B 的 3.16 倍 Token。规则也已满分，这批样例不足以判断复杂生产故障上的表现。

```bash
# 离线复核归档，或重新运行 rules，两者均不需要密钥
go run ./cmd/ops-agent compare -verify docs/experiments/v1/report.json
go run ./cmd/ops-agent compare
# 仅在已设置 DEEPSEEK_API_KEY 且接受 API 费用时运行
go run ./cmd/ops-agent compare -live -repeat 2 -budget 6144
```

详见[实验设计、计分与成本](docs/EXPERIMENT.md)、[逐例报告](docs/experiments/v1/report.md)和[冻结数据](testdata/holdout/v1.json)。后续优化使用新留出集验收。

## 循环怎么转

```
输入报错
  → planner 选下一步（tool_call 或 answer）
  → 只读工具从本地文件、client-go 或 kubectl 取证
  → 结果写进 session（假设、已调工具、失败次数）
  → 给出答案，或跑到 max steps（默认 8）
```

| 模式 | 行为 |
|---|---|
| `rules` | 读取 Pod 状态、事件、日志。client-go 模式支持并发取证，结果按固定顺序写入会话。只匹配对应来源的信号。没有匹配或出现多类信号时返回 `unknown`，所有来源都不可用时返回错误。 |
| `deepseek` | 直接使用 DeepSeek。显式选择时禁用回退。 |
| `openai` | 保留通用 Chat Completions 兼容配置。显式选择时禁用回退。 |
| `auto` | `run` 和 `serve` 的默认策略。集群模式固定用离线规则。本地文件模式下，设置 `OPS_AGENT_LLM=deepseek` 时使用 DeepSeek，否则沿用 `OPENAI_API_KEY` 或 `OPS_AGENT_LLM=openai`。无配置时用规则。模型失败时当步回退到规则，并标明回退步骤。 |
| `evidence` | 离线按状态、事件、日志、指标、关键词收集并摘要，工具失败最多重试一次。 |
| `legacy` | 兼容原有 OpenAI JSON 自由规划协议，允许模型选择样例。不做结构化引用校验，仅供交互。 |
| `stub` | 按场景名选择预设工具和答案，保留作流程回归和重试演示。是 `eval` 的默认模式。 |

本地文件模式下，`-case` 选择样例目录。`-input` 单独使用时仅按关键词选择模拟场景，无法匹配会要求明确指定场景。`client-go` 通过 API 直接读取，`kubectl` 模式调用外部命令。程序不会执行修复命令。工具拒绝带有 `delete`、`apply`、`kubectl exec` 等写操作的参数。

## 工具

| 工具 | 干什么 | 数据从哪来 |
|---|---|---|
| `get_pod_status` | Pod 状态摘要 | `pod_status.txt`、Pod API 或 `kubectl get/describe pod` |
| `get_events` | Pod 相关事件 | `events.txt`、client-go 按 UID 查询或 kubectl 按名称筛选 |
| `read_log` | 读日志片段 | `app.log`、`pods/log` 或 `kubectl logs` |
| `grep_error` | 抽 CrashLoopBackOff / OOMKilled 一类关键词 | 日志 / events / status |
| `get_metrics` | CPU / 内存片段 | `metrics.txt` 或 `kubectl top` |

## 跑起来

Go 1.26+（client-go v0.37.4 要求，本机用 1.27.5 验证）。

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent

make test    # 单测
make demo    # crashloop / imagepull / oom
make eval    # stub 流程回归
make evidence  # rules 证据评测
```

### Web 与 HTTP 服务

在仓库根目录运行下列命令。前端依赖 Node.js 20.19 至 20.x 或 22.12 及以上，本次用 Node.js 24 验证。

```bash
cd web
npm ci
npm run build
cd ..
go run ./cmd/ops-agent serve -planner rules
```

打开 [本机页面](http://127.0.0.1:8080) 可以排障、查看会话和跑 15 条 stub 回归。开发时可在另一个终端进入 `web/`，运行 `npm run dev`，访问 [Vite 开发页](http://127.0.0.1:5173)。前端连不上后端时会标明「演示数据」并回放随仓库保存的会话。没有构建前端时，Go 服务仍能提供 API。

```bash
curl http://127.0.0.1:8080/api/meta
curl -X POST http://127.0.0.1:8080/api/run -H 'Content-Type: application/json' -d '{"case":"oom","record":true}'
```

服务默认只监听本机，没有鉴权。会话接口会返回原始工具输出，请勿直接暴露到公网。

### client-go 原生取证

使用受信任、已获授权的 kubeconfig。示例目标与[只读 RBAC 清单](deploy/rbac.yaml)一致。清单只授权示例账号，运行进程需要单独使用对应凭据。事件列表权限覆盖命名空间。`auto` 规划器在两种集群来源下都使用本地规则。

```bash
go run ./cmd/ops-agent run -source client-go -namespace ops-lab -pod sample -timeout 20s -record
go run ./cmd/ops-agent serve -source client-go -namespace ops-lab -pod sample -max-inflight 4
make replay-client-go  # 离线回放两份实测快照
make race              # 需要 C 编译器
```

服务默认最多并发 4 次排障，满载返回 `429`。`-timeout` 默认 3 分钟。容器尚未启动时允许缺少日志，权限不足时停止并报告失败的操作。详见[并发设计、限制与实测](docs/CLIENT_GO.md)。

### kubectl 取证与回放

默认数据源为 `fixture`。可用 `OPS_AGENT_SOURCE` 或 `-source` 选择来源。`auto` 根据 PATH 中是否有 kubectl 在 kubectl 和文件之间选择。kubectl 模式使用当前上下文，需指定目标 Pod。先确认上下文和权限，将示例名称替换为自己的测试资源。

```bash
kubectl config current-context
go run ./cmd/ops-agent run -source kubectl -namespace ops-lab -pod unit-4 -planner rules -record
go run ./cmd/ops-agent run -source fixture -fixtures data/learned -case "录制目录名" -planner rules
go run ./cmd/ops-agent serve -source kubectl -namespace ops-lab -pod unit-4 -planner rules
```

命令行用 `-record`，网页勾选「另存回放样例」，HTTP 请求用 `"record":true`。把上面回放命令的 `录制目录名` 换成输出路径的最后一段。默认在 `data/learned/` 下创建独立目录，保存已成功读取的状态、事件、日志、指标及 `meta.json`。`-learned` 可以指定其他目录。录制文件需主动选取，程序不会自动训练或检索它们。

集群模式下，服务启动参数固定命名空间和 Pod。规则只读状态、事件和日志。kubectl 模式下其他规划器还可请求 Pod 与节点指标。即使没有录制，会话也会保存输入和工具输出。日志、环境变量和事件可能包含敏感信息，使用最小权限的测试环境，检查脱敏后再选择外部模型。更多细节见[设计说明](docs/DESIGN.md)。

### DeepSeek

在启动 CLI 的同一个环境里设置 `DEEPSEEK_API_KEY`。程序读取进程环境变量，不会自动加载 `.env`。默认使用 [DeepSeek 官方接口](https://api-docs.deepseek.com/zh-cn/) 的 `deepseek-flash`，用 `DEEPSEEK_MODEL` 可覆盖。仅设置密钥不会触发自动调用。以下命令会把输入和工具观察发送给模型并产生费用，只使用获准外发的脱敏样例。

```bash
go run ./cmd/ops-agent run -planner deepseek -case oom
go run ./cmd/ops-agent eval -planner deepseek -data data/deepseek
```

如果已通过 `OPENAI_API_KEY`、`OPENAI_BASE_URL` 和 `OPS_AGENT_MODEL` 配置兼容服务，仍可选 `-planner openai`。两套配置各用各的密钥。

### 引用如何校验

在 `deepseek` 和 `openai` 两种模式下，模型每轮可以请求多个不同的无参函数。宿主先检查整批的注册名、参数、重复项和剩余步数，每个工具占一步。client-go 可并发执行同批调用，观察始终按请求顺序编号。宿主负责选择样例和文件。发给模型的请求省略场景 ID、预期工具、参考答案和工具错误路径。每次观察仅展示前 1200 字节内的完整非空行，保留原始行号。至少一次调用成功后才接受模型的最终诊断。

会话 JSON 中的 `model_usage` 记录模型请求的工具数和 API 返回的 Token 用量。只要能解析 API 响应外层，最终诊断校验失败也保留用量。一次响应可产生多条工具观察，因此模型请求数与 `steps_used` 可能不同。网络错误、API 未报告用量等情况会导致统计不完整，实际费用以服务商账单为准。

`rules` 和这两种模型模式共用引用校验。除 `unknown` 外，结论必须引用 1 到 5 个不同位置。宿主根据观察序号和行号提取原文，拒绝越界、失败、空白或不可见的行。可在会话 JSON 的 `diagnosis`、`evidence` 和 `history` 中复核。有效行号只能证明原文存在，因果关系仍需复核。会话包含工具原始输出，务必使用可信目录和脱敏数据。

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
cmd/ops-agent/          CLI 命令 run / serve / eval / compare
internal/agent/         循环、会话、规划器与证据校验
internal/tools/         只读工具
internal/source/        文件、client-go 与 kubectl 数据源
internal/server/        HTTP API 与静态资源
web/                    React 前端
internal/fixtures/      case 解析
internal/eval/          评测
internal/experiment/    对照实验、配对统计与离线复核
testdata/holdout/       冻结告警、快照与评分依据
testdata/fixtures/      五类故障和两组反例
testdata/k3s/           真实 K3s 实验快照
testdata/eval/          cases.json、blind.json、grounded.json、k3s.json
data/                   会话 JSON（gitignore）
```

## 常见排障

- **没有 make** 可用 `go test ./...`，或 `go build -o bin/ops-agent ./cmd/ops-agent`
- **demo 找不到 fixture** 请从仓库根目录执行。
- **看失败重试** 运行 `go run ./cmd/ops-agent run -planner stub -case crashloop`，第一次读取 missing.log，随后改读 app.log。
- **强制离线** 显式传入 `-source fixture -planner rules`。
- **refused write-like arg** 请检查参数是否带有 apply / delete / exec 等写操作。

## License

MIT
