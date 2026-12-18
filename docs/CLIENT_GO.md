# 阶段 5 · 在 Pod 重建和并发请求下保持证据一致

当 `ops-lab/sample` 被删除后重建，旧事件可能还留在集群里。两个实例的命名空间和名称完全相同，UID 不同。诊断使用哪个实例的证据，可以直接从下面两份快照核对。

| 现场 | UID 前缀 | 观测 | 规则结果 |
|---|---|---|---|
| [首次创建](../testdata/clientgo/pending) | `732f2c10` | init 和 app 都在 `PodInitializing`。事件显示缺少 `app-config`，容器未启动，没有日志。 | `config_missing`，引用 `[2:1 get_events]` |
| [同名重建](../testdata/clientgo/healthy) | `2b30d045` | 挂载已存在的配置，容器 Ready，日志为 `mount-ok`。按名称还能查到旧告警，本次按 UID 读取的事件中没有旧告警。 | `unknown`，没有匹配到支持的故障 |

在隔离单节点 K3s `v1.37.4+k3s1` 上实测。首次现场运行和回放的诊断码、工具序号、行号和引文一致。两份快照用于回归，不能据此估算生产准确率。`unknown` 表示无法给出已知故障码，不能作为健康检查结果。

## 离线复核

```bash
make replay-client-go
go test -count=1 ./internal/source ./internal/server ./internal/eval
make race
```

`make race` 需要支持竞态检测的 Go 平台和 C 编译器。普通回放不需要集群或模型密钥。

## 在授权的测试集群使用

1. 检查 [RBAC 示例](../deploy/rbac.yaml) 的命名空间、Pod 名和服务账号。示例要求 `ops-lab` 已存在。按需由管理员部署，并向运行进程提供该账号的受限 kubeconfig。应用这份清单不会自动切换本机身份。
2. 使用受信任的 `KUBECONFIG` 或默认 kubeconfig。请先核对当前上下文。原生客户端不依赖 kubectl 可执行文件。在集群内使用时需要为运行进程单独配置凭据，示例账号默认关闭令牌自动挂载。
3. 在仓库根目录运行。服务参数绑定目标，HTTP 请求不能切换到别的 Pod。默认 `auto` 规划器对集群只使用离线规则。

```bash
go run ./cmd/ops-agent run -source client-go -namespace ops-lab -pod sample -timeout 20s -record
go run ./cmd/ops-agent serve -source client-go -namespace ops-lab -pod sample -timeout 20s -max-inflight 4
```

角色只允许对 `sample` 执行 `get pods` 和 `get pods/log`，以及在 `ops-lab` 列出事件。**事件列表权限覆盖命名空间。** UID 选择器用于数据关联，无法把授权范围缩到单个 Pod 的事件。请使用隔离的命名空间。此模式不注册指标工具，不需要读取节点、Secret 或 ConfigMap。按命名空间和名称授权也意味着同名新 Pod 仍可读取。服务没有用户鉴权，共用服务的访问者可以查看存盘的会话，请保持本机监听。

## 实现与失败处理

- 服务复用 client-go 客户端及其限流器，默认每秒 10 个请求，突发上限 20。单次 API 请求默认超时 10 秒。每次排障都创建独立的 reader。首次读取固定 Pod 快照，后续用 `involvedObject.uid`、名称和类型查询，再核对返回对象的 UID、命名空间、类型和名称。
- 规则模式在步数足够时批量请求状态、事件和日志。首次 Pod GET 之后，事件和日志可以并发读取。工作协程写各自的结果槽，主协程按请求顺序写会话，工具各占一步。即使先收到日志，事件仍是第 2 条观察。
- 日志默认选择第一个应用容器，最多取最近 200 行、32 KiB。日志接口按名访问，读取后再次获取 Pod 并核对 UID。若实例已更换，丢弃日志并返回 `409`。同一 UID 内的容器重启和跨 API 的时刻差异仍可能影响结果。
- 日志请求返回 `400` 时标记该工具不可用，仍可用事件判断挂载失败。权限错误会取消其他并发读取并停止诊断，防止将访问失败当作业务故障。实测越权读取其他 Pod 得到 `get pods (403 Forbidden)`，撤掉列事件权限后得到 `list events (403 Forbidden)`。
- `POST /api/run` 默认最多同时处理 4 次排障，满载立即返回 `429` 和 `Retry-After: 1`。`-timeout` 默认 3 分钟。服务端排障超时返回 `504`，HTTP 断开会取消下游读取。CLI 支持 Ctrl+C。会话使用独立随机 ID，录制目录由系统独立分配。

并发测试用本地 HTTP 服务器模拟 Kubernetes API，让 8 次排障同时进入，给每次请求分配不同 UID，并核对事件引用、会话文件和录制目录。另有测试强制日志阻塞到事件返回 `403`，检查兄弟请求收到取消信号。它们验证并发正确性，没有对集群吞吐量做基准测试。

参考 [Kubernetes 事件字段选择器](https://kubernetes.io/docs/concepts/overview/working-with-objects/field-selectors/#list-of-supported-fields) 和 [RBAC 资源名限制](https://kubernetes.io/docs/reference/access-authn-authz/rbac/#referring-to-resources)。

[串行与并行取证基准](bench-clientgo.md) 对比相同模拟 API 延迟下的 600 次排障，三轮 P95 的中位数从 48.15 ms 降至 27.66 ms。
