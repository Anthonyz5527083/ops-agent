# 取证、规划与回放

CLI 和 HTTP 服务为每次请求各建一个 `Loop`。`agent.Target.Prepare` 选择数据源并绑定取证目标，`Planner` 每轮决定下一步。工具执行后，宿主把观察记录写入会话，再交给下一轮规划。默认预算为 8 步，HTTP 请求最多 32 步。前端按保存的观察记录展示过程。

## 目标与权限边界

| 来源 | 目标由谁指定 | 工具如何取证 |
|---|---|---|
| 本地文件 | `-case` 选择样例，或按输入里的关键字匹配目录。未知输入需明确选择目录。 | 从可信目录读取状态、事件、应用日志和可选指标。文件缺失会记录为失败。 |
| [client-go](CLIENT_GO.md) | CLI 或服务启动时指定 namespace 和 Pod，首次读取锁定 UID。 | 按 UID 筛选事件，读取日志后复查 UID。每次排障有独立快照，共享客户端和请求限流器。 |
| kubectl | CLI 参数或服务启动参数固定 namespace 和 Pod。模型参数不能改写这两个值。 | 通过独立参数调用 get、describe、logs、top。事件按对象名筛选。指标工具还会查询节点。 |

`-source auto` 根据 PATH 是否有 kubectl 选择数据源。`-planner auto` 独立控制规划策略，在集群模式下固定使用本地规则。只有显式选择模型才会把集群观察发往供应商。工具不执行模型生成的命令。服务没有认证，请保持本机监听。Pod 描述、日志、用户输入与会话可能包含敏感信息。

## 诊断契约

- `rules` 检查状态、事件和日志，依据信号来源判断。证据不足或冲突时返回 `unknown`，全部取证失败时报告错误。
- `deepseek` 和 `openai` 使用原生函数调用。宿主在执行前验证整批工具名、空参数、重复项和步数预算。模型得到编号后的可见原文。模型返回诊断码、原因、建议与行号，宿主核对行号并提取原文。模型提供的行号可能真实但与结论无关，因此评测还核对工具与预期片段。
- 本地文件的 `auto` 可以在模型失败时逐步转为规则，记录 `fallback_steps`。显式模型模式禁止回退。`model_usage` 记录可解析的供应商用量。
- `stub` 保留固定剧本和故意触发的日志重试。`evidence` 依次读取状态、事件、日志、指标和关键词，然后给出摘要。它们均可离线运行。
- `legacy` 保留自由规划 JSON 接口。模型可根据样例列表选择目录，参数值要求为字符串，数值参数会导致解析失败。它不执行严格引用校验。评测入口不接受 `legacy`、`evidence` 或 `auto`。

## 录制与评测

每次工具调用后，`Store` 通过临时文件和重命名保存会话。启用录制后，正常结束或耗尽步数时，`RecordLearned` 为本次运行创建独立目录，每个来源只保留最近一次成功且非空的内容。录制不会修改内置样例。回放需要显式指定 `-fixtures` 和 `-case`，不会加载旧结论作为诊断输入。回放保留可用证据，完整的重试过程仍需查看会话。

`GET /api/eval` 使用 stub 流程。CLI 支持按数据集对比严格模型与规则。原生 client-go 数据源按 Pod UID 取事件。实时 kubectl 按对象名取事件，可能混入同名旧 Pod 的事件。[K3s 快照](../testdata/k3s/README.md) 通过 UID 关联并对字段做过摘录。回归时应固定同一套输入。

```bash
go test -count=1 ./...
go vet ./...
make race
make replay-client-go
go test ./internal/server -run TestLiveRunRecordsAndReplaysBoundPod -v
make eval
make evidence
make replay
```

集成测试注入模拟的 kubectl 执行函数，检查 HTTP 请求无法更换目标、集群模式不依赖样例目录、录制回放的诊断和引用一致。真实集群的验证条件及后续计划见 [README](../README.md)。
