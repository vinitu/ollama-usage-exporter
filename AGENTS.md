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
| `main.go` | Entry point: `kit.Main` with this exporter's setup |
| `ollama.go` | The two sources (`/api/balance`, `/api/usage`) and how their answers map to the schema |
| `ollama_test.go` | Offline tests against a fake Ollama |
| `testdata/` | Answers in the real shape, with invented numbers |
| `Dockerfile`, `.dockerignore` | Static binary on distroless, cross-compiled (no QEMU) |
| `deploy/kubernetes/cronjob.yaml` | A generic example CronJob |
| `.github/workflows/` | `ci-pr.yml` tests, lints and squash-merges; `ci-main.yml` tags, releases and publishes the image |

## How to test

```bash
make test   # go vet + go test -race
make lint   # golangci-lint v2.14.0, as in CI
```

## Rules

- **Only the schema of llm-usage-kit.** Series are written through `kit.Batch` methods. A metric or
  label the kit does not have is a change to the kit first, then a version bump here.
- **Both answer shapes stay supported**: legacy plans (session and weekly percent, request counts)
  and current plans (USD credits, `usage_usd`, tokens). A fixture of each lives in `testdata/`.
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
