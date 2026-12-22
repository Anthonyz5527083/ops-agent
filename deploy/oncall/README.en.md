# Local on-call desk

[Project home](../../README.en.md) · [中文](README.md)

## Start the lab

Run from the repository root with Go 1.26+, Docker running Linux containers, k3d and kubectl. Tested on WSL / amd64. The script also recognizes arm64 Docker servers. With Windows tools in WSL, use a Windows-mounted checkout and match k3d.exe with kubectl.exe so both use the same config.

```sh
sh deploy/oncall/start.sh
```

Open [127.0.0.1:18090](http://127.0.0.1:18090/). The dashboard uses Chinese labels. Ctrl+C stops the forward. Rerunning the script reopens the existing deployment and its history.

First launch downloads dependencies and images. If needed it creates `k8sgpt-lab` in local Docker with API port `127.0.0.1:16550` and keeps your selected context. Reserve `k3d-k8sgpt-lab` for this local lab. A missing context for an existing cluster, an unrelated namespace or a temporary executor binding will stop setup. It upgrades 0.1.x automatically. Use `sh deploy/oncall/start.sh --upgrade` to rebuild the same version. Upgrades preserve the sample, input maps and PVC. Stopping the forward leaves the cluster and storage running.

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

## Recall a fix

Open **知识库** to search by failure, node or resolution. Entries require two successful recovery checks. A recovery without a recorded action is labeled as observation only. Active incidents recall up to three earlier cases of the same type and source from the past 30 days, favoring the same target and known actions. A missing mount key must match both ConfigMap and key. Simulated and external sensor records stay separate. Matches never execute a fix.

A curator can add a single line to a verified case using PowerShell 7.3+ and patch access to `opsdesk-notes`. The `opsdesk-curator` Role is unbound. The agent can only read notes. Add `-DryRun` to preview or use `-Text '-'` to retract a note. Notes live in a ConfigMap and the PVC. Keep credentials and raw logs out.

```powershell
./deploy/oncall/note.ps1 -CaseID (Read-Host 'Case ID') -Text 'Checked the manifest and restored the required key.'
```

Choose **导出知识库** to save `knowledge.json`. It contains node names, resource names and actions. Operator notes can be excluded and are omitted from shift summaries. Use only trusted exports from the original cluster. Namespace validation cannot distinguish clusters with identical namespaces. Keep exports private.

```sh
kubectl why sample --context k3d-k8sgpt-lab -n opsdesk-lab-1223 --history knowledge.json
```

A healthy sample should report `Ready` with no history suggested for stale warnings. The `opsdesk-cases` PVC persists across restarts. Deleting storage or the cluster can lose the archive. Monitor space as there is no automatic pruning.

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
