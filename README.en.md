# ops-agent

[中文](README.md) · English

A read-only Kubernetes troubleshooting agent in Go. Investigate a pod with client-go or kubectl, save an incident for offline replay or use the bundled fixtures. The CLI and React web interface share the same loop. Rules and native model planners return a diagnosis with source lines for review.

## Quick start

Go 1.26+ for client-go v0.37.4.

```bash
make test
make demo
make eval        # scripted regression
make evidence    # offline rules
go run ./cmd/ops-agent run -planner rules -case oom
go run ./cmd/ops-agent run -planner rules -case incident-06
```

Both examples have exit code 137. Only the first has a recorded termination reason of OOMKilled. The second returns `unknown`. A citation such as `[1:9 get_pod_status]` refers to line 9 of the first observation.

## Development roadmap

**Stage 5 is complete.** The native reader pins the pod UID for each investigation. K3s tests cover missing mounts, same-name replacement and denied reads.

| Stage | Status | Deliverable and acceptance check |
|---|---|---|
| 1 · Go investigation loop | Complete | CLI, read-only registry, step limits, retries and session storage. Run 15 scripted checks with `make eval`. |
| 2 · Grounded model planning | Complete | DeepSeek function calls, batch validation, structured diagnoses and citations. Run `make evidence` for five incident classes and two counterexamples. |
| 3 · Live collection and replay | Complete | CLI, HTTP and React share the same investigation loop. Live and recorded diagnoses and citations matched for six isolated K3s pods. Run `make replay` on the six bundled snapshots. |
| 4 · Controlled evaluation | Complete | Two live DeepSeek repetitions on 14 frozen incidents. [Inspect the paired results](docs/experiments/v1/report.md) and verify the JSON report offline. |
| 5 · Go service reliability | Complete | Native client, [scoped RBAC](deploy/rbac.yaml), UID filtering, cancellation and admission control. Run `make race` and `make replay-client-go`. |
| 6 · Multi-source investigation | Next | Correlate Prometheus metrics with Loki logs over the incident window. Test missing, stale and conflicting observations and record failures for replay. |

### Measuring the effect of the agent

On 2026-12-18 we compared three configurations of `deepseek-flash` and an offline baseline. Each saw the same 14 synthetic alerts twice, with no model fallback. The three model arms shared a backend fingerprint, temperature and per-trial token ceiling.

| Group | Correct | False positives | Correct abstentions | Citation checks | P50 | Tokens |
|---|---:|---:|---:|---:|---:|---:|
| A · Alert only | 14/28 | 0/8 | 8/8 | — | 856 ms | 7,776 |
| B · Fixed status, events and logs | 28/28 | 0/8 | 8/8 | 22/22 | 833 ms | 12,706 |
| C · Agent-selected tools | 18/28 | 2/8 | 4/8 | 14/22 | 1,450 ms | 40,177 |
| Offline rules | 28/28 | 0/8 | 8/8 | 22/22 | <1 ms | 0 |

B gained 14 correct verdicts over A. C lost 10 against B and used 3.16 times as many tokens. Seven responses cited unavailable lines, one violated a JSON field type and two mapped a scheduling taint to CPU shortage. Rules also saturated the benchmark. These repeated synthetic cases cannot establish production accuracy.

```bash
# Offline audit and baseline
go run ./cmd/ops-agent compare -verify docs/experiments/v1/report.json
go run ./cmd/ops-agent compare
# Billable. Requires DEEPSEEK_API_KEY
go run ./cmd/ops-agent compare -live -repeat 2 -budget 6144
```

See [method and cost](docs/EXPERIMENT.md), [per-case results](docs/experiments/v1/report.md) and [frozen snapshot data](testdata/holdout/v1.json). Reserve a new holdout for future changes.

## Web and live investigations

Build the frontend with Node.js 24 and run the server from the repository root.

```bash
cd web
npm ci
npm run build
cd ..
go run ./cmd/ops-agent serve -planner rules
```

Open [the local UI](http://127.0.0.1:8080) to diagnose a case, review sessions or run the 15 scripted checks. Without a frontend build, the server still provides the API. The standalone UI labels its bundled replay data when disconnected. The server has no authentication. Keep it on localhost.

Use `-source client-go` with a trusted kubeconfig for direct reads. The [example role](deploy/rbac.yaml) grants its service account access to `ops-lab/sample`, its logs and the namespace event list. Configure the corresponding credentials separately. Only the kubectl source exposes live metrics. See [design and K3s observations](docs/CLIENT_GO.md).

```bash
go run ./cmd/ops-agent run -source client-go -namespace ops-lab -pod sample -timeout 20s -record
go run ./cmd/ops-agent serve -source client-go -namespace ops-lab -pod sample -max-inflight 4
make replay-client-go
```

The default timeout is three minutes per investigation. The server allows four concurrent runs by default and returns HTTP 429 at capacity. The source defaults to `fixture`. Select it with `-source` or `OPS_AGENT_SOURCE`. Source `auto` picks kubectl if it is on PATH. Verify your current context and use an authorized test pod. Replace the example target and the recorded folder name as appropriate.

```bash
kubectl config current-context
go run ./cmd/ops-agent run -source kubectl -namespace ops-lab -pod unit-4 -planner rules -record
go run ./cmd/ops-agent run -source fixture -fixtures data/learned -case "recorded-folder" -planner rules
go run ./cmd/ops-agent serve -source kubectl -namespace ops-lab -pod unit-4 -planner rules
```

The server operator pins the namespace and pod. The kubectl source uses get, describe, logs and optionally top for pod and node metrics. Sessions under `data/` include raw input and tool output even without recording. Only use trusted directories and data approved for the chosen provider. CLI `-record`, the web checkbox or `POST /api/run` with `"record":true` writes successful observations as replay files and `meta.json` under `data/learned/`. Set `-learned` to change this path. Replays require explicit selection.

## Planners

- `rules` checks status, events and logs in a stable order. It ignores case labels, abstains on missing or conflicting signals and reports an error if there is no usable output.
- `evidence` collects a fixed set of observations for an offline summary and retries each failed tool once.
- `legacy` retains the original OpenAI-compatible JSON protocol with free fixture selection and no citation checks. It is excluded from evaluation.
- `stub` selects scripted steps and answers by case ID. It demonstrates retries and remains the default for `eval`.
- `deepseek` uses `DEEPSEEK_API_KEY` with the [official API](https://api-docs.deepseek.com/) and defaults to `deepseek-flash`. Override with `DEEPSEEK_MODEL`.
- `openai` retains the compatible endpoint settings `OPENAI_API_KEY`, `OPENAI_BASE_URL` and `OPS_AGENT_MODEL`.
- `auto` is the default for `run` and `serve`. Live kubectl and client-go runs use offline rules in this mode. For fixtures it selects DeepSeek with `OPS_AGENT_LLM=deepseek`, otherwise the compatible endpoint with an OpenAI key or `OPS_AGENT_LLM=openai`, otherwise rules. Model failures in this mode trigger a visible per-step rules fallback.

Explicit model modes never fall back. Each model request sends the user input and numbered observations to the configured provider. Use the following only with permission to send that data and incur API charges.

```bash
go run ./cmd/ops-agent run -planner deepseek -case oom
go run ./cmd/ops-agent eval -planner deepseek -data data/deepseek
```

## Evaluation

To replay six [recorded K3s lab incidents](testdata/k3s/README.md) without a running cluster, use `go run ./cmd/ops-agent eval -planner rules -fixtures testdata/k3s -cases testdata/eval/k3s.json -data data/k3s-rules`. These snapshots were collected from deliberately configured pods on an isolated K3s node. The remaining examples use synthetic fixtures.

```bash
go run ./cmd/ops-agent eval -planner rules
go test ./internal/eval -run 'TestSwappedFixtures|TestDeepSeekGrounding' -v
```

For the native DeepSeek and OpenAI planners the host selects the case and withholds case IDs, error paths and expected results. A model response can request several distinct parameterless tools. The host validates the batch and charges one step per tool. The native reader can run calls concurrently and records observations in request order. Session JSON records provider-reported token counts in `model_usage` for successfully parsed responses. The prompt and citation resolver share complete lines in the first 1,200 bytes of each successful observation. The host resolves 1–5 distinct citations per known diagnosis. A valid line number establishes provenance only.

| Dataset | Offline result | Checks |
|---|---|---|
| `grounded.json` (default for rules and model evaluation) | rules 7/7, 4 steps on average | Exact diagnosis, required tools, cited source and text in 6 cases. Includes insufficient and conflicting evidence. |
| `blind.json` | rules 5/5 | Identical prompts, required tools and cause keywords. |
| `cases.json` (default for stub) | stub 15/15, 5.33 steps on average | Scripted regression, including a retry after a missing log file. |

Errors and exhausted runs fail. Keyword scoring can misread negations. The swap test reverses OOM and CPU scheduling records without changing folder names. The DeepSeek test intercepts HTTP locally. These are synthetic regression checks and do not measure live model accuracy.

## License

MIT
