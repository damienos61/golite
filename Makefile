.PHONY: build test clean install lint examples

BINARY    := golite
BUILD_DIR := ./out
CMD       := ./cmd/golite

# ─── Build ────────────────────────────────────────────────────────────────────

build:
	@mkdir -p $(BUILD_DIR)
	go build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY) $(CMD)
	@echo "✓ Built $(BUILD_DIR)/$(BINARY)"

install:
	go install $(CMD)
	@echo "✓ Installed golite"

# ─── Tests ────────────────────────────────────────────────────────────────────

test:
	go test ./tests/... -v -count=1

test-short:
	go test ./tests/... -short -count=1

test-race:
	go test ./tests/... -race -count=1

bench:
	go test ./tests/... -bench=. -benchmem

# ─── Examples ─────────────────────────────────────────────────────────────────

examples: build
	@echo "\n── filtering ──────────────────────────────────────────────"
	$(BUILD_DIR)/$(BINARY) sql examples/filtering/active_users.go
	@echo "\n── aggregations ───────────────────────────────────────────"
	$(BUILD_DIR)/$(BINARY) sql examples/aggregations/aggregations.go
	@echo "\n── joins ──────────────────────────────────────────────────"
	$(BUILD_DIR)/$(BINARY) sql examples/joins/join_example.go
	@echo "\n── groupby ────────────────────────────────────────────────"
	$(BUILD_DIR)/$(BINARY) sql examples/groupby/groupby_example.go
	@echo "\n── multifile ──────────────────────────────────────────────"
	$(BUILD_DIR)/$(BINARY) sql examples/multifile/types.go examples/multifile/queries.go

ir: build
	@echo "\n── filtering IR ───────────────────────────────────────────"
	$(BUILD_DIR)/$(BINARY) ir examples/filtering/active_users.go
	@echo "\n── joins IR ───────────────────────────────────────────────"
	$(BUILD_DIR)/$(BINARY) ir examples/joins/join_example.go
	@echo "\n── aggregations IR ────────────────────────────────────────"
	$(BUILD_DIR)/$(BINARY) ir examples/aggregations/aggregations.go

db: build
	$(BUILD_DIR)/$(BINARY) db examples/aggregations/aggregations.go

validate: build
	$(BUILD_DIR)/$(BINARY) validate examples/filtering/active_users.go
	$(BUILD_DIR)/$(BINARY) validate examples/joins/join_example.go
	$(BUILD_DIR)/$(BINARY) validate examples/aggregations/aggregations.go

# ─── Lint / Format ────────────────────────────────────────────────────────────

lint:
	@which golangci-lint > /dev/null 2>&1 && golangci-lint run ./... || go vet ./...

fmt:
	gofmt -w .
	@echo "✓ Formatted"

vet:
	go vet ./...

# ─── Clean ────────────────────────────────────────────────────────────────────

clean:
	rm -rf $(BUILD_DIR)
	go clean -cache
	@echo "✓ Cleaned"
