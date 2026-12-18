# 事件和日志并发取证的收益

同一次排障要等几次相互独立的读取。这里固定每次读取的耗时，比较从准备目标到输出规则诊断的时间。两组复用相同的 client-go 客户端，执行同样的四次 HTTP 请求。每轮 100 次，共三轮。

| 执行方式 | 各轮 P50（ms） | 各轮 P95（ms） |
|---|---|---|
| 串行 | 47.79 / 47.80 / 47.72 | 48.42 / 48.15 / 48.08 |
| 并行 | 27.38 / 27.39 / 27.37 | 27.66 / 27.72 / 27.66 |

三轮 P95 的中位数由 48.15 ms 降至 27.66 ms，下降约 42.6%。这是**本地模拟 API 延迟下的对照**。线上表现还取决于网络、限流和服务端负载。

## 复跑

```bash
go test ./internal/agent -run NoTestSelected -bench BenchmarkClientGo -benchtime=100x -count=3
```

[Go 基准代码](../internal/agent/clientgo_bench_test.go) 使用本地 `httptest.Server`，不读取 kubeconfig。2026-12-18，WSL2，Linux/amd64，Go 1.27.5，GOMAXPROCS=6。准备用例、客户端解析、工具调用、诊断和引用校验都计时。两组均关闭客户端限流，不写会话文件，不调用外部模型。

- 先 GET Pod，模拟 3 ms。按 UID 查询事件和读取日志各 20 ms，日志返回后再用 3 ms 复查 UID。
- 串行组逐个发起工具调用，模拟等待总计 46 ms。并行组共享第一次 GET，事件查询和日志读取重叠，较长的一条路径等待 26 ms。
- 600 次计时试验逐次核对三个工具均成功、日志内容、总步数和 `OOMKilled` 诊断，且引用同一条 `[1:4 get_pod_status]`。任一条件不满足则测试失败。
- 这是单次排障内的并行实验。不同会话之间的并发和限流由[服务测试](../internal/server/clientgo_test.go)另行验证。真实集群测试见 [K3s 挂载失败与 Pod 重建](CLIENT_GO.md)。
