# BrokerCore Makefile — common developer and CI workflows.
# Assumes Go on PATH and protoc + protoc-gen-go(-grpc) for regenerating stubs.

SHELL := /bin/bash
MODULE := github.com/ABHIJEET-MUNESHWAR/BrokerCore
COVER_PROFILE := coverage.out
# Exclude generated protobuf code from coverage accounting.
COVER_PKGS := $(shell go list ./... | grep -v '/gen/')

.PHONY: all
all: fmt vet lint test ## Format, vet, lint and test.

.PHONY: proto
proto: ## Regenerate gRPC stubs from proto/.
	protoc --go_out=. --go_opt=module=$(MODULE) \
	       --go-grpc_out=. --go-grpc_opt=module=$(MODULE) \
	       proto/broker/v1/broker.proto

.PHONY: build
build: ## Build the server binary.
	go build -o bin/server ./cmd/server

.PHONY: run
run: ## Run the server locally.
	go run ./cmd/server

.PHONY: test
test: ## Run tests with the race detector and coverage (excludes generated code).
	go test -race -covermode=atomic -coverprofile=$(COVER_PROFILE) $(COVER_PKGS)

.PHONY: cover
cover: test ## Show total coverage of hand-written code.
	@go tool cover -func=$(COVER_PROFILE) | tail -1

.PHONY: bench
bench: ## Run benchmarks.
	go test -run '^$$' -bench=. -benchmem ./...

.PHONY: fmt
fmt: ## Format the codebase.
	gofmt -s -w .

.PHONY: vet
vet: ## Run go vet.
	go vet ./...

.PHONY: lint
lint: ## Run golangci-lint if installed.
	@command -v golangci-lint >/dev/null 2>&1 && golangci-lint run || echo "golangci-lint not installed; skipping"

.PHONY: tidy
tidy: ## Tidy module dependencies.
	go mod tidy

.PHONY: docker
docker: ## Build the Docker image.
	docker build -t brokercore:latest .

.PHONY: help
help: ## Show this help.
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-12s\033[0m %s\n", $$1, $$2}'
