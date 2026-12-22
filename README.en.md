![Ops Agent · Kubernetes on-call desk](docs/assets/ops-agent.svg)

<p align="center"><a href="README.md">简体中文</a> · <strong>English</strong></p>

**Ops Agent** groups repeated Kubernetes warnings into one incident with evidence, suggested fixes and recovery checks.

![On-call dashboard showing evidence and recovery checks for a missing configuration key and a simulated inlet temperature spike](docs/assets/oncall-dashboard.png)

*In the local k3d lab, Ops Agent grouped 13 `FailedMount` warnings into one incident and verified recovery from a simulated temperature spike separately.*

| Feature | What you can do |
| --- | --- |
| Triage | Group events by Pod UID and failure type, then check container status and logs. |
| Hardware signals | Import Prometheus samples for inlet temperature, fan speed and GPU ECC errors on the same node. |
| Lab repair | After approval, the agent rechecks node risks and the config version. Recovery requires two Ready checks and a `mount-ok` log line. |
| Handoff | Search past incidents, review the timeline and download a shift summary. |

## Try the offline demo

Replay a mount failure with **Go 1.26+**. No cluster or API key required. Look for `startup_observed` in the output.

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent
go run ./cmd/mount-check -demo
```

## Deploy to local Kubernetes

Run from the repo root on **Linux or WSL (amd64)** with Go, Docker, k3d and kubectl installed. Skip cluster creation if the lab already exists.

```bash
k3d cluster create k8sgpt-lab \
  --kubeconfig-switch-context=false
sh deploy/oncall/start.sh
```

Open the [on-call desk](http://127.0.0.1:18090/). The lab deliberately triggers `FailedMount` on first launch. The agent starts read-only. Press `Ctrl+C` to stop port forwarding.

[Deployment and approvals](deploy/oncall/README.en.md) · [CLI and web app](docs/CLI.en.md) · [Evaluation](docs/experiments/v1/report.md) · [MIT](LICENSE)
