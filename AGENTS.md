# AGENTS.md

A guide for people and coding agents who work on this repository.

## What this is

`ollama-usage-exporter` reads an Ollama cloud account's usage and plan limits once, pushes them as
Prometheus metrics with `remote_write`, and exits. It is a member of the `*-usage-exporter` family:
the metric schema, the push, the configuration and the exit codes live in
[llm-usage-kit](https://github.com/vinitu/llm-usage-kit); this repository only talks to Ollama.

## Layout

| Path | What it is |
|---|---|
| `main.go` | Entry point: runs the kit with this exporter's description |
| `ollama.go` | `setup`: the key, the base URL and the two sources |
| `balance.go` | `GET /api/balance`: plan limits and credits, legacy and credit plans |
| `usage.go` | `GET /api/usage`: month-to-date requests, spend and tokens per model |
| `ollama_test.go` | The whole exporter against a fake Ollama that serves `testdata/` |
| `balance_test.go`, `usage_test.go` | The mapping of one answer to series, shape by shape, with no HTTP |
| `main_test.go` | The exit code and the exporter description |
| `scripts/cover.sh` | The coverage gate of `make cover` and CI |
| `testdata/` | Answers in the real shape, with invented numbers |
| `Dockerfile`, `.dockerignore` | Static binary on distroless, cross-compiled (no QEMU) |
| `deploy/kubernetes/cronjob.yaml` | A generic example CronJob |
| `.github/workflows/` | `ci-pr.yml` tests, lints and squash-merges; `ci-main.yml` tags, releases and publishes the image |

## How to test

```bash
make test    # go vet + go test -race
make cover   # the same tests, failing under 100% statement coverage (what CI runs)
make lint    # golangci-lint v2.14.0, as in CI
```

## Rules

- **Only the schema of llm-usage-kit.** Series are written through `kit.Batch` methods. A metric or
  label the kit does not have is a change to the kit first, then a version bump here.
- **Both answer shapes stay supported**: legacy plans (session and weekly percent, request counts)
  and current plans (USD credits, `usage_usd`, tokens). A fixture of each lives in `testdata/`.
- **Every statement is tested.** CI fails under 100% statement coverage. A new answer shape gets a
  case in `balance_test.go` or `usage_test.go`; an answer that cannot be read correctly is refused
  with an error, never guessed at and never dropped in silence.
- **Never print or log the API key.** Read it with `env.Secret`; the kit redacts it and reports HTTP
  errors by status only. The tests fail when the key appears in any output.
- **No private data in the repository.** Fixtures keep Ollama's shape and model names; every number
  is invented. Never paste a real answer.
- **Configuration is environment only**, listed in the README.
- Keep the workflows small. Every CI minute counts.
- **Releases are automatic; never push a tag by hand.** The merge of a pull request tags, releases and
  publishes the image through `vinitu/github-workflows`, pinned by tag. The branch prefix sets the bump
  (`major/`; `feature/` or `features/` for minor; anything else patch). Merging and tagging use the
  `GHA_RELEASE_TOKEN` secret; the image uses `DOCKERHUB_NAMESPACE` (variable), `DOCKERHUB_USERNAME`
  and `DOCKERHUB_TOKEN` (secrets).
