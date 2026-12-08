# ops-agent

[中文](README.md) · English

Practice troubleshooting loop: paste a K8s / service error, run `plan → tool_call → observe → answer` with read-only tools, print a likely cause and suggested commands. Failed tools retry; session files go under `data/`.

Demo and eval use `testdata/fixtures/`. Set `OPENAI_API_KEY` for an OpenAI-compatible planner; otherwise the local stub is used.

Tools are read-only and reject args like `delete`, `apply`, and `kubectl exec`.

## Quick start

Go 1.22+.

```bash
make test
make demo
make eval
./bin/ops-agent run -case crashloop
```

## Eval (local stub)

| | |
|---|---|
| cases | 15 |
| tool-hit rate | **100%** |
| cause-hit rate | **100%** |
| avg steps | **5.33** |

## License

MIT
