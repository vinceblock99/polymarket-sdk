.PHONY: help build run clean test tidy makerladder-build makerladder-run makerladder-local makerladder-local-stop makerladder-qa makerladder-qa-stop makerladder-stop

# 默认目标
help:
	@echo "Available targets:"
	@echo "  make build              - Build all applications"
	@echo "  make run                - Run the makerladder service"
	@echo "  make clean              - Clean build artifacts"
	@echo "  make test               - Run all tests"
	@echo "  make tidy               - Run go mod tidy"
	@echo "  make makerladder-build  - Build makerladder service"
	@echo "  make makerladder-run    - Run makerladder service with default configs"
	@echo "  make makerladder-local  - Run makerladder with local config (background)"
	@echo "  make makerladder-qa     - Run makerladder with AWS config (background)"
	@echo "  make makerladder-stop   - Stop makerladder process"

# Go 相关变量
GOCMD=go
GOBUILD=$(GOCMD) build
GORUN=$(GOCMD) run
GOCLEAN=$(GOCMD) clean
GOTEST=$(GOCMD) test
GOMOD=$(GOCMD) mod

# 项目相关变量
MAKERLADDER_DIR=./apps/makerladder
MAKERLADDER_BIN=./apps/makerladder/bin/makerladder
MAKERLADDER_MAIN=$(MAKERLADDER_DIR)/main.go

# 默认配置文件路径
ACCOUNT_CONFIG?=$(MAKERLADDER_DIR)/etc/account.yaml
STRATEGY_CONFIG?=$(MAKERLADDER_DIR)/etc/strategy.yaml
LOG_DIR?=$(MAKERLADDER_DIR)/logs
PID_FILE?=$(LOG_DIR)/makerladder.pid

# QA 环境配置
QA_ACCOUNT_SECRET?=polymarket-markerladder-qa
QA_STRATEGY_CONFIG?=$(MAKERLADDER_DIR)/etc/strategy.yaml
QA_LOG_DIR?=logs
QA_PID_FILE?=$(QA_LOG_DIR)/makerladder.pid

# 构建所有应用
build: makerladder-build

# 构建 makerladder 服务
makerladder-build:
	@echo "Building makerladder service..."
	@mkdir -p $(MAKERLADDER_DIR)/bin
	$(GOBUILD) -o $(MAKERLADDER_BIN) $(MAKERLADDER_MAIN)
	@echo "Build complete: $(MAKERLADDER_BIN)"

# 运行 makerladder 服务（使用默认配置）
makerladder-run:
	@echo "Running makerladder service..."
	@if [ ! -f $(ACCOUNT_CONFIG) ]; then \
		echo "Error: Account config not found at $(ACCOUNT_CONFIG)"; \
		exit 1; \
	fi
	@if [ ! -f $(STRATEGY_CONFIG) ]; then \
		echo "Error: Strategy config not found at $(STRATEGY_CONFIG)"; \
		exit 1; \
	fi
	$(GORUN) $(MAKERLADDER_MAIN) -account=$(ACCOUNT_CONFIG) -strategy=$(STRATEGY_CONFIG)

# 运行 makerladder 服务（使用自定义配置）
# 用法: make makerladder-run-custom ACCOUNT_CONFIG=path/to/account.yaml STRATEGY_CONFIG=path/to/strategy.yaml
makerladder-run-custom:
	@echo "Running makerladder service with custom configs..."
	$(GORUN) $(MAKERLADDER_MAIN) -account=$(ACCOUNT_CONFIG) -strategy=$(STRATEGY_CONFIG)

# 使用已构建的二进制文件运行
makerladder-exec:
	@if [ ! -f $(MAKERLADDER_BIN) ]; then \
		echo "Binary not found. Building..."; \
		$(MAKE) makerladder-build; \
	fi
	@echo "Executing makerladder binary..."
	$(MAKERLADDER_BIN) -account=$(ACCOUNT_CONFIG) -strategy=$(STRATEGY_CONFIG)

# 本地运行（使用本地配置文件，后台运行）
makerladder-local: makerladder-build
	@echo "Running makerladder (local mode)..."
	@if [ ! -f $(ACCOUNT_CONFIG) ]; then \
		echo "Error: Account config not found at $(ACCOUNT_CONFIG)"; \
		exit 1; \
	fi
	@if [ ! -f $(STRATEGY_CONFIG) ]; then \
		echo "Error: Strategy config not found at $(STRATEGY_CONFIG)"; \
		exit 1; \
	fi
	@mkdir -p $(LOG_DIR)
	@nohup $(MAKERLADDER_BIN) \
		-account-source=local \
		-account=$(ACCOUNT_CONFIG) \
		-strategy=$(STRATEGY_CONFIG) \
		-logDir=$(LOG_DIR) \
		> $(LOG_DIR)/nohup.out 2>&1 & echo $$! > $(PID_FILE)
	@echo "makerladder started in background, PID: $$(cat $(PID_FILE))"
	@echo "Logs: $(LOG_DIR)/nohup.out"

# QA 环境运行（使用 AWS Secrets Manager，后台运行）
makerladder-qa: makerladder-build
	@echo "Running makerladder (QA mode with AWS Secrets Manager)..."
	@if [ ! -f $(QA_STRATEGY_CONFIG) ]; then \
		echo "Error: Strategy config not found at $(QA_STRATEGY_CONFIG)"; \
		exit 1; \
	fi
	@mkdir -p $(QA_LOG_DIR)
	@nohup $(MAKERLADDER_BIN) \
		-account-source=aws \
		-account-secret=$(QA_ACCOUNT_SECRET) \
		-strategy=$(QA_STRATEGY_CONFIG) \
		-logDir=$(QA_LOG_DIR) \
		> $(QA_LOG_DIR)/nohup.out 2>&1 & echo $$! > $(QA_PID_FILE)
	@echo "makerladder started in background, PID: $$(cat $(QA_PID_FILE))"
	@echo "Logs: $(QA_LOG_DIR)/nohup.out"

# 停止本地环境
makerladder-local-stop:
	@echo "Stopping makerladder (local)..."
	@if [ -f $(PID_FILE) ]; then \
		kill $$(cat $(PID_FILE)) 2>/dev/null && echo "Process stopped" || echo "Process not running"; \
		rm -f $(PID_FILE); \
	else \
		echo "PID file not found"; \
	fi

# 停止 QA 环境
makerladder-qa-stop:
	@echo "Stopping makerladder (QA)..."
	@if [ -f $(QA_PID_FILE) ]; then \
		kill $$(cat $(QA_PID_FILE)) 2>/dev/null && echo "Process stopped" || echo "Process not running"; \
		rm -f $(QA_PID_FILE); \
	else \
		echo "PID file not found"; \
	fi

# 停止所有
makerladder-stop: makerladder-local-stop makerladder-qa-stop
	@# Fallback: 查找并杀掉所有 makerladder 相关进程（用于 go run 启动的场景）
	@pids=$$(ps aux | grep -E 'makerladder|/exe/main.*account' | grep -v grep | awk '{print $$2}'); \
	if [ -n "$$pids" ]; then \
		echo "Killing remaining makerladder processes: $$pids"; \
		echo "$$pids" | xargs kill -9 2>/dev/null || true; \
	fi

# 默认运行目标
run: makerladder-run

# 运行所有测试
test:
	@echo "Running tests..."
	$(GOTEST) -v ./...

# 运行特定包的测试
test-pkg:
	@echo "Running tests for package: $(PKG)"
	$(GOTEST) -v $(PKG)

# 清理构建产物
clean:
	@echo "Cleaning build artifacts..."
	$(GOCLEAN)
	rm -rf $(MAKERLADDER_DIR)/bin
	@echo "Clean complete"

# 运行 go mod tidy
tidy:
	@echo "Running go mod tidy..."
	$(GOMOD) tidy
	@echo "go mod tidy complete"

# 下载依赖
deps:
	@echo "Downloading dependencies..."
	$(GOMOD) download
	@echo "Dependencies downloaded"

# 验证依赖
verify:
	@echo "Verifying dependencies..."
	$(GOMOD) verify
	@echo "Dependencies verified"

# 格式化代码
fmt:
	@echo "Formatting code..."
	$(GOCMD) fmt ./...
	@echo "Code formatted"

# 代码检查
vet:
	@echo "Running go vet..."
	$(GOCMD) vet ./...
	@echo "go vet complete"

# 开发模式：构建、测试、运行
dev: tidy fmt vet test makerladder-build makerladder-run

# 检查所有代码质量
check: fmt vet test

# 安装到 GOPATH/bin
install:
	@echo "Installing makerladder..."
	$(GOCMD) install $(MAKERLADDER_MAIN)
	@echo "Installation complete"
