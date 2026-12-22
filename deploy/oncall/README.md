# 本地值班台

[项目首页](../../README.md) · [English](README.en.md)

## 启动

从仓库根目录运行。需要 Go 1.26+、Docker、k3d、kubectl 和 Linux / WSL（amd64）。已有同名集群时跳过第一条。

```sh
k3d cluster create k8sgpt-lab --kubeconfig-switch-context=false
sh deploy/oncall/start.sh
```

打开 [127.0.0.1:18090](http://127.0.0.1:18090/)。按 Ctrl+C 只关闭端口转发。再次运行脚本会复用已有部署，保留历史记录。

| 文件 | 作用 |
| --- | --- |
| [00-lab.yaml](00-lab.yaml) | 在 `opsdesk-lab-1223` 创建样例。故意缺少 `mode` 键，等待 `FailedMount` 属于预期行为。 |
| [10-agent.yaml](10-agent.yaml) | 部署单副本 Agent、只读采集权限和 128 MiB PVC。需要默认存储类。 |
| [20-lab-executor.yaml](20-lab-executor.yaml) | 可选。只授予对 `demo-settings` 的 patch 权限。启动脚本不会应用此文件。 |

## 可选的修复演练

只在独立实验中进行。先从值班台核对案例编号、样例 UID、配置版本和 30 分钟有效期。实验用 ConfigMap 记录决定，生产审批身份与审计需另行接入。以下命令在另一个 PowerShell 7.2+ 终端运行。

```powershell
$k = @('--context','k3d-k8sgpt-lab','-n','opsdesk-lab-1223')
kubectl @k get pods,events,pvc
kubectl @k get configmap demo-settings -o yaml
```

**拒绝**时运行 `./deploy/oncall/decide.ps1 -CaseID (Read-Host 'Case ID') -Action reject`，按提示输入计划码。此计划随即失效。

<details>
<summary>批准本次演练，并在写入后撤销临时权限</summary>

```powershell
$id = Read-Host 'Case ID'
$decision = kubectl @k get configmap opsdesk-decision -o json | ConvertFrom-Json
if ($LASTEXITCODE -or $decision.data.approve -or $decision.data.reject) { throw 'Check existing decision' }
if (kubectl @k get rolebinding opsdesk-lab-patch -o name --ignore-not-found) { throw 'Grant already exists' }
if ($LASTEXITCODE) { throw 'Cannot verify permissions' }
try {
  kubectl @k apply -f deploy/oncall/20-lab-executor.yaml
  if ($LASTEXITCODE) { throw 'Grant failed' }
  ./deploy/oncall/decide.ps1 -CaseID $id -Action approve
  foreach ($i in 1..15) {
    Start-Sleep -Seconds 2
    if ((kubectl @k get configmap demo-settings -o jsonpath='{.data.mode}') -ceq 'safe') { break }
  }
} finally {
  kubectl @k delete rolebinding opsdesk-lab-patch --ignore-not-found
  kubectl @k auth can-i patch configmap/demo-settings --as=system:serviceaccount:opsdesk-lab-1223:opsdesk
}
```

权限检查预期为 `no`。若终端异常退出，检查并撤销本次临时绑定。批准仅允许补入 `mode=safe`。配置已变化、审批过期或同节点仍有未复验的外部硬件风险时，转人工核查。

等待同一 UID 连续两次 Ready 且读到 `mount-ok`，再执行 `./deploy/oncall/check-lab.ps1 -Port 18091`。脚本需要当前身份可模拟实验服务账号。不要分享实时计划码或原始案例 API。

</details>

## 导入指标与导出案例

```bash
go run ./cmd/metrics-bridge \
  -map cmd/metrics-bridge/testdata/bindings.json \
  -input cmd/metrics-bridge/testdata/matrix.json \
  -at 2026-12-22T18:22:01Z
```

- [转换器](../../cmd/metrics-bridge) 读取 Prometheus matrix 文件，默认输出模拟补丁。外部采集端要单独写入 `opsdesk-sensors`。真实读数需可信设备映射，去掉 `-at` 并使用 `-external`。
- 仅在确认真实数据源后使用外部标记。空的传感器配置表示未接入。模拟读数不会清除真实告警。
- 端口转发期间，使用 `./deploy/oncall/export-lab.ps1 -OutFile shift.html` 导出脱离集群可读的页面。文件去除计划码，仍含节点和案例信息，请妥善保管。
