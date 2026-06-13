BINARY      := slo-exporter
PKG         := ./...
CMD         := ./cmd/slo-exporter
IMAGE       := slo-exporter
GO          := go

.DEFAULT_GOAL := build

.PHONY: build
build: ## Compile the binary into ./bin
	$(GO) build -o bin/$(BINARY) $(CMD)

.PHONY: run
run: ## Run against a local Prometheus and slos.yaml
	$(GO) run $(CMD) --config slos.yaml

.PHONY: test
test: ## Run all tests
	$(GO) test -race $(PKG)

.PHONY: cover
cover: ## Run tests with coverage and write coverage.txt
	$(GO) test -race -coverprofile=coverage.txt -covermode=atomic $(PKG)
	$(GO) tool cover -func=coverage.txt | tail -1

.PHONY: vet
vet: ## Run go vet
	$(GO) vet $(PKG)

.PHONY: fmt
fmt: ## Format the codebase
	gofmt -w .

.PHONY: fmt-check
fmt-check: ## Fail if any file is not gofmt-clean
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "unformatted files:"; echo "$$out"; exit 1; fi

.PHONY: lint
lint: ## Run golangci-lint (must be installed)
	golangci-lint run

.PHONY: tidy
tidy: ## Tidy go.mod / go.sum
	$(GO) mod tidy

.PHONY: docker
docker: ## Build the container image
	docker build -t $(IMAGE):latest .

.PHONY: check
check: fmt-check vet test ## Run the full local verification suite

.PHONY: clean
clean: ## Remove build artifacts
	rm -rf bin dist coverage.txt

.PHONY: help
help: ## List available targets
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}'
