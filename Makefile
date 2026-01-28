.PHONY: help build test clean tidy fmt vet check run run-local run-aws stop stop-aws

# ============================================================================
# 帮助
# ============================================================================

help:
	@echo "Usage: make <target>"
	@echo ""
	@echo "Build & Test:"
	@echo "  build     - Build makerladder binary"
	@echo "  test      - Run all tests"
	@echo "  check     - Run fmt, vet, test"
	@echo "  clean     - Clean build artifacts"
	@echo ""
	@echo "Run:"
	@echo "  run       - Run with local config (foreground)"
	@echo "  run-local - Run with local config (background, logs: apps/makerladder/logs/)"
	@echo "  run-aws   - Run with AWS secret (background, logs: logs/)"
	@echo "  stop      - Stop local background process"
	@echo "  stop-aws  - Stop AWS background process"
	@echo ""
	@echo "Go Tools:"
	@echo "  tidy      - go mod tidy"
	@echo "  fmt       - go fmt"
	@echo "  vet       - go vet"

# ============================================================================
# 变量
# ============================================================================

GO := go
MAKERLADDER := ./apps/makerladder
BIN := $(MAKERLADDER)/bin/makerladder

# 配置（可通过环境变量覆盖）
ACCOUNT  ?= $(MAKERLADDER)/etc/account.yaml
STRATEGY ?= $(MAKERLADDER)/etc/strategy.yaml
LOG_DIR  ?= $(MAKERLADDER)/logs
PID_FILE := $(LOG_DIR)/makerladder.pid

# AWS 模式配置
AWS_SECRET  ?= polymarket-markerladder-qa
AWS_REGION  ?= eu-west-1
AWS_LOG_DIR ?= ./logs
AWS_PID_FILE := $(AWS_LOG_DIR)/makerladder.pid

# ============================================================================
# 构建 & 测试
# ============================================================================

build:
	@mkdir -p $(MAKERLADDER)/bin
	$(GO) build -o $(BIN) $(MAKERLADDER)/main.go
	@echo "Built: $(BIN)"

test:
	$(GO) test -v ./...

clean:
	$(GO) clean
	rm -rf $(MAKERLADDER)/bin $(MAKERLADDER)/logs

# ============================================================================
# 运行
# ============================================================================

# 前台运行（本地配置）
run: build
	$(BIN) -account=$(ACCOUNT) -strategy=$(STRATEGY) -logDir=$(LOG_DIR)

# 后台运行（本地配置）
run-local: build
	@mkdir -p $(LOG_DIR)
	@nohup $(BIN) -account=$(ACCOUNT) -strategy=$(STRATEGY) -logDir=$(LOG_DIR) \
		> $(LOG_DIR)/nohup.out 2>&1 & echo $$! > $(PID_FILE)
	@echo "Started PID: $$(cat $(PID_FILE)), logs: $(LOG_DIR)/nohup.out"

# 后台运行（AWS 配置，日志在根目录 logs/）
run-aws: build
	@mkdir -p $(AWS_LOG_DIR)
	@AWS_REGION=$(AWS_REGION) nohup $(BIN) -aws-secret=$(AWS_SECRET) -strategy=$(STRATEGY) -logDir=$(AWS_LOG_DIR) \
		> $(AWS_LOG_DIR)/nohup.out 2>&1 & echo $$! > $(AWS_PID_FILE)
	@echo "Started PID: $$(cat $(AWS_PID_FILE)), logs: $(AWS_LOG_DIR)/nohup.out"

# 停止后台进程（本地模式）
stop:
	@if [ -f $(PID_FILE) ]; then \
		kill $$(cat $(PID_FILE)) 2>/dev/null && echo "Stopped PID: $$(cat $(PID_FILE))" || echo "Process not running"; \
		rm -f $(PID_FILE); \
	else \
		echo "No PID file found"; \
	fi

# 停止后台进程（AWS 模式）
stop-aws:
	@if [ -f $(AWS_PID_FILE) ]; then \
		kill $$(cat $(AWS_PID_FILE)) 2>/dev/null && echo "Stopped PID: $$(cat $(AWS_PID_FILE))" || echo "Process not running"; \
		rm -f $(AWS_PID_FILE); \
	else \
		echo "No PID file found"; \
	fi

# ============================================================================
# Go 工具
# ============================================================================

tidy:
	$(GO) mod tidy

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

check: fmt vet test
