![Ops Agent · Kubernetes 值班台](docs/assets/ops-agent.svg)

<p align="center"><strong>简体中文</strong> · <a href="README.en.md">English</a></p>

**Ops Agent** 把重复的 Kubernetes 告警归成一条值班记录，列出故障证据、处理建议和恢复结果。

![值班台案例库，展示配置挂载失败和模拟进风高温的故障证据与复验结果](docs/assets/oncall-dashboard.png)

*本地 k3d 实测中，13 次 `FailedMount` 告警归为一条案例。同节点的模拟高温告警单独复验。*

| 功能 | 值班时能看到什么 |
| --- | --- |
| 告警归并 | 按 Pod UID 和故障类型合并事件，结合容器状态与日志定位问题 |
| 硬件信号 | 导入 Prometheus 数据，分开查看同节点的温度、风扇转速和 GPU ECC 异常 |
| 受控修复 | 仅支持实验样例。审批后复查配置版本和节点风险，连续两次就绪并读到 `mount-ok` 才算恢复 |
| 值班交接 | 搜索历史案例，展开处置时间线，下载交接摘要 |

## 本地试跑

使用 **Go 1.26+** 回放挂载故障。无需集群或 API 密钥，看到 `startup_observed` 表示样例已启动。

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent
go run ./cmd/mount-check -demo
```

## 部署到本地 Kubernetes

在 **Linux / WSL（amd64）** 中安装 Go、Docker、k3d 和 kubectl。在仓库根目录运行，已有同名集群时跳过创建步骤。

```bash
k3d cluster create k8sgpt-lab \
  --kubeconfig-switch-context=false
sh deploy/oncall/start.sh
```

打开 [值班台](http://127.0.0.1:18090/)。首次部署会故意触发 `FailedMount`，便于查看排查建议。默认只读，按 `Ctrl+C` 停止端口转发。

[部署与实验审批](deploy/oncall/README.md) · [命令行与 Web](docs/CLI.md) · [评测结果](docs/EXPERIMENT.md) · [MIT](LICENSE)
