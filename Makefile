.PHONY: help check-go build build-all test test-race test-cover cover tidy lint fmt vet \
	clean install run run-cmd dev status update-list update-dry check \
	docker-build docker-run docker-dev docker-prod docker-clean docker-push docker-tag

# Build variables
BINARY_NAME ?= whiterose
OUTPUT_DIR ?= bin
ARGS ?=
CMD ?=
PROJECTS_CONFIG ?= projects.yaml

# Use the Go from PATH when it works. If the asdf shim is broken (version from
# .tool-versions not installed), fall back to the newest Go installed by asdf.
GO ?= $(shell \
	if go version >/dev/null 2>&1; then echo go; \
	else ls -1d $$HOME/.asdf/installs/golang/*/go/bin/go 2>/dev/null | sort -V | tail -1; \
	fi)

# When using a Go binary outside PATH, expose its directory to tools that shell
# out to `go` (golangci-lint, gofumpt, ...).
GO_BIN := $(if $(filter go,$(GO)),,$(dir $(GO)))
ifneq ($(GO_BIN),)
export PATH := $(GO_BIN):$(PATH)
endif

# Same fallback for golangci-lint: prefer the PATH binary, otherwise use the
# real binary installed by the asdf Go installation (the shim may be broken).
LINT = $(shell \
	if golangci-lint version >/dev/null 2>&1; then echo golangci-lint; \
	else ls -1d $$HOME/.asdf/installs/golang/*/bin/golangci-lint 2>/dev/null | sort -V | tail -1; \
	fi)
DOCKER_REGISTRY ?= docker.io
DOCKER_IMAGE = $(DOCKER_REGISTRY)/$(BINARY_NAME)
DOCKER_TAG = $(shell git describe --tags --always --dirty 2>/dev/null || echo "latest")

# Default target
help:
	@echo "Available targets:"
	@echo ""
	@echo "Build:"
	@echo "  build        - Build the binary into $(OUTPUT_DIR)/"
	@echo "  build-all    - Build for multiple platforms"
	@echo ""
	@echo "Test / develop locally:"
	@echo "  check-go     - Show which Go toolchain will be used"
	@echo "  test         - Run tests (short)"
	@echo "  test-race    - Run tests with the race detector"
	@echo "  test-cover   - Run tests with coverage summary"
	@echo "  cover        - Open the HTML coverage report"
	@echo "  tidy         - Run go mod tidy"
	@echo "  check        - vet + test (pre-commit sanity)"
	@echo "  dev          - Build and run the CLI (ARGS=...)"
	@echo "  run          - Alias for dev"
	@echo "  run-cmd      - Build and run a command (CMD=\"docker --list\")"
	@echo ""
	@echo "Project management:"
	@echo "  status       - Git status (branch/dirty/ahead/behind) of $(PROJECTS_CONFIG)"
	@echo ""
	@echo "Safe update testing (always dry-run):"
	@echo "  update-list  - List available updates for $(PROJECTS_CONFIG)"
	@echo "  update-dry   - Dry-run go.mod/go-version/docker-image updates"
	@echo ""
	@echo "Code Quality:"
	@echo "  lint         - Run linters ($(LINT))"
	@echo "  fmt          - Format code"
	@echo "  vet          - Run go vet"
	@echo ""
	@echo "Docker:"
	@echo "  docker-build  - Build Docker image"
	@echo "  docker-run    - Run container"
	@echo "  docker-dev    - Run in development mode"
	@echo "  docker-prod   - Run in production mode"
	@echo "  docker-push   - Push image to registry"
	@echo "  docker-clean  - Remove local images"
	@echo ""
	@echo "Utility:"
	@echo "  clean      - Clean build artifacts"
	@echo "  install    - Install binary to GOBIN"
	@echo ""
	@echo "Override the toolchain if needed: make GO=/path/to/go test"

# Show and validate the Go toolchain
check-go:
	@echo "Using GO=$(GO)"
	@$(GO) version || { \
		echo "ERROR: cannot run Go. Install the version from .tool-versions or pass GO=/path/to/go"; \
		exit 1; \
	}

# Build the binary
build: check-go
	@mkdir -p $(OUTPUT_DIR)
	$(GO) build -o $(OUTPUT_DIR)/$(BINARY_NAME) .

# Build for multiple platforms
build-all: check-go
	@mkdir -p $(OUTPUT_DIR)
	GOOS=darwin GOARCH=amd64 $(GO) build -o $(OUTPUT_DIR)/$(BINARY_NAME)-darwin-amd64 .
	GOOS=darwin GOARCH=arm64 $(GO) build -o $(OUTPUT_DIR)/$(BINARY_NAME)-darwin-arm64 .
	GOOS=linux GOARCH=amd64 $(GO) build -o $(OUTPUT_DIR)/$(BINARY_NAME)-linux-amd64 .
	GOOS=windows GOARCH=amd64 $(GO) build -o $(OUTPUT_DIR)/$(BINARY_NAME)-windows-amd64.exe .

# Run tests
test: check-go
	$(GO) test -short ./...

# Run tests with the race detector
test-race: check-go
	$(GO) test -short -race ./...

# Run tests with coverage
test-cover: check-go
	$(GO) test -short -coverprofile=coverage.out -covermode=atomic ./...
	$(GO) tool cover -func=coverage.out

# Open the HTML coverage report
cover: test-cover
	$(GO) tool cover -html=coverage.out

# Update module dependencies
tidy: check-go
	$(GO) mod tidy

# Pre-commit sanity check
check: vet test

# Run linters (requires golangci-lint)
lint:
	$(LINT) run ./...

# Format code
fmt: check-go
	$(GO) fmt ./...
ifneq (,$(shell command -v gofumpt 2>/dev/null))
	gofumpt -w .
endif

# Run go vet
vet: check-go
	$(GO) vet ./...

# Clean build artifacts
clean:
	rm -rf $(OUTPUT_DIR)
	rm -f coverage.out

# Install binary to GOBIN
install: build
	$(GO) install .

# Build and run CLI
run: build
	./$(OUTPUT_DIR)/$(BINARY_NAME) $(ARGS)

# Development alias
dev: run

# Run specific command
run-cmd: build
	./$(OUTPUT_DIR)/$(BINARY_NAME) $(CMD)

# Show git status for every configured project (read-only)
status: build
	./$(OUTPUT_DIR)/$(BINARY_NAME) status -c $(PROJECTS_CONFIG)

# List available updates across the configured projects (read-only)
update-list: build
	./$(OUTPUT_DIR)/$(BINARY_NAME) update -c $(PROJECTS_CONFIG) --go-mod --list

# Dry-run updates across the configured projects (never writes to the repos)
update-dry: build
	./$(OUTPUT_DIR)/$(BINARY_NAME) update -c $(PROJECTS_CONFIG) --go-mod --dry-run
	./$(OUTPUT_DIR)/$(BINARY_NAME) update -c $(PROJECTS_CONFIG) --go-version --dry-run
	./$(OUTPUT_DIR)/$(BINARY_NAME) update -c $(PROJECTS_CONFIG) --docker-image --dry-run

# ============================================
# Docker targets
# ============================================

# Build Docker image
docker-build:
	docker build -t $(DOCKER_IMAGE):$(DOCKER_TAG) -t $(DOCKER_IMAGE):latest .

# Run container (production)
docker-run:
	docker run --rm -it $(DOCKER_IMAGE):latest

# Run in development mode
docker-dev:
	docker build --target development -t $(BINARY_NAME)-dev .
	docker run --rm -it -v "$$(pwd):/whiterose" -w /whiterose $(BINARY_NAME)-dev

# Run production container
docker-prod:
	docker build --target production -t $(DOCKER_IMAGE)-prod .
	docker run --rm -it $(DOCKER_IMAGE)-prod

# Push image to registry
docker-push: docker-build
	docker push $(DOCKER_IMAGE):$(DOCKER_TAG)
	docker push $(DOCKER_IMAGE):latest

# Tag image
docker-tag:
	docker tag $(DOCKER_IMAGE):latest $(DOCKER_IMAGE):$(DOCKER_TAG)

# Clean Docker images
docker-clean:
	docker rmi $(DOCKER_IMAGE):$(DOCKER_TAG) $(DOCKER_IMAGE):latest $(DOCKER_IMAGE)-prod 2>/dev/null || true
