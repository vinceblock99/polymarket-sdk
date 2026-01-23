.PHONY: help build run clean test tidy makerladder-build makerladder-run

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
