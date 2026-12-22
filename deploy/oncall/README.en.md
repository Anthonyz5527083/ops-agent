# Local on-call desk

[Project home](../../README.en.md) · [中文](README.md)

## Start the lab

Run from the repository root on Linux or WSL (amd64). Install Go 1.26+, Docker, k3d and kubectl. Skip the first command if the cluster already exists.

```sh
k3d cluster create k8sgpt-lab --kubeconfig-switch-context=false
sh deploy/oncall/start.sh
```

Open [127.0.0.1:18090](http://127.0.0.1:18090/). The dashboard uses Chinese labels. Ctrl+C stops the forward. Rerunning the script reopens the existing deployment and its history.

| Manifest | Purpose |
| --- | --- |
| [00-lab.yaml](00-lab.yaml) | Creates a sample in `opsdesk-lab-1223`. Its missing `mode` key deliberately triggers `FailedMount`. |
| [10-agent.yaml](10-agent.yaml) | Installs one agent, read-only collection permissions and a 128 MiB PVC. A default storage class is required. |
| [20-lab-executor.yaml](20-lab-executor.yaml) | Optional patch access to `demo-settings` only. Startup skips this manifest. |

## Optional repair exercise

Use a dedicated lab. Confirm the case ID, sample UID, config version and 30-minute window in the dashboard. The lab records decisions in a ConfigMap. Production needs a separate approval identity and audit trail. Use a second PowerShell 7.2+ terminal.

```powershell
$k = @('--context','k3d-k8sgpt-lab','-n','opsdesk-lab-1223')
kubectl @k get pods,events,pvc
kubectl @k get configmap demo-settings -o yaml
```

To **reject**, run `./deploy/oncall/decide.ps1 -CaseID (Read-Host 'Case ID') -Action reject` and enter the code when prompted. This ends the plan.

<details>
<summary>Approve the lab fix and revoke the temporary grant</summary>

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

Expect `no` from the permission check. If the terminal exits abruptly, check and revoke the temporary binding. The only supported fix adds `mode=safe`. A changed config, expired approval or unresolved hardware risk on the same node triggers manual review.

Wait for two consecutive Ready observations of the same UID with a `mount-ok` log line. Run `./deploy/oncall/check-lab.ps1 -Port 18091` with permission to impersonate the lab service account. Keep plan codes and live API responses private.

</details>

## Metrics and exports

```bash
go run ./cmd/metrics-bridge \
  -map cmd/metrics-bridge/testdata/bindings.json \
  -input cmd/metrics-bridge/testdata/matrix.json \
  -at 2026-12-22T18:22:01Z
```

- The [bridge](../../cmd/metrics-bridge) reads Prometheus matrix files and prints a simulated patch by default. An external collector must write to `opsdesk-sensors` separately. Use `-external` without `-at` only for trusted, mapped devices.
- Empty input means no sensors are configured. Simulated readings cannot clear external alarms.
- While forwarding, run `./deploy/oncall/export-lab.ps1 -OutFile shift.html` to save an offline page. It strips plan codes but keeps node and incident details. Treat exports as internal data.
