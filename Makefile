.PHONY: help build test test-v fmt vet check coverage clean install dev quick release-check lint

# Variables
MODULE   = github.com/Jethzabell/go-servicenow-client
VERSION  = $(shell cat VERSION)
GOFLAGS  = -v

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  %-20s %s\n", $$1, $$2}'

build: ## Verify the module compiles
	go build $(GOFLAGS) ./...

test: ## Run all tests
	go test ./... -count=1

test-v: ## Run all tests with verbose output
	go test -v ./... -count=1

test-race: ## Run tests with race detector
	go test -race ./... -count=1

fmt: ## Format all Go files
	gofmt -s -w .

vet: ## Run go vet
	go vet ./...

lint: ## Run golangci-lint (if installed)
	@which golangci-lint > /dev/null 2>&1 && golangci-lint run ./... || echo "golangci-lint not installed, skipping"

check: fmt vet lint ## Run all code quality checks

coverage: ## Generate test coverage report
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"
	@go tool cover -func=coverage.out | tail -1

benchmark: ## Run benchmarks
	go test -bench=. -benchmem ./...

clean: ## Remove build artifacts
	rm -f coverage.out coverage.html
	go clean -cache -testcache

install: ## Download dependencies
	go mod download
	go mod verify

tidy: ## Tidy go.mod and go.sum
	go mod tidy

dev: fmt vet test ## Development cycle: format, vet, test

quick: fmt test ## Quick check: format and test

release-check: check test-race coverage ## Full release check: lint, race test, coverage
	@echo ""
	@echo "Module:  $(MODULE)"
	@echo "Version: $(VERSION)"
	@echo "Release check passed"

version: ## Show current version
	@echo $(VERSION)

tag: ## Create a git tag for the current VERSION
	git tag v$(VERSION)
	@echo "Tagged v$(VERSION)"
