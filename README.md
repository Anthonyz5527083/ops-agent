![Ops Agent · Kubernetes 值班台](docs/assets/ops-agent.svg)

<p align="center"><strong>简体中文</strong> · <a href="README.en.md">English</a></p>

**Ops Agent** 帮值班人员回答三个问题。Pod 为什么起不来？上次怎么修的？这次真的恢复了吗？

**[打开交互演示](https://anthonyz5527083.github.io/ops-agent/?lang=zh)** · [下载插件](https://github.com/Anthonyz5527083/ops-agent/releases/tag/v0.2.0) · [部署值班台](deploy/oncall/README.md)

浏览器里试一次挂载失败、内存耗尽、镜像拉取失败或退出码 137。演示只用模拟数据，无需登录、集群和 API 密钥。

![值班台案例库，展示配置挂载失败和模拟进风高温的故障证据与复验结果](docs/assets/oncall-dashboard.png)

*本地 k3d 实测中，13 次 `FailedMount` 告警归为一条案例。同节点的模拟高温告警单独复验。*

| 功能 | 值班时能看到什么 |
| --- | --- |
| 告警归并 | 按 Pod UID 和故障类型合并事件，结合容器状态与日志定位问题 |
| 硬件信号 | 导入 Prometheus 数据，分开查看同节点的温度、风扇转速和 GPU ECC 异常 |
| 受控修复 | 仅支持实验样例。审批后复查配置版本和节点风险，连续两次就绪并读到 `mount-ok` 才算恢复 |
| 知识库 | 自动查找近 30 天相似案例，区分实际处置、人工记录和仅观察到的恢复 |
| 值班交接 | 搜索历史案例，查看处置时间线，下载交接摘要或把知识库带到终端 |

## kubectl why

只想排查一个 Pod 时，无需安装集群组件。下载 [Windows / Linux x64 插件](https://github.com/Anthonyz5527083/ops-agent/releases/tag/v0.2.0) 放入 `PATH`，或用 **Go 1.26+** 安装。

```sh
go install github.com/Anthonyz5527083/ops-agent/cmd/kubectl-why@v0.2.0
```

确保 `GOBIN` 或默认的 `GOPATH/bin` 在 `PATH` 中。第一条使用内置样例，第二条请替换成你有权读取的目标。

```sh
kubectl why --demo mount --lang zh
kubectl why checkout-7d9c -n shop --context dev --lang zh
```

插件只读取目标 Pod 和 Warning 事件，不读取 Secret、应用日志或修改资源。事件不完整会标记 `Partial`，仅有退出码 137 时不会断言 OOM。[安装、权限与知识库联查](cmd/kubectl-why/README.md)

## 一条命令部署本地值班台

需要 Go 1.26+、Docker、k3d 和 kubectl。Linux 或 WSL 用户首次获取源码后，在仓库根目录运行 `sh deploy/oncall/start.sh`。

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent
sh deploy/oncall/start.sh
```

脚本会创建或复用 `k8sgpt-lab`，保留当前 context。打开[本地值班台](http://127.0.0.1:18090/)，等待样例出现 `FailedMount`。默认采集只读，修复仅限隔离样例并需额外授权和审批。`Ctrl+C` 只停止转发。已有源码也可用 `go run ./cmd/kubectl-why --demo mount --lang zh` 离线体验。

[部署与实验审批](deploy/oncall/README.md) · [命令行与 Web](docs/CLI.md) · [评测结果](docs/EXPERIMENT.md) · [MIT](LICENSE)
