# ops-agent

[中文](README.md) · English

Small read-only troubleshooting agent loop for resume / practice: paste a K8s or service error, it runs `plan → tool_call → observe → answer`, calls read-only tools, then returns a likely cause plus suggested commands. Tool failures retry once; session state lands under `data/`.

Default path needs **no cluster and no API key**. Demo and eval use canned files under `testdata/fixtures/`. Optional OpenAI-compatible planner if `OPENAI_API_KEY` is set; on failure it falls back to the stub.

Tools refuse write-like args (`delete`, `apply`, `kubectl exec`, …) on purpose.

Numbers below are from a local `make eval` run, not production accuracy.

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
