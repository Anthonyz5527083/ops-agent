# K3s 实验现场快照

2026-12-18 在独立网络中启动单节点 K3s v1.37.4+k3s1，使用 containerd 2.3.8 和本地编译的 Go 实验镜像。测试 Pod 位于 `ops-lab` 命名空间，重启策略均为 Never。通过 Kubernetes API 抓取 Pod 与 Event，按对象 UID 关联，另读取已启动容器的应用日志。保留冷启动期间的网络、挂载和调度告警。

| Pod | 实验设置 | 现场信号 |
|---|---|---|
| unit-1 | 必填环境变量引用不存在的 ConfigMap | CreateContainerConfigError，无应用日志 |
| unit-2 | 从未监听端口的本地镜像仓库拉取 | ErrImagePull，connection refused |
| unit-3 | 内存限制 32 MiB，进程逐页触碰最多 64 MiB | OOMKilled，退出码 137 |
| unit-4 | 在 16 核节点申请 999 核 | Pending，Insufficient cpu |
| unit-5 | 测试服务账号读取无权访问的 Secret 名称，API 返回拒绝后进程退出 | 应用日志记录 403 Forbidden；较早的挂载失败事件也保留 |
| unit-6 | 进程显式以 137 退出 | Error，未记录 OOMKilled，期望 unknown |

`pod_status.txt` 由 API 字段摘录，`events.txt` 按告警优先排列，不代表严格时间线。`app.log` 仅在有日志时提供。未部署 metrics-server，不生成指标文件。模型只看到工具返回的摘要，不接收本说明、工作负载定义、评分答案或集群凭证。第 6 例的主动退出是实验控制条件，模型缺少足以断定死因的证据。

```bash
go run ./cmd/ops-agent eval -planner rules -fixtures testdata/k3s -cases testdata/eval/k3s.json -data data/k3s-rules
```

首轮回放使用相同的六组记录和告警文本，原规则通过 4/6，DeepSeek Flash 通过 6/6，未使用回退。检查失败后扩展了规则和回归测试，在该批记录上通过 6/6。此后这组数据只用于回归，不能再用作独立的准确率验证。
