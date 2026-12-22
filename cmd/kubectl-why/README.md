# kubectl why

[中文首页](../../README.md) · [English home](../../README.en.md) · [Interactive lab](https://anthonyz5527083.github.io/ops-agent/?lang=en)

## 安装与试跑

下载 [v0.2.0](https://github.com/Anthonyz5527083/ops-agent/releases/tag/v0.2.0) 中对应系统的 x64 包，用 `SHA256SUMS` 核对压缩包，解压后将 `kubectl-why` 或 `kubectl-why.exe` 放入 `PATH`。在 Windows 使用 `Get-FileHash`，在 Linux 使用 `sha256sum`。Windows 版 kubectl 配 Windows 版插件。没有 kubectl 也能直接执行插件文件。

其他平台可用 Go 1.26+ 从源码安装。安装后把 `go env GOBIN` 显示的路径加入 `PATH`。若为空，使用 `go env GOPATH` 首个目录下的 `bin`。在仓库根目录执行以下命令。

```sh
go run ./cmd/kubectl-why --demo mount --lang zh
go install ./cmd/kubectl-why
kubectl why --demo exit137 --lang zh
```

实查需可信 kubeconfig，未指定目标时沿用当前 context 和命名空间。只需 `get pods`，建议同时允许 `list events`。读取事件受限时仍可检查容器状态。只将本机原集群导出的可信知识库传给 `--history`。详情见[值班台说明](../../deploy/oncall/README.md)。

## Install and run

Download the [x64 package](https://github.com/Anthonyz5527083/ops-agent/releases/tag/v0.2.0) for your system. Check the archive against `SHA256SUMS` using `sha256sum` or `Get-FileHash`, extract it and put `kubectl-why` or `kubectl-why.exe` on `PATH`. Match the OS of your kubectl binary. You can also invoke the executable directly without kubectl.

With Go 1.26+, run `go install ./cmd/kubectl-why` in a checkout. Add the directory from `go env GOBIN` to `PATH` or, when empty, the `bin` directory under the first `go env GOPATH` entry. Use `kubectl plugin list` to check discovery.

```sh
kubectl why --demo mount
kubectl why --demo oom -o json
kubectl why --demo image --lang zh
kubectl why --demo exit137
kubectl why sample --context k3d-k8sgpt-lab -n opsdesk-lab-1223 --timeout 15s
kubectl why sample --context k3d-k8sgpt-lab -n opsdesk-lab-1223 --history knowledge.json -o json
```

- Offline examples use synthetic inputs and never load kubeconfig. Regenerate the browser fixtures with `go generate ./internal/demogen`.
- Live reads use a trusted kubeconfig. Pass `--kubeconfig PATH` to select a file. The default context and namespace apply unless overridden. Put plugin flags after `why`.
- Access is scoped to the named Pod (`get pods`) and its Warning events (`list events`). Events are filtered by UID. The plugin checks the Pod UID again before reporting. It refuses a kubeconfig that skips TLS verification.
- The default timeout is 15 seconds. Missing event permissions or incomplete pagination (up to five pages of 200) sets `Partial` and suppresses event-only diagnoses. A successful report exits 0, including when evidence is inconclusive. Invalid arguments and read errors that prevent a report exit 1.
- `--history` reads a trusted [desk export](../../deploy/oncall/README.en.md) up to 8 MiB. Same namespace and original cluster only. A matching record is a lead for an engineer to review. The plugin never executes a stored action.
