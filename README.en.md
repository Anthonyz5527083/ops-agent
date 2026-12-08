# ops-agent

[中文](README.md) · English

Small practice project: paste a K8s / service error, it loops `plan → tool_call → observe → answer` with read-only tools, then prints a likely cause and suggested commands. Failed tools retry once; session files go under `data/`.

Default path uses `testdata/fixtures/` — no real cluster, no API key. Set `OPENAI_API_KEY` if you want an OpenAI-compatible planner; on failure it falls back to the local stub.

Tools refuse write-like args (`delete`, `apply`, `kubectl exec`, …). This will not mutate your cluster.

Numbers below are from a local `make eval` run.

## Quick start

Go 1.22+.

```bash
make test
make demo
make eval
./bin/ops-agent run -case crashloop
```

## Eval (local stub, no API key)

| | |
|---|---|
| cases | 15 |
| tool-hit rate | **100%** |
| cause-hit rate | **100%** |
| avg steps | **5.33** |

## License

MIT
