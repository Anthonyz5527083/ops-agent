# ops-agent

[中文](README.md) · English

Practice troubleshooting tool. Paste a K8s / service error; it runs `plan → tool_call → observe → answer` with read-only tools and prints a likely cause plus suggested commands. Failed tools retry; sessions go under `data/`.

Demo and eval use `testdata/fixtures/`. Set `OPENAI_API_KEY` for an OpenAI-compatible planner; otherwise the local stub runs.

Tools are read-only. Args like `delete`, `apply`, and `kubectl exec` return an error.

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
