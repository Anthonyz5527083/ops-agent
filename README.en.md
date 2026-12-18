# ops-agent

[中文](README.md) · English

A Go troubleshooting agent for simulated Kubernetes incidents. It reads local pod status, events, application logs and metrics. The rules baseline and model planners return a diagnosis, suggested checks and source lines. Sessions under `data/` contain raw observations. Use trusted directories and sanitized data only. The agent never contacts a cluster or executes repair commands.

## Quick start

Go 1.22+.

```bash
make test
make demo
make eval        # scripted regression
make evidence    # offline rules
go run ./cmd/ops-agent run -planner rules -case oom
go run ./cmd/ops-agent run -planner rules -case incident-06
```

Both examples have exit code 137. Only the first has a recorded termination reason of OOMKilled. The second returns `unknown`. A citation such as `[1:9 get_pod_status]` refers to line 9 of the first observation.

## Planners

- `rules` checks status, events and logs in order. It ignores case labels, abstains on missing or conflicting signals and reports an error if there is no usable output.
- `stub` selects scripted steps and answers by case ID. It demonstrates retries and remains the default for `eval`.
- `deepseek` uses `DEEPSEEK_API_KEY` with the [official API](https://api-docs.deepseek.com/) and defaults to `deepseek-flash`. Override with `DEEPSEEK_MODEL`.
- `openai` retains the compatible endpoint settings `OPENAI_API_KEY`, `OPENAI_BASE_URL` and `OPS_AGENT_MODEL`.
- `auto` is the default for `run` only. It selects DeepSeek with `OPS_AGENT_LLM=deepseek`, otherwise the compatible endpoint with an OpenAI key or `OPS_AGENT_LLM=openai`, otherwise rules. Model failures in this mode trigger a visible per-step rules fallback.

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

The host selects the case and withholds case IDs, error paths and expected results. A model response can request several distinct parameterless tools. The host checks the whole batch before executing it in order, charging one step per tool. Session JSON records provider-reported token counts in `model_usage` for successfully parsed responses. The prompt and citation resolver share complete lines in the first 1,200 bytes of each successful observation. The host resolves 1–5 distinct citations per known diagnosis. A valid line number establishes provenance only.

| Dataset | Offline result | Checks |
|---|---|---|
| `grounded.json` (default for rules and model evaluation) | rules 7/7, 4 steps on average | Exact diagnosis, required tools, cited source and text in 6 cases. Includes insufficient and conflicting evidence. |
| `blind.json` | rules 5/5 | Identical prompts, required tools and cause keywords. |
| `cases.json` (default for stub) | stub 15/15, 5.33 steps on average | Scripted regression, including a retry after a missing log file. |

Errors and exhausted runs fail. Keyword scoring can misread negations. The swap test reverses OOM and CPU scheduling records without changing folder names. The DeepSeek test intercepts HTTP locally. These are synthetic regression checks and do not measure live model accuracy.

## License

MIT
