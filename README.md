# ollama-usage-exporter

Reads the usage and plan limits of an [Ollama](https://ollama.com) cloud account once, pushes them to
Prometheus with `remote_write`, and exits. Run it every 15 minutes from a Kubernetes CronJob, from
cron, or by hand.

It is one of the `*-usage-exporter` family: every exporter of the family is built on
[llm-usage-kit](https://github.com/vinitu/llm-usage-kit) and emits the same metric schema, so one
dashboard and one set of alerts cover every provider. It is a single static Go binary.

## What it reads

Two calls per run, both with an ollama.com API key:

| Source | Call | What it gives |
|---|---|---|
| `balance` | `GET /api/balance` | Plan limits and credits |
| `usage` | `GET /api/usage?range=30d&group_by=model` | Daily usage per model, summed from the 1st of the month (UTC) |

Ollama answers in two shapes, depending on the plan, and both are read:

- **Legacy plans** report a session limit and a weekly limit as a remaining percentage, and usage as
  request counts only.
- **Current plans** report included credits in USD (balance, allowance, period) and usage with
  `usage_usd` and token counts.

Ollama does not report usage per API key, so every series is per account (and per model where
Ollama gives one). It lists the top models of each day; requests it does not attribute to a listed
model are counted under model `other`, so the models always add up to the total.

## Metrics

The names and labels are defined by [llm-usage-kit](https://github.com/vinitu/llm-usage-kit#metrics).
Every series carries `job`, `instance`, `provider="ollama"` and `account`. This exporter sends:

| Metric | Labels | Plan | Meaning |
|---|---|---|---|
| `llm_plan_info` | `plan` | both | `legacy` or `credits` |
| `llm_limit_used_ratio` | `limit="session"`, `window="session"` | legacy | Used share of the session limit, 0 to 1 |
| `llm_limit_used_ratio` | `limit="weekly"`, `window="week"` | legacy | Used share of the weekly limit |
| `llm_limit_used_ratio` | `limit="included"`, `window="month"` | credits | Used share of the included credits of the billing period |
| `llm_limit_reset_timestamp_seconds` | as above | both | When each limit resets |
| `llm_balance_usd` | `kind="included"` | credits | Included credits left |
| `llm_balance_usd` | `kind="purchased"` | both | Purchased credits left |
| `llm_requests_total` | `model` | both | Requests since the 1st of the month (UTC) |
| `llm_spend_usd` | `model`, `window="month"` | credits | Usage in USD since the 1st of the month (UTC) |
| `llm_tokens_total` | `model`, `token_type` | credits | Tokens since the 1st of the month: `input` (uncached), `cached_input`, `output` |
| `llm_budget_usd` | `window="month"`, `scope="account"` | both | Your own budget, when `BUDGET_USD` is set |
| `llm_exporter_success` | `source` | both | 1 when the source was read in this run, 0 when it failed |
| `llm_exporter_last_success_timestamp_seconds` | `source` | both | When the source was last read |
| `llm_exporter_duration_seconds` | | both | How long the run took |

The billing period of the included credits follows the plan's own reset date, not the calendar
month; `llm_spend_usd` follows the calendar month.

Pushed series have no stale markers. In dashboards and alerts, wrap every metric in
`last_over_time` with a window longer than the schedule:

```promql
last_over_time(llm_limit_used_ratio{provider="ollama"}[30m]) > 0.8
sum by (model) (increase(llm_requests_total{provider="ollama"}[1d]))
```

## Quick start

You need an ollama.com API key (ollama.com → Settings → Keys). To try it without a receiver, use
`DRY_RUN=1`: it reads your account, prints the series and sends nothing.

```bash
go install github.com/vinitu/ollama-usage-exporter@latest
OLLAMA_API_KEY=... DRY_RUN=1 ollama-usage-exporter
```

With Docker:

```bash
docker run --rm -e OLLAMA_API_KEY -e DRY_RUN=1 ghcr.io/vinitu/ollama-usage-exporter:latest
```

To push, set `METRICS_URL` to a Prometheus remote_write receiver and drop `DRY_RUN`:

```bash
OLLAMA_API_KEY=... METRICS_URL=http://localhost:9090/api/v1/write ollama-usage-exporter
```

## Configuration

Everything is configured by environment variables. Nothing else is read.

| Variable | Required | Meaning |
|---|---|---|
| `OLLAMA_API_KEY` | yes | An ollama.com API key. Use one made for this exporter only |
| `OLLAMA_BASE_URL` | no | The API base. Default `https://ollama.com`. For tests and proxies |

And the variables every exporter of the family shares — `METRICS_URL`, `METRICS_USER`,
`METRICS_PASSWORD`, `ACCOUNT_LABEL`, `INSTANCE_LABEL`, `JOB_LABEL`, `BUDGET_USD`, `DRY_RUN` —
described in [llm-usage-kit](https://github.com/vinitu/llm-usage-kit#configuration).

Exit codes: `0` both sources were read and the series reached the receiver; `1` a source failed or
the receiver refused the data (the other source's series are still pushed); `2` the configuration is
wrong, nothing was read or sent.

The API key and the receiver password are never printed or logged, not even in part. Errors name the
method, the path and the HTTP status only.

## Kubernetes

`deploy/kubernetes/cronjob.yaml` is a generic example: every 15 minutes, never twice at the same
time, stopped after 90 seconds, as user 65532 with a read-only root filesystem and no capabilities.

```bash
kubectl create secret generic ollama-usage-exporter --from-literal=api-key='<ollama-api-key>'
kubectl create secret generic ollama-usage-exporter-push \
  --from-literal=url='http://<prometheus-service>.<namespace>.svc:9090/api/v1/write'
kubectl apply -f deploy/kubernetes/cronjob.yaml
```

## Development

```bash
make test      # go vet and the tests with the race detector
make cover     # the same tests, failing under 100% statement coverage (what CI runs)
make lint      # golangci-lint, the version CI uses
make dry-run   # build, then read your account (OLLAMA_API_KEY in the environment)
```

The tests are offline: a fake Ollama serves the answers in `testdata/`, which have the real shape
and invented numbers.

## Releases

Every merge to `main` is tagged, released and built into an image (`ghcr.io/vinitu/ollama-usage-exporter`
and, when configured, Docker Hub) by `vinitu/github-workflows`. The branch prefix sets the bump:
`major/` for major, `feature/` or `features/` for minor, anything else for patch. Never push a tag
by hand.

The image build gets the release tag as the `VERSION` build argument, and the binary reports it in its
User-Agent (`ollama-usage-exporter/v1.2.3 (llm-usage-kit v0.2.0)`). A local `docker build` without
`--build-arg VERSION=...` reports `dev`.

The workflows need the `GHA_RELEASE_TOKEN` secret (a personal access token), and for Docker Hub the
`DOCKERHUB_NAMESPACE` variable plus the `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN` secrets.

## License

MIT
