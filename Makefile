# Keep in step with .github/workflows: CI runs the same commands.
GOLANGCI_LINT_VERSION := v2.14.0

.PHONY: help test cover lint build dry-run fmt

help: ## List the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-8s %s\n", $$1, $$2}'

test: ## go vet and the tests with the race detector
	go vet ./...
	go test -race ./...

cover: ## The tests, failing when statement coverage is under 100%
	go vet ./...
	./scripts/cover.sh 100

lint: ## golangci-lint, the version CI uses
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run ./...

build: ## Build the binary into bin/
	CGO_ENABLED=0 go build -trimpath -o bin/ollama-usage-exporter .

dry-run: build ## Read your account and print the series (needs OLLAMA_API_KEY in the environment)
	DRY_RUN=1 ./bin/ollama-usage-exporter

fmt: ## gofmt the code
	gofmt -w .
