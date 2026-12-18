# 设计说明：可接入排障版

## 改了什么

1. **规划**
   - 离线演示：stub，按五个场景走固定工具顺序，结论预写。
   - 接模型（`OPENAI_API_KEY` 或 `OPS_AGENT_LLM=openai`）：free plan。下一步工具和结论由模型根据已有证据决定；不先 `ResolveCase` 锁场景。
   - 模型失败时：若带了已知 fixture `-case`，退回 stub；否则走 EvidencePlanner，按状态→事件→日志→指标→关键词收集后收束。

2. **证据来源（`-source` / `OPS_AGENT_SOURCE`）**
   - `fixture`（默认）：读 `testdata/fixtures/<case>/`，演示和评测用这个。
   - `kubectl`：只读 `get` / `describe` / `logs` / `top`，参数用 `namespace=`、`pod=`。
   - `auto`：本机有 kubectl 就走集群，否则 fixture。

3. **录制**
   - `run -record` 把本次工具输出存到 `data/learned/<时间>-<slug>/`（含 `meta.json`）。
   - 不写回原来的五个 fixture。

## 为什么改

真实排查时工具顺序不该写死，模型应按证据选型；接集群后也不该先归到五个剧本再读样例。离线 stub + 评测仍然要稳，所以演示路径保留。新场景单独记下，方便以后复用。

## 怎么跑

```bash
# 离线演示（stub + fixture）
go run ./cmd/ops-agent run -case crashloop

# 评测（固定 stub）
make eval

# 接模型，自由规划（fixture 下请带 -case，或让模型在 args 里选 case=）
OPENAI_API_KEY=... go run ./cmd/ops-agent run -case oom -input "batch-worker 内存打满"

# 接集群只读
go run ./cmd/ops-agent run -source kubectl -namespace default -pod payment-api \
  -input "payment-api CrashLoopBackOff"

# 诊断后留下场景
go run ./cmd/ops-agent run -case oom -record
```

## 边界

- 工具仍然只读；args 里带 apply/delete/exec 会被拒。
- eval 继续用 stub + 五个 fixture。
- 没有 kubectl 时 `-source kubectl` 会在调用时失败；没有 API key 时模型路径退回 stub 或 EvidencePlanner。
- 录制目录默认 `data/learned/`。

## 测试

```bash
go test ./...   # 不需要 API key，也不需要集群
make eval       # 15 条，stub + fixture
```

- EvidencePlanner：没有 case/pod 时直接回答；按状态、事件、日志、指标、关键词的顺序收集；工具失败重试一次，失败两次后换下一个。
- source：`fixture` / `kubectl` / `auto` 的选择；fixture 拒绝 `..` 和路径分隔符；kubectl 用假的执行函数检查参数，只允许 `get` / `describe` / `logs` / `top`。
- record：写出证据文件和 `meta.json`，拒绝写进 `testdata/fixtures`。
- OpenAI planner：用本地起的假 OpenAI 兼容服务，检查请求路径、Authorization 头和模型名，以及 JSON、```json 代码块、空 kind 的解析；HTTP 错误、返回不是 JSON、choices 为空时回退。
- grep_error：五个 fixture 里的关键词都能匹配到。

范围：请求格式、JSON 解析和失败回退。
