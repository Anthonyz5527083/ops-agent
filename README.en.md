![Ops Agent · Kubernetes on-call desk](docs/assets/ops-agent.svg)

<p align="center"><a href="README.md">简体中文</a> · <strong>English</strong></p>

**Ops Agent** helps on-call engineers answer three questions. Why is this Pod stuck? What worked last time? Did it recover?

**[Try the interactive demo](https://anthonyz5527083.github.io/ops-agent/?lang=en)** · [Download the plugin](https://github.com/Anthonyz5527083/ops-agent/releases/tag/v0.2.0) · [Deploy the desk](deploy/oncall/README.en.md)

Practice a failed mount, an OOM kill, an image pull failure or an ambiguous exit 137 in your browser. All inputs are synthetic. No sign-in, cluster or API key required.

![On-call dashboard showing evidence and recovery checks for a missing configuration key and a simulated inlet temperature spike](docs/assets/oncall-dashboard.png)

*In the local k3d lab, Ops Agent grouped 13 `FailedMount` warnings into one incident and verified recovery from a simulated temperature spike separately.*

| Feature | What you can do |
| --- | --- |
| Triage | Group events by Pod UID and failure type, then check container status and logs. |
| Hardware signals | Import Prometheus samples for inlet temperature, fan speed and GPU ECC errors on the same node. |
| Lab repair | After approval, the agent rechecks node risks and the config version. Recovery requires two Ready checks and a `mount-ok` log line. |
| Knowledge | Recall similar verified incidents from the last 30 days. Review recorded actions, operator notes and recoveries with no known fix separately. |
| Handoff | Search incidents, review the timeline and download a shift summary or bring history to the terminal. |

## kubectl why

Investigate one Pod without installing anything in your cluster. Put the [Windows or Linux x64 plugin](https://github.com/Anthonyz5527083/ops-agent/releases/tag/v0.2.0) on your `PATH` or install with **Go 1.26+**.

```sh
go install github.com/Anthonyz5527083/ops-agent/cmd/kubectl-why@v0.2.0
```

Make sure `GOBIN` or the default `GOPATH/bin` is on `PATH`. The first example runs offline. Replace the second example with a target you can read.

```sh
kubectl why --demo mount
kubectl why checkout-7d9c -n shop --context dev
```

The plugin reads the Pod and Warning events. It makes no changes and reads no application logs or Secrets. It flags incomplete events as `Partial` and treats exit 137 alone as inconclusive. [Installation, access and history](cmd/kubectl-why/README.md)

## One-command local deployment

Install Go 1.26+, Docker, k3d and kubectl on Linux or WSL. Run `sh deploy/oncall/start.sh` from the repository root.

```bash
git clone https://github.com/Anthonyz5527083/ops-agent.git
cd ops-agent
sh deploy/oncall/start.sh
```

The script creates or reuses `k8sgpt-lab` and keeps your current context. Open the [local desk](http://127.0.0.1:18090/) and wait for the sample `FailedMount`. The live desk uses Chinese labels. Collection is read-only. The single lab repair requires a separate permission grant and approval. `Ctrl+C` stops forwarding. For a source-only offline trial run `go run ./cmd/kubectl-why --demo mount`.

[Deployment and approvals](deploy/oncall/README.en.md) · [CLI and web app](docs/CLI.en.md) · [Evaluation](docs/experiments/v1/report.md) · [MIT](LICENSE)
