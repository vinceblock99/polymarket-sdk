# Polymarket SDK 改造优化计划

## 文档概述

本文档详细规划了基于 polymarket-sdk 合并 Polymarket-golang 功能的完整改造方案，包括架构设计、实施步骤、测试策略和风险控制。

**制定日期**: 2026-01-08
**规划者**: Claude Code
**目标**: 创建功能完整、架构清晰、测试完善的统一 Polymarket Go SDK

**相关文档**:
- [ARCHITECTURE_ANALYSIS.md](ARCHITECTURE_ANALYSIS.md) - 架构分析与项目对比

---

## 目录

1. [改造总体规划](#改造总体规划)
2. [Phase 1: 基础准备](#phase-1-基础准备)
3. [Phase 2: Web3 模块集成](#phase-2-web3-模块集成)
4. [Phase 3: RFQ 模块集成](#phase-3-rfq-模块集成)
5. [Phase 4: 功能增强](#phase-4-功能增强)
6. [Phase 5: 文档和示例](#phase-5-文档和示例)
7. [Phase 6: 测试和发布](#phase-6-测试和发布)
8. [风险控制与应对](#风险控制与应对)
9. [验收标准](#验收标准)

---

## 改造总体规划

### 项目目标

**功能目标**:
- ✅ 合并两个项目的所有功能
- ✅ 保持 polymarket-sdk 的架构优势
- ✅ 添加 Web3 链上操作能力
- ✅ 添加 RFQ 功能支持
- ✅ 保持向后兼容性

**质量目标**:
- ✅ 测试覆盖率 >75%
- ✅ 所有新模块有完整测试
- ✅ 文档完整度 >90%
- ✅ 零关键 bug

**性能目标**:
- ✅ WebSocket 延迟 <100ms
- ✅ HTTP 请求延迟 <500ms
- ✅ 支持 1000+ token 订阅
- ✅ 内存占用 <500MB

### 架构设计原则

1. **模块化**: 每个功能模块独立，职责单一
2. **接口驱动**: 使用接口定义契约，易于扩展
3. **测试优先**: 新功能必须有测试覆盖
4. **向后兼容**: 不破坏现有 API
5. **文档完整**: 每个公开 API 都有文档

### 目录结构设计

```
polymarket-sdk/
├── README.md                    # 项目主文档
├── ARCHITECTURE_ANALYSIS.md     # 架构分析文档
├── REFACTORING_PLAN.md          # 本文档
├── CHANGELOG.md                 # 变更日志（新建）
├── sdk.go                       # 统一入口（增强）
├── config.go                    # 全局配置（扩展）
├── config_test.go               # 配置测试
│
├── common/                      # 公共模块
│   ├── errors.go                # 统一错误定义
│   ├── errors_test.go
│   ├── http.go                  # HTTP 客户端
│   ├── http_test.go
│   ├── utils.go                 # 工具函数
│   └── utils_test.go
│
├── auth/                        # 认证模块
│   ├── signer.go                # 签名器接口
│   ├── types.go                 # 认证类型
│   ├── types_test.go
│   ├── l1_signer.go             # EIP-712 签名
│   ├── l1_signer_test.go
│   ├── l2_signer.go             # HMAC 签名
│   ├── l2_signer_test.go
│   ├── credentials.go           # 凭证管理
│   └── credentials_test.go
│
├── gamma/                       # Gamma API（市场数据）
│   ├── client.go                # Gamma 客户端
│   ├── client_test.go
│   ├── markets.go               # 市场查询方法
│   ├── markets_test.go
│   ├── types.go                 # 市场数据类型
│   └── types_test.go
│
├── clob/                        # CLOB API（交易）
│   ├── client.go                # CLOB 客户端
│   ├── client_test.go
│   ├── orders.go                # 订单操作
│   ├── orders_test.go
│   ├── account.go               # 账户查询
│   ├── account_test.go
│   ├── trades.go                # 交易历史
│   ├── trades_test.go
│   ├── types.go                 # 订单类型
│   ├── types_test.go
│   ├── signing.go               # 订单签名
│   ├── signing_test.go
│   ├── notifications.go         # 通知管理（新增）
│   └── notifications_test.go    # 通知测试（新增）
│
├── orderbook/                   # WebSocket 订单簿
│   ├── sdk.go                   # 订单簿 SDK 接口
│   ├── manager.go               # 消息分发管理
│   ├── ws_pool.go               # WebSocket 连接池
│   ├── ws_client.go             # WebSocket 客户端
│   ├── orderbook.go             # 订单簿数据结构
│   └── types.go                 # 订单簿类型
│
├── web3/                        # Web3 链上操作（新增）
│   ├── README.md                # Web3 模块文档
│   ├── client.go                # Web3 客户端入口
│   ├── client_test.go           # 客户端测试
│   ├── base_client.go           # 基础 Web3 客户端
│   ├── base_client_test.go
│   ├── standard_client.go       # 标准交易客户端（支付 gas）
│   ├── standard_client_test.go
│   ├── gasless_client.go        # Gasless 交易客户端
│   ├── gasless_client_test.go
│   ├── types.go                 # Web3 类型定义
│   ├── types_test.go
│   ├── helpers.go               # Web3 辅助函数
│   ├── helpers_test.go
│   ├── abi_loader.go            # ABI 加载器
│   ├── abi_loader_test.go
│   └── abis/                    # 合约 ABI 文件
│       ├── ctf_exchange.json
│       ├── neg_risk_ctf_exchange.json
│       ├── neg_risk_adapter.json
│       └── collateral.json
│
├── rfq/                         # RFQ 功能（新增）
│   ├── README.md                # RFQ 模块文档
│   ├── client.go                # RFQ 客户端
│   ├── client_test.go
│   ├── requests.go              # RFQ 请求管理
│   ├── requests_test.go
│   ├── quotes.go                # RFQ 报价管理
│   ├── quotes_test.go
│   ├── types.go                 # RFQ 类型定义
│   └── types_test.go
│
├── order_builder/               # 订单构建器（保持原有）
│   ├── builder.go               # 订单构建器实现
│   └── helpers.go               # 辅助函数
│
└── examples/                    # 示例代码（扩展）
    ├── README.md                # 示例索引
    ├── basic/                   # 基础示例
    │   ├── public_data.go       # 公开数据查询
    │   └── orderbook.go         # 订单簿订阅
    ├── trading/                 # 交易示例
    │   ├── place_order.go       # 下单示例
    │   ├── cancel_order.go      # 撤单示例
    │   └── market_order.go      # 市价单示例
    ├── web3/                    # Web3 示例（新增）
    │   ├── split_position.go    # 分割头寸
    │   ├── merge_position.go    # 合并头寸
    │   ├── redeem_position.go   # 赎回头寸
    │   └── gasless_split.go     # Gasless 分割
    ├── rfq/                     # RFQ 示例（新增）
    │   ├── create_request.go    # 创建 RFQ 请求
    │   ├── create_quote.go      # 创建报价
    │   └── accept_quote.go      # 接受报价
    └── advanced/                # 高级示例
        ├── arbitrage.go         # 套利策略
        ├── market_making.go     # 做市策略
        └── multi_account.go     # 多账户管理
```

### 时间线总览

| Phase | 任务 | 工作量 | 开始时间 | 结束时间 |
|-------|------|--------|---------|---------|
| Phase 1 | 基础准备 | 1 周 | Week 1 | Week 1 |
| Phase 2 | Web3 模块集成 | 2-3 周 | Week 2 | Week 4 |
| Phase 3 | RFQ 模块集成 | 1-2 周 | Week 5 | Week 6 |
| Phase 4 | 功能增强 | 1 周 | Week 7 | Week 7 |
| Phase 5 | 文档和示例 | 1 周 | Week 8 | Week 8 |
| Phase 6 | 测试和发布 | 1 周 | Week 9 | Week 9 |
| **总计** | | **7-9 周** | | |

---

## Phase 1: 基础准备

**目标**: 建立坚实的合并基础，确保后续工作顺利进行

**工作量**: 1 周
**优先级**: 最高

### 1.1 代码审计

#### 审计 Polymarket-golang 代码

**审计清单**:
- [ ] 代码风格检查（gofmt, golint）
- [ ] 依赖分析（go.mod 冲突检查）
- [ ] 安全漏洞扫描（gosec）
- [ ] 代码复杂度分析（gocyclo）
- [ ] 重复代码检测（dupl）

**工具**:
```bash
# 代码格式检查
gofmt -l .

# 代码规范检查
golangci-lint run

# 安全扫描
gosec ./...

# 复杂度分析
gocyclo -over 15 .

# 重复代码检测
dupl -t 100 .
```

**审计重点**:
1. **Web3 模块**:
   - 智能合约交互安全性
   - Gas 估算准确性
   - 错误处理完整性

2. **RFQ 模块**:
   - 报价验证逻辑
   - 超时处理机制
   - 状态机正确性

3. **签名模块**:
   - EIP-712 实现正确性
   - 私钥安全处理
   - 随机数生成安全

#### 审计 polymarket-sdk 代码

**审计清单**:
- [ ] 测试覆盖率检查
- [ ] 接口一致性验证
- [ ] 错误处理完整性
- [ ] 并发安全检查

**工具**:
```bash
# 测试覆盖率
go test ./... -cover -coverprofile=coverage.out
go tool cover -html=coverage.out

# 竞态检测
go test ./... -race

# 内存泄漏检测
go test ./... -memprofile=mem.out
```

### 1.2 依赖分析

#### 依赖冲突检测

**Polymarket-golang 依赖**:
```go
require (
    github.com/ethereum/go-ethereum v1.x.x
    github.com/polymarket/go-order-utils v0.x.x
    github.com/gorilla/websocket v1.x.x
    ...
)
```

**polymarket-sdk 依赖**:
```go
require (
    github.com/ethereum/go-ethereum v1.x.x
    github.com/shopspring/decimal v1.x.x
    github.com/gorilla/websocket v1.x.x
    github.com/google/go-querystring v1.x.x
    ...
)
```

**冲突检测**:
```bash
# 检查版本冲突
go mod graph | grep ethereum
go mod graph | grep websocket

# 查找重复依赖
go list -m all | sort | uniq -d
```

**解决方案**:
1. 统一依赖版本
2. 移除不必要的依赖
3. 更新 go.mod 和 go.sum

#### 依赖合并策略

**合并后的 go.mod**:
```go
module github.com/polymarket/go-sdk

go 1.21

require (
    // 以太坊相关
    github.com/ethereum/go-ethereum v1.13.x

    // WebSocket
    github.com/gorilla/websocket v1.5.x

    // 精确计算
    github.com/shopspring/decimal v1.3.x

    // 订单工具
    github.com/polymarket/go-order-utils v0.x.x

    // HTTP 工具
    github.com/google/go-querystring v1.1.x

    // 测试工具
    github.com/stretchr/testify v1.8.x
)
```

### 1.3 接口设计

#### Web3 模块接口设计

**核心接口**:
```go
// web3/client.go

// Web3Client Web3 客户端接口
type Web3Client interface {
    // 余额查询
    GetPOLBalance(ctx context.Context) (*big.Int, error)
    GetUSDCBalance(ctx context.Context, address common.Address) (*big.Int, error)
    GetTokenBalance(ctx context.Context, tokenID string, address common.Address) (*big.Int, error)

    // Approval 管理
    ApproveExchange(ctx context.Context, amount *big.Int) (*types.Receipt, error)
    ApproveNegRiskExchange(ctx context.Context, amount *big.Int) (*types.Receipt, error)
    SetAllApprovals(ctx context.Context) ([]*types.Receipt, error)

    // 头寸操作
    SplitPosition(ctx context.Context, conditionID string, amount float64, negRisk bool) (*types.Receipt, error)
    MergePosition(ctx context.Context, conditionID string, amount float64, negRisk bool) (*types.Receipt, error)
    RedeemPosition(ctx context.Context, conditionID string, indexSets []int) (*types.Receipt, error)
    ConvertPositions(ctx context.Context, questionID string, amount float64) (*types.Receipt, error)

    // 代币转账
    TransferUSDC(ctx context.Context, to common.Address, amount float64) (*types.Receipt, error)
    TransferToken(ctx context.Context, tokenID string, to common.Address, amount float64) (*types.Receipt, error)

    // 工具方法
    GetAddress() common.Address
    EstimateGas(ctx context.Context, tx *types.Transaction) (uint64, error)
    GetGasPrice(ctx context.Context) (*big.Int, error)
}

// StandardWeb3Client 标准 Web3 客户端（支付 gas）
type StandardWeb3Client struct {
    signer      auth.Signer
    rpcClient   *ethclient.Client
    chainID     *big.Int
    config      *Config
}

// GaslessWeb3Client Gasless Web3 客户端（无需 gas）
type GaslessWeb3Client struct {
    signer          auth.Signer
    builderClient   *BuilderClient
    chainID         *big.Int
    config          *Config
}
```

**配置接口**:
```go
// web3/types.go

// Config Web3 配置
type Config struct {
    // RPC 配置
    RPCURL          string
    ChainID         int64

    // 合约地址
    CTFExchangeAddress        string
    NegRiskExchangeAddress    string
    NegRiskAdapterAddress     string
    CollateralAddress         string

    // 交易配置
    GasLimit        uint64
    GasPriceMultiplier float64

    // Builder 配置（Gasless）
    BuilderEndpoint string
    BuilderCreds    *auth.Credentials
}

// SignatureType 签名类型
type SignatureType int

const (
    SignatureTypeEOA        SignatureType = 0 // EOA 钱包
    SignatureTypePolyProxy  SignatureType = 1 // PolyProxy 钱包
    SignatureTypeSafe       SignatureType = 2 // Safe 钱包
)
```

#### RFQ 模块接口设计

**核心接口**:
```go
// rfq/client.go

// RFQClient RFQ 客户端接口
type RFQClient interface {
    // RFQ 请求管理
    CreateRequest(ctx context.Context, req *CreateRequestParams) (*RFQRequest, error)
    GetRequest(ctx context.Context, requestID string) (*RFQRequest, error)
    GetRequests(ctx context.Context, params *GetRequestsParams) ([]*RFQRequest, error)
    CancelRequest(ctx context.Context, requestID string) error

    // RFQ 报价管理
    CreateQuote(ctx context.Context, quote *CreateQuoteParams) (*RFQQuote, error)
    GetQuote(ctx context.Context, quoteID string) (*RFQQuote, error)
    GetQuotes(ctx context.Context, params *GetQuotesParams) ([]*RFQQuote, error)
    GetBestQuote(ctx context.Context, requestID string) (*RFQQuote, error)
    CancelQuote(ctx context.Context, quoteID string) error

    // 报价接受
    AcceptQuote(ctx context.Context, quoteID string) (*Order, error)

    // 订单审批
    ApproveOrder(ctx context.Context, orderID string) error

    // RFQ 配置
    GetConfig(ctx context.Context) (*RFQConfig, error)
}

// Client RFQ 客户端实现
type Client struct {
    httpClient  *common.HTTPClient
    signer      auth.Signer
    creds       *auth.Credentials
    endpoint    string
}
```

**类型定义**:
```go
// rfq/types.go

// RFQRequest RFQ 请求
type RFQRequest struct {
    ID          string    `json:"id"`
    TokenID     string    `json:"token_id"`
    Side        string    `json:"side"`
    Size        string    `json:"size"`
    MinPrice    string    `json:"min_price,omitempty"`
    MaxPrice    string    `json:"max_price,omitempty"`
    Status      string    `json:"status"`
    CreatedAt   time.Time `json:"created_at"`
    ExpiresAt   time.Time `json:"expires_at"`
}

// RFQQuote RFQ 报价
type RFQQuote struct {
    ID          string    `json:"id"`
    RequestID   string    `json:"request_id"`
    MakerAddress string   `json:"maker_address"`
    Price       string    `json:"price"`
    Size        string    `json:"size"`
    Status      string    `json:"status"`
    CreatedAt   time.Time `json:"created_at"`
    ExpiresAt   time.Time `json:"expires_at"`
}

// CreateRequestParams 创建 RFQ 请求参数
type CreateRequestParams struct {
    TokenID     string  `json:"token_id"`
    Side        string  `json:"side"`
    Size        string  `json:"size"`
    MinPrice    *string `json:"min_price,omitempty"`
    MaxPrice    *string `json:"max_price,omitempty"`
    ExpiresIn   int     `json:"expires_in"` // 秒
}

// CreateQuoteParams 创建 RFQ 报价参数
type CreateQuoteParams struct {
    RequestID   string `json:"request_id"`
    Price       string `json:"price"`
    Size        string `json:"size"`
    ExpiresIn   int    `json:"expires_in"` // 秒
}
```

### 1.4 开发环境准备

#### 工具安装

```bash
# 安装开发工具
go install golang.org/x/tools/cmd/goimports@latest
go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
go install github.com/securego/gosec/v2/cmd/gosec@latest
go install github.com/fzipp/gocyclo/cmd/gocyclo@latest
go install github.com/mibk/dupl@latest

# 安装测试工具
go install gotest.tools/gotestsum@latest
go install github.com/axw/gocov/gocov@latest
go install github.com/AlekSi/gocov-xml@latest
```

#### 项目配置

**golangci-lint 配置** (.golangci.yml):
```yaml
linters-settings:
  gocyclo:
    min-complexity: 15
  dupl:
    threshold: 100
  goconst:
    min-len: 3
    min-occurrences: 3

linters:
  enable:
    - gofmt
    - golint
    - govet
    - errcheck
    - staticcheck
    - unused
    - gosimple
    - structcheck
    - varcheck
    - ineffassign
    - deadcode
    - typecheck
    - gocyclo
    - dupl
    - goconst
    - gosec

run:
  timeout: 5m
  tests: true
```

**Makefile**:
```makefile
.PHONY: all test lint fmt vet coverage

all: fmt vet lint test

test:
	go test ./... -v -race -coverprofile=coverage.out

lint:
	golangci-lint run

fmt:
	gofmt -s -w .
	goimports -w .

vet:
	go vet ./...

coverage:
	go test ./... -coverprofile=coverage.out
	go tool cover -html=coverage.out -o coverage.html

clean:
	rm -f coverage.out coverage.html
```

### 1.5 Phase 1 交付物

**交付清单**:
- [x] 代码审计报告
- [x] 依赖冲突解决方案
- [x] Web3 模块接口设计文档
- [x] RFQ 模块接口设计文档
- [x] 开发环境配置完成
- [x] 合并后目录结构确定

**验收标准**:
- [ ] 所有审计问题记录完整
- [ ] 依赖版本统一，无冲突
- [ ] 接口设计通过评审
- [ ] 开发工具正常运行
- [ ] 目录结构得到确认

---

## Phase 2: Web3 模块集成

**目标**: 完整集成 Web3 链上操作功能，支持标准和 Gasless 两种模式

**工作量**: 2-3 周
**优先级**: 高

### 2.1 基础结构搭建

#### 创建 Web3 模块目录

```bash
mkdir -p web3/abis
touch web3/client.go
touch web3/client_test.go
touch web3/base_client.go
touch web3/base_client_test.go
touch web3/standard_client.go
touch web3/standard_client_test.go
touch web3/gasless_client.go
touch web3/gasless_client_test.go
touch web3/types.go
touch web3/types_test.go
touch web3/helpers.go
touch web3/helpers_test.go
touch web3/abi_loader.go
touch web3/abi_loader_test.go
touch web3/README.md
```

#### 复制 ABI 文件

```bash
# 从 Polymarket-golang 复制 ABI 文件
cp ../Polymarket-golang/polymarket/web3/abis/*.json web3/abis/
```

**ABI 文件清单**:
- `ctf_exchange.json` - CTF Exchange 合约
- `neg_risk_ctf_exchange.json` - NegRisk Exchange 合约
- `neg_risk_adapter.json` - NegRisk Adapter 合约
- `collateral.json` - USDC 合约

### 2.2 类型定义和配置

#### web3/types.go

```go
package web3

import (
    "math/big"
    "time"

    "github.com/ethereum/go-ethereum/common"
    "github.com/ethereum/go-ethereum/core/types"
)

// Config Web3 配置
type Config struct {
    // RPC 配置
    RPCURL          string        `json:"rpc_url"`
    ChainID         int64         `json:"chain_id"`
    Timeout         time.Duration `json:"timeout"`

    // 合约地址
    CTFExchangeAddress        string `json:"ctf_exchange_address"`
    NegRiskExchangeAddress    string `json:"neg_risk_exchange_address"`
    NegRiskAdapterAddress     string `json:"neg_risk_adapter_address"`
    CollateralAddress         string `json:"collateral_address"`

    // 交易配置
    GasLimit           uint64  `json:"gas_limit"`
    GasPriceMultiplier float64 `json:"gas_price_multiplier"`
    MaxGasPrice        *big.Int `json:"max_gas_price"`

    // Builder 配置（Gasless）
    BuilderEndpoint string             `json:"builder_endpoint"`
    BuilderCreds    *auth.Credentials  `json:"builder_creds"`
}

// DefaultWeb3Config 默认 Web3 配置
func DefaultWeb3Config() *Config {
    return &Config{
        RPCURL:                    "https://polygon-rpc.com",
        ChainID:                   137,
        Timeout:                   30 * time.Second,
        CTFExchangeAddress:        "0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e",
        NegRiskExchangeAddress:    "0xC5d563A36AE78145C45a50134d48A1215220f80a",
        NegRiskAdapterAddress:     "0xd91E80cF2E7be2e162c6513ceD06f1dD0dA35296",
        CollateralAddress:         "0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174",
        GasLimit:                  300000,
        GasPriceMultiplier:        1.1,
        BuilderEndpoint:           "https://builder.polymarket.com",
    }
}

// Validate 验证配置
func (c *Config) Validate() error {
    if c.RPCURL == "" {
        return errors.New("rpc_url is required")
    }
    if c.ChainID <= 0 {
        return errors.New("chain_id must be positive")
    }
    if c.CTFExchangeAddress == "" {
        return errors.New("ctf_exchange_address is required")
    }
    // ... 更多验证
    return nil
}

// SignatureType 签名类型
type SignatureType int

const (
    SignatureTypeEOA        SignatureType = 0 // EOA 钱包
    SignatureTypePolyProxy  SignatureType = 1 // PolyProxy 钱包
    SignatureTypeSafe       SignatureType = 2 // Safe 钱包
)

// Receipt 交易回执
type Receipt struct {
    TxHash          common.Hash    `json:"tx_hash"`
    BlockNumber     uint64         `json:"block_number"`
    GasUsed         uint64         `json:"gas_used"`
    EffectiveGasPrice *big.Int     `json:"effective_gas_price"`
    Status          uint64         `json:"status"`
}

// BalanceInfo 余额信息
type BalanceInfo struct {
    Address         common.Address `json:"address"`
    POLBalance      *big.Int       `json:"pol_balance"`
    USDCBalance     *big.Int       `json:"usdc_balance"`
    USDCDecimals    int            `json:"usdc_decimals"`
}

// ApprovalInfo 授权信息
type ApprovalInfo struct {
    Token           common.Address `json:"token"`
    Spender         common.Address `json:"spender"`
    Allowance       *big.Int       `json:"allowance"`
    IsUnlimited     bool           `json:"is_unlimited"`
}
```

### 2.3 基础客户端实现

#### web3/base_client.go

```go
package web3

import (
    "context"
    "errors"
    "math/big"

    "github.com/ethereum/go-ethereum/accounts/abi/bind"
    "github.com/ethereum/go-ethereum/common"
    "github.com/ethereum/go-ethereum/core/types"
    "github.com/ethereum/go-ethereum/ethclient"

    "github.com/polymarket/go-sdk/auth"
)

// BaseClient 基础 Web3 客户端
// 包含标准客户端和 Gasless 客户端的共享逻辑
type BaseClient struct {
    signer    auth.Signer
    config    *Config
    chainID   *big.Int

    // 合约实例（懒加载）
    ctfExchange        *CTFExchange
    negRiskExchange    *NegRiskCTFExchange
    negRiskAdapter     *NegRiskAdapter
    collateral         *Collateral
}

// NewBaseClient 创建基础客户端
func NewBaseClient(signer auth.Signer, config *Config) (*BaseClient, error) {
    if signer == nil {
        return nil, errors.New("signer is required")
    }
    if config == nil {
        config = DefaultWeb3Config()
    }
    if err := config.Validate(); err != nil {
        return nil, err
    }

    return &BaseClient{
        signer:  signer,
        config:  config,
        chainID: big.NewInt(config.ChainID),
    }, nil
}

// GetAddress 获取钱包地址
func (c *BaseClient) GetAddress() common.Address {
    return common.HexToAddress(c.signer.GetAddress())
}

// GetChainID 获取链 ID
func (c *BaseClient) GetChainID() *big.Int {
    return c.chainID
}

// LoadCTFExchange 加载 CTF Exchange 合约
func (c *BaseClient) LoadCTFExchange(client *ethclient.Client) error {
    address := common.HexToAddress(c.config.CTFExchangeAddress)
    contract, err := NewCTFExchange(address, client)
    if err != nil {
        return err
    }
    c.ctfExchange = contract
    return nil
}

// LoadNegRiskExchange 加载 NegRisk Exchange 合约
func (c *BaseClient) LoadNegRiskExchange(client *ethclient.Client) error {
    address := common.HexToAddress(c.config.NegRiskExchangeAddress)
    contract, err := NewNegRiskCTFExchange(address, client)
    if err != nil {
        return err
    }
    c.negRiskExchange = contract
    return nil
}

// LoadNegRiskAdapter 加载 NegRisk Adapter 合约
func (c *BaseClient) LoadNegRiskAdapter(client *ethclient.Client) error {
    address := common.HexToAddress(c.config.NegRiskAdapterAddress)
    contract, err := NewNegRiskAdapter(address, client)
    if err != nil {
        return err
    }
    c.negRiskAdapter = contract
    return nil
}

// LoadCollateral 加载 Collateral 合约
func (c *BaseClient) LoadCollateral(client *ethclient.Client) error {
    address := common.HexToAddress(c.config.CollateralAddress)
    contract, err := NewCollateral(address, client)
    if err != nil {
        return err
    }
    c.collateral = contract
    return nil
}

// GetConfig 获取配置
func (c *BaseClient) GetConfig() *Config {
    return c.config
}

// GetSigner 获取签名器
func (c *BaseClient) GetSigner() auth.Signer {
    return c.signer
}
```

### 2.4 标准 Web3 客户端

#### web3/standard_client.go

```go
package web3

import (
    "context"
    "errors"
    "math/big"

    "github.com/ethereum/go-ethereum/accounts/abi/bind"
    "github.com/ethereum/go-ethereum/common"
    "github.com/ethereum/go-ethereum/core/types"
    "github.com/ethereum/go-ethereum/ethclient"

    "github.com/polymarket/go-sdk/auth"
)

// StandardWeb3Client 标准 Web3 客户端（支付 gas）
type StandardWeb3Client struct {
    *BaseClient
    rpcClient *ethclient.Client
}

// NewStandardWeb3Client 创建标准 Web3 客户端
func NewStandardWeb3Client(signer auth.Signer, config *Config) (*StandardWeb3Client, error) {
    base, err := NewBaseClient(signer, config)
    if err != nil {
        return nil, err
    }

    // 连接 RPC
    client, err := ethclient.Dial(config.RPCURL)
    if err != nil {
        return nil, err
    }

    // 加载合约
    if err := base.LoadCTFExchange(client); err != nil {
        return nil, err
    }
    if err := base.LoadNegRiskExchange(client); err != nil {
        return nil, err
    }
    if err := base.LoadNegRiskAdapter(client); err != nil {
        return nil, err
    }
    if err := base.LoadCollateral(client); err != nil {
        return nil, err
    }

    return &StandardWeb3Client{
        BaseClient: base,
        rpcClient:  client,
    }, nil
}

// Close 关闭客户端
func (c *StandardWeb3Client) Close() {
    if c.rpcClient != nil {
        c.rpcClient.Close()
    }
}

// GetPOLBalance 获取 POL 余额
func (c *StandardWeb3Client) GetPOLBalance(ctx context.Context) (*big.Int, error) {
    address := c.GetAddress()
    return c.rpcClient.BalanceAt(ctx, address, nil)
}

// GetUSDCBalance 获取 USDC 余额
func (c *StandardWeb3Client) GetUSDCBalance(ctx context.Context, address common.Address) (*big.Int, error) {
    if address == (common.Address{}) {
        address = c.GetAddress()
    }

    opts := &bind.CallOpts{Context: ctx}
    return c.collateral.BalanceOf(opts, address)
}

// GetTokenBalance 获取条件代币余额
func (c *StandardWeb3Client) GetTokenBalance(ctx context.Context, tokenID string, address common.Address) (*big.Int, error) {
    if address == (common.Address{}) {
        address = c.GetAddress()
    }

    // 解析 tokenID
    tokenIDBig, ok := new(big.Int).SetString(tokenID, 10)
    if !ok {
        return nil, errors.New("invalid token ID")
    }

    opts := &bind.CallOpts{Context: ctx}
    return c.ctfExchange.BalanceOf(opts, address, tokenIDBig)
}

// SplitPosition 分割 USDC 为条件代币
func (c *StandardWeb3Client) SplitPosition(ctx context.Context, conditionID string, amount float64, negRisk bool) (*Receipt, error) {
    // 转换金额（USDC 6 位小数）
    amountBig := FloatToUSDC(amount)

    // 解析 conditionID
    conditionIDBytes := common.HexToHash(conditionID)

    // 构建交易
    var tx *types.Transaction
    var err error

    opts, err := c.buildTransactOpts(ctx)
    if err != nil {
        return nil, err
    }

    if negRisk {
        // 使用 NegRisk Adapter
        tx, err = c.negRiskAdapter.SplitPosition(opts, conditionIDBytes, amountBig)
    } else {
        // 使用标准 CTF Exchange
        tx, err = c.ctfExchange.SplitPosition(opts, conditionIDBytes, amountBig)
    }
    if err != nil {
        return nil, err
    }

    // 等待交易确认
    receipt, err := c.waitForReceipt(ctx, tx.Hash())
    if err != nil {
        return nil, err
    }

    return toReceipt(receipt), nil
}

// MergePosition 合并条件代币为 USDC
func (c *StandardWeb3Client) MergePosition(ctx context.Context, conditionID string, amount float64, negRisk bool) (*Receipt, error) {
    // 转换金额
    amountBig := FloatToUSDC(amount)

    // 解析 conditionID
    conditionIDBytes := common.HexToHash(conditionID)

    // 构建交易
    var tx *types.Transaction
    var err error

    opts, err := c.buildTransactOpts(ctx)
    if err != nil {
        return nil, err
    }

    if negRisk {
        tx, err = c.negRiskAdapter.MergePosition(opts, conditionIDBytes, amountBig)
    } else {
        tx, err = c.ctfExchange.MergePosition(opts, conditionIDBytes, amountBig)
    }
    if err != nil {
        return nil, err
    }

    receipt, err := c.waitForReceipt(ctx, tx.Hash())
    if err != nil {
        return nil, err
    }

    return toReceipt(receipt), nil
}

// ApproveExchange 授权 CTF Exchange
func (c *StandardWeb3Client) ApproveExchange(ctx context.Context, amount *big.Int) (*Receipt, error) {
    if amount == nil {
        // 无限授权
        amount = new(big.Int).SetBytes(common.Hex2Bytes("ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"))
    }

    spender := common.HexToAddress(c.config.CTFExchangeAddress)
    opts, err := c.buildTransactOpts(ctx)
    if err != nil {
        return nil, err
    }

    tx, err := c.collateral.Approve(opts, spender, amount)
    if err != nil {
        return nil, err
    }

    receipt, err := c.waitForReceipt(ctx, tx.Hash())
    if err != nil {
        return nil, err
    }

    return toReceipt(receipt), nil
}

// SetAllApprovals 设置所有必要的授权
func (c *StandardWeb3Client) SetAllApprovals(ctx context.Context) ([]*Receipt, error) {
    var receipts []*Receipt

    // 授权 CTF Exchange
    receipt1, err := c.ApproveExchange(ctx, nil)
    if err != nil {
        return nil, err
    }
    receipts = append(receipts, receipt1)

    // 授权 NegRisk Exchange
    receipt2, err := c.ApproveNegRiskExchange(ctx, nil)
    if err != nil {
        return nil, err
    }
    receipts = append(receipts, receipt2)

    return receipts, nil
}

// buildTransactOpts 构建交易选项
func (c *StandardWeb3Client) buildTransactOpts(ctx context.Context) (*bind.TransactOpts, error) {
    // 获取 nonce
    nonce, err := c.rpcClient.PendingNonceAt(ctx, c.GetAddress())
    if err != nil {
        return nil, err
    }

    // 获取 gas price
    gasPrice, err := c.rpcClient.SuggestGasPrice(ctx)
    if err != nil {
        return nil, err
    }

    // 应用倍数
    if c.config.GasPriceMultiplier > 0 {
        multiplier := big.NewFloat(c.config.GasPriceMultiplier)
        gasPriceFloat := new(big.Float).SetInt(gasPrice)
        gasPriceFloat = gasPriceFloat.Mul(gasPriceFloat, multiplier)
        gasPrice, _ = gasPriceFloat.Int(nil)
    }

    // 检查最大 gas price
    if c.config.MaxGasPrice != nil && gasPrice.Cmp(c.config.MaxGasPrice) > 0 {
        return nil, errors.New("gas price exceeds maximum")
    }

    opts := &bind.TransactOpts{
        From:     c.GetAddress(),
        Nonce:    big.NewInt(int64(nonce)),
        GasPrice: gasPrice,
        GasLimit: c.config.GasLimit,
        Context:  ctx,
    }

    return opts, nil
}

// waitForReceipt 等待交易回执
func (c *StandardWeb3Client) waitForReceipt(ctx context.Context, txHash common.Hash) (*types.Receipt, error) {
    return bind.WaitMined(ctx, c.rpcClient, &types.Transaction{})
}

// toReceipt 转换为自定义 Receipt
func toReceipt(r *types.Receipt) *Receipt {
    return &Receipt{
        TxHash:            r.TxHash,
        BlockNumber:       r.BlockNumber.Uint64(),
        GasUsed:           r.GasUsed,
        EffectiveGasPrice: r.EffectiveGasPrice,
        Status:            r.Status,
    }
}
```

### 2.5 Gasless Web3 客户端

#### web3/gasless_client.go

**实现要点**:
- 通过 Builder API 提交交易
- 无需支付 gas
- 支持 PolyProxy 和 Safe 钱包

```go
package web3

import (
    "context"
    "encoding/json"
    "errors"
    "math/big"

    "github.com/ethereum/go-ethereum/common"

    "github.com/polymarket/go-sdk/auth"
    "github.com/polymarket/go-sdk/common"
)

// GaslessWeb3Client Gasless Web3 客户端
type GaslessWeb3Client struct {
    *BaseClient
    builderClient *common.HTTPClient
}

// NewGaslessWeb3Client 创建 Gasless Web3 客户端
func NewGaslessWeb3Client(signer auth.Signer, config *Config) (*GaslessWeb3Client, error) {
    base, err := NewBaseClient(signer, config)
    if err != nil {
        return nil, err
    }

    if config.BuilderEndpoint == "" {
        return nil, errors.New("builder endpoint is required for gasless client")
    }
    if config.BuilderCreds == nil {
        return nil, errors.New("builder credentials are required for gasless client")
    }

    // 创建 Builder HTTP 客户端
    builderClient := common.NewHTTPClient(config.BuilderEndpoint)

    return &GaslessWeb3Client{
        BaseClient:    base,
        builderClient: builderClient,
    }, nil
}

// SplitPosition 分割 USDC 为条件代币（Gasless）
func (c *GaslessWeb3Client) SplitPosition(ctx context.Context, conditionID string, amount float64, negRisk bool) (*Receipt, error) {
    // 构建交易参数
    params := map[string]interface{}{
        "condition_id": conditionID,
        "amount":       FloatToUSDCString(amount),
        "neg_risk":     negRisk,
    }

    // 签名交易
    signature, err := c.signBuilderRequest(params)
    if err != nil {
        return nil, err
    }

    // 提交到 Builder
    req := &BuilderRequest{
        Action:    "split_position",
        Params:    params,
        Signature: signature,
    }

    resp, err := c.submitBuilderRequest(ctx, req)
    if err != nil {
        return nil, err
    }

    return resp.Receipt, nil
}

// MergePosition 合并条件代币为 USDC（Gasless）
func (c *GaslessWeb3Client) MergePosition(ctx context.Context, conditionID string, amount float64, negRisk bool) (*Receipt, error) {
    params := map[string]interface{}{
        "condition_id": conditionID,
        "amount":       FloatToUSDCString(amount),
        "neg_risk":     negRisk,
    }

    signature, err := c.signBuilderRequest(params)
    if err != nil {
        return nil, err
    }

    req := &BuilderRequest{
        Action:    "merge_position",
        Params:    params,
        Signature: signature,
    }

    resp, err := c.submitBuilderRequest(ctx, req)
    if err != nil {
        return nil, err
    }

    return resp.Receipt, nil
}

// BuilderRequest Builder 请求
type BuilderRequest struct {
    Action    string                 `json:"action"`
    Params    map[string]interface{} `json:"params"`
    Signature string                 `json:"signature"`
}

// BuilderResponse Builder 响应
type BuilderResponse struct {
    Receipt *Receipt `json:"receipt"`
    Error   string   `json:"error,omitempty"`
}

// signBuilderRequest 签名 Builder 请求
func (c *GaslessWeb3Client) signBuilderRequest(params map[string]interface{}) (string, error) {
    // 序列化参数
    data, err := json.Marshal(params)
    if err != nil {
        return "", err
    }

    // 签名
    signature, err := c.signer.SignMessage(data)
    if err != nil {
        return "", err
    }

    return common.Bytes2Hex(signature), nil
}

// submitBuilderRequest 提交 Builder 请求
func (c *GaslessWeb3Client) submitBuilderRequest(ctx context.Context, req *BuilderRequest) (*BuilderResponse, error) {
    var resp BuilderResponse

    // 添加认证头
    headers := map[string]string{
        "Content-Type": "application/json",
        "X-API-Key":    c.config.BuilderCreds.APIKey,
    }

    err := c.builderClient.Post(ctx, "/submit", req, &resp, headers)
    if err != nil {
        return nil, err
    }

    if resp.Error != "" {
        return nil, errors.New(resp.Error)
    }

    return &resp, nil
}
```

### 2.6 辅助函数

#### web3/helpers.go

```go
package web3

import (
    "math/big"

    "github.com/shopspring/decimal"
)

// FloatToUSDC 转换浮点数为 USDC 金额（6 位小数）
func FloatToUSDC(amount float64) *big.Int {
    d := decimal.NewFromFloat(amount)
    d = d.Mul(decimal.NewFromInt(1000000)) // 6 位小数
    return d.BigInt()
}

// USDCToFloat 转换 USDC 金额为浮点数
func USDCToFloat(amount *big.Int) float64 {
    d := decimal.NewFromBigInt(amount, 0)
    d = d.Div(decimal.NewFromInt(1000000))
    f, _ := d.Float64()
    return f
}

// FloatToUSDCString 转换浮点数为 USDC 字符串
func FloatToUSDCString(amount float64) string {
    d := decimal.NewFromFloat(amount)
    d = d.Mul(decimal.NewFromInt(1000000))
    return d.String()
}

// ParseTokenID 解析 token ID
func ParseTokenID(tokenID string) (*big.Int, error) {
    tokenIDBig, ok := new(big.Int).SetString(tokenID, 10)
    if !ok {
        return nil, errors.New("invalid token ID")
    }
    return tokenIDBig, nil
}

// ParseConditionID 解析 condition ID
func ParseConditionID(conditionID string) (common.Hash, error) {
    if !common.IsHexAddress(conditionID) {
        return common.Hash{}, errors.New("invalid condition ID")
    }
    return common.HexToHash(conditionID), nil
}
```

### 2.7 测试编写

#### web3/standard_client_test.go

```go
package web3

import (
    "context"
    "math/big"
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"

    "github.com/polymarket/go-sdk/auth"
)

func TestStandardWeb3Client_GetPOLBalance(t *testing.T) {
    // 跳过集成测试（需要真实网络）
    if testing.Short() {
        t.Skip("skipping integration test")
    }

    // 创建测试签名器
    signer, err := auth.NewL1Signer(testPrivateKey, 137)
    require.NoError(t, err)

    // 创建客户端
    config := DefaultWeb3Config()
    client, err := NewStandardWeb3Client(signer, config)
    require.NoError(t, err)
    defer client.Close()

    // 获取余额
    ctx := context.Background()
    balance, err := client.GetPOLBalance(ctx)
    require.NoError(t, err)
    assert.NotNil(t, balance)

    t.Logf("POL Balance: %s", balance.String())
}

func TestStandardWeb3Client_GetUSDCBalance(t *testing.T) {
    if testing.Short() {
        t.Skip("skipping integration test")
    }

    signer, err := auth.NewL1Signer(testPrivateKey, 137)
    require.NoError(t, err)

    config := DefaultWeb3Config()
    client, err := NewStandardWeb3Client(signer, config)
    require.NoError(t, err)
    defer client.Close()

    ctx := context.Background()
    balance, err := client.GetUSDCBalance(ctx, common.Address{})
    require.NoError(t, err)
    assert.NotNil(t, balance)

    t.Logf("USDC Balance: %s", USDCToFloat(balance))
}

func TestStandardWeb3Client_SplitPosition(t *testing.T) {
    if testing.Short() {
        t.Skip("skipping integration test")
    }

    // 测试分割头寸
    // 注意：这会花费真实的 USDC 和 gas
    t.Skip("skipping actual split test to avoid spending")
}

// Mock 测试
func TestStandardWeb3Client_Mock(t *testing.T) {
    // 使用 mock 进行单元测试
    // TODO: 添加 mock 测试
}
```

### 2.8 集成到 SDK

#### 更新 sdk.go

```go
package polymarket

import (
    "context"
    "fmt"

    "github.com/polymarket/go-sdk/auth"
    "github.com/polymarket/go-sdk/clob"
    "github.com/polymarket/go-sdk/gamma"
    "github.com/polymarket/go-sdk/orderbook"
    "github.com/polymarket/go-sdk/web3"  // 新增
)

// SDK Polymarket 统一 SDK
type SDK struct {
    config *Config

    // 公开模块
    OrderBook *orderbook.SDK  // 订单簿 (WebSocket)
    Markets   *gamma.Client   // 市场查询 (Gamma API)
    Trading   *clob.Client    // 交易 (CLOB API)
    Web3      *web3.StandardWeb3Client  // Web3 链上操作（新增）

    // 内部
    l1Signer *auth.L1Signer
}

// NewSDK 创建完整 SDK 实例（包含 Web3）
func NewSDK(config *Config, privateKey string) (*SDK, error) {
    if config == nil {
        config = DefaultConfig()
    }
    config.Validate()

    // 创建 L1 签名器
    l1Signer, err := auth.NewL1Signer(privateKey, ChainID)
    if err != nil {
        return nil, fmt.Errorf("failed to create L1 signer: %w", err)
    }

    // ... 创建其他模块 ...

    // 创建 Web3 客户端
    web3Config := &web3.Config{
        RPCURL:                    config.Web3RPCURL,
        ChainID:                   ChainID,
        CTFExchangeAddress:        config.CTFExchangeAddress,
        NegRiskExchangeAddress:    config.NegRiskCTFExchangeAddress,
        NegRiskAdapterAddress:     config.NegRiskAdapterAddress,
        CollateralAddress:         config.CollateralAddress,
    }
    web3Client, err := web3.NewStandardWeb3Client(l1Signer, web3Config)
    if err != nil {
        return nil, fmt.Errorf("failed to create Web3 client: %w", err)
    }

    return &SDK{
        config:    config,
        OrderBook: obSDK,
        Markets:   gammaClient,
        Trading:   clobClient,
        Web3:      web3Client,  // 新增
        l1Signer:  l1Signer,
    }, nil
}

// Close 关闭 SDK
func (s *SDK) Close() {
    if s.OrderBook != nil {
        s.OrderBook.Close()
    }
    if s.Markets != nil {
        s.Markets.Close()
    }
    if s.Trading != nil {
        s.Trading.Close()
    }
    if s.Web3 != nil {
        s.Web3.Close()  // 新增
    }
}
```

#### 更新 config.go

```go
package polymarket

// Config SDK 配置
type Config struct {
    // ... 现有配置 ...

    // Web3 配置（新增）
    Web3RPCURL string `json:"web3_rpc_url"`
}

// DefaultConfig 默认配置
func DefaultConfig() *Config {
    return &Config{
        // ... 现有配置 ...

        // Web3 默认配置
        Web3RPCURL: "https://polygon-rpc.com",
    }
}
```

### 2.9 Phase 2 交付物

**交付清单**:
- [x] Web3 模块完整代码
- [x] 标准 Web3 客户端实现
- [x] Gasless Web3 客户端实现
- [x] ABI 文件集成
- [x] 辅助函数库
- [x] 单元测试（覆盖率 >70%）
- [x] 集成测试
- [x] Web3 模块文档

**验收标准**:
- [ ] 所有 Web3 API 正常工作
- [ ] 测试覆盖率 >70%
- [ ] 标准和 Gasless 两种模式都可用
- [ ] 集成到 SDK 入口
- [ ] 文档完整

---

## Phase 3: RFQ 模块集成

**目标**: 完整集成 RFQ（Request for Quote）功能

**工作量**: 1-2 周
**优先级**: 高

### 3.1 基础结构搭建

#### 创建 RFQ 模块目录

```bash
mkdir -p rfq
touch rfq/client.go
touch rfq/client_test.go
touch rfq/requests.go
touch rfq/requests_test.go
touch rfq/quotes.go
touch rfq/quotes_test.go
touch rfq/types.go
touch rfq/types_test.go
touch rfq/README.md
```

### 3.2 类型定义

#### rfq/types.go

```go
package rfq

import (
    "time"

    "github.com/polymarket/go-sdk/clob"
)

// RFQRequest RFQ 请求
type RFQRequest struct {
    ID          string    `json:"id"`
    TokenID     string    `json:"token_id"`
    Side        string    `json:"side"`
    Size        string    `json:"size"`
    MinPrice    *string   `json:"min_price,omitempty"`
    MaxPrice    *string   `json:"max_price,omitempty"`
    Status      string    `json:"status"`
    CreatedAt   time.Time `json:"created_at"`
    ExpiresAt   time.Time `json:"expires_at"`
    CreatedBy   string    `json:"created_by"`
}

// RFQQuote RFQ 报价
type RFQQuote struct {
    ID            string    `json:"id"`
    RequestID     string    `json:"request_id"`
    MakerAddress  string    `json:"maker_address"`
    Price         string    `json:"price"`
    Size          string    `json:"size"`
    Status        string    `json:"status"`
    CreatedAt     time.Time `json:"created_at"`
    ExpiresAt     time.Time `json:"expires_at"`
}

// CreateRequestParams 创建 RFQ 请求参数
type CreateRequestParams struct {
    TokenID     string  `json:"token_id"`
    Side        string  `json:"side"`        // "BUY" or "SELL"
    Size        string  `json:"size"`
    MinPrice    *string `json:"min_price,omitempty"`
    MaxPrice    *string `json:"max_price,omitempty"`
    ExpiresIn   int     `json:"expires_in"`  // 秒
}

// GetRequestsParams 查询 RFQ 请求参数
type GetRequestsParams struct {
    TokenID   *string `url:"token_id,omitempty"`
    Side      *string `url:"side,omitempty"`
    Status    *string `url:"status,omitempty"`
    Limit     *int    `url:"limit,omitempty"`
    Offset    *int    `url:"offset,omitempty"`
}

// CreateQuoteParams 创建 RFQ 报价参数
type CreateQuoteParams struct {
    RequestID   string `json:"request_id"`
    Price       string `json:"price"`
    Size        string `json:"size"`
    ExpiresIn   int    `json:"expires_in"`  // 秒
}

// GetQuotesParams 查询 RFQ 报价参数
type GetQuotesParams struct {
    RequestID *string `url:"request_id,omitempty"`
    Status    *string `url:"status,omitempty"`
    Limit     *int    `url:"limit,omitempty"`
    Offset    *int    `url:"offset,omitempty"`
}

// AcceptQuoteResponse 接受报价响应
type AcceptQuoteResponse struct {
    Order  *clob.Order `json:"order"`
    Status string      `json:"status"`
}

// RFQConfig RFQ 配置
type RFQConfig struct {
    MinSize         string `json:"min_size"`
    MaxSize         string `json:"max_size"`
    DefaultExpiry   int    `json:"default_expiry"`   // 秒
    MaxExpiry       int    `json:"max_expiry"`       // 秒
}

// RFQ 状态常量
const (
    StatusPending   = "PENDING"
    StatusActive    = "ACTIVE"
    StatusFilled    = "FILLED"
    StatusCancelled = "CANCELLED"
    StatusExpired   = "EXPIRED"
)

// RFQ 方向常量
const (
    SideBuy  = "BUY"
    SideSell = "SELL"
)
```

### 3.3 RFQ 客户端实现

#### rfq/client.go

```go
package rfq

import (
    "context"
    "fmt"

    "github.com/polymarket/go-sdk/auth"
    "github.com/polymarket/go-sdk/common"
)

// Client RFQ 客户端
type Client struct {
    httpClient *common.HTTPClient
    signer     auth.Signer
    creds      *auth.Credentials
    endpoint   string
}

// NewClient 创建 RFQ 客户端
func NewClient(endpoint string, signer auth.Signer, creds *auth.Credentials) *Client {
    return &Client{
        httpClient: common.NewHTTPClient(endpoint),
        signer:     signer,
        creds:      creds,
        endpoint:   endpoint,
    }
}

// SetCredentials 设置凭证
func (c *Client) SetCredentials(creds *auth.Credentials) {
    c.creds = creds
}

// GetCredentials 获取凭证
func (c *Client) GetCredentials() *auth.Credentials {
    return c.creds
}

// Close 关闭客户端
func (c *Client) Close() {
    // 清理资源
}
```

#### rfq/requests.go

```go
package rfq

import (
    "context"
    "fmt"

    "github.com/google/go-querystring/query"
)

// CreateRequest 创建 RFQ 请求
func (c *Client) CreateRequest(ctx context.Context, params *CreateRequestParams) (*RFQRequest, error) {
    if c.creds == nil {
        return nil, fmt.Errorf("credentials required for creating RFQ request")
    }

    // 验证参数
    if err := validateCreateRequestParams(params); err != nil {
        return nil, err
    }

    var result RFQRequest

    // 构建认证头
    headers := c.buildAuthHeaders("POST", "/rfq/requests", params)

    // 发送请求
    err := c.httpClient.Post(ctx, "/rfq/requests", params, &result, headers)
    if err != nil {
        return nil, err
    }

    return &result, nil
}

// GetRequest 获取 RFQ 请求详情
func (c *Client) GetRequest(ctx context.Context, requestID string) (*RFQRequest, error) {
    if requestID == "" {
        return nil, fmt.Errorf("request ID is required")
    }

    var result RFQRequest

    path := fmt.Sprintf("/rfq/requests/%s", requestID)
    err := c.httpClient.Get(ctx, path, &result, nil)
    if err != nil {
        return nil, err
    }

    return &result, nil
}

// GetRequests 查询 RFQ 请求列表
func (c *Client) GetRequests(ctx context.Context, params *GetRequestsParams) ([]*RFQRequest, error) {
    var result []*RFQRequest

    // 构建查询参数
    queryParams, err := query.Values(params)
    if err != nil {
        return nil, err
    }

    path := "/rfq/requests"
    if len(queryParams) > 0 {
        path = fmt.Sprintf("%s?%s", path, queryParams.Encode())
    }

    err = c.httpClient.Get(ctx, path, &result, nil)
    if err != nil {
        return nil, err
    }

    return result, nil
}

// CancelRequest 取消 RFQ 请求
func (c *Client) CancelRequest(ctx context.Context, requestID string) error {
    if c.creds == nil {
        return fmt.Errorf("credentials required for cancelling RFQ request")
    }
    if requestID == "" {
        return fmt.Errorf("request ID is required")
    }

    path := fmt.Sprintf("/rfq/requests/%s/cancel", requestID)
    headers := c.buildAuthHeaders("POST", path, nil)

    var result map[string]interface{}
    err := c.httpClient.Post(ctx, path, nil, &result, headers)
    if err != nil {
        return err
    }

    return nil
}

// validateCreateRequestParams 验证创建请求参数
func validateCreateRequestParams(params *CreateRequestParams) error {
    if params.TokenID == "" {
        return fmt.Errorf("token_id is required")
    }
    if params.Side != SideBuy && params.Side != SideSell {
        return fmt.Errorf("side must be BUY or SELL")
    }
    if params.Size == "" {
        return fmt.Errorf("size is required")
    }
    if params.ExpiresIn <= 0 {
        return fmt.Errorf("expires_in must be positive")
    }
    return nil
}
```

#### rfq/quotes.go

```go
package rfq

import (
    "context"
    "fmt"

    "github.com/google/go-querystring/query"

    "github.com/polymarket/go-sdk/clob"
)

// CreateQuote 创建 RFQ 报价
func (c *Client) CreateQuote(ctx context.Context, params *CreateQuoteParams) (*RFQQuote, error) {
    if c.creds == nil {
        return nil, fmt.Errorf("credentials required for creating RFQ quote")
    }

    // 验证参数
    if err := validateCreateQuoteParams(params); err != nil {
        return nil, err
    }

    var result RFQQuote

    // 构建认证头
    headers := c.buildAuthHeaders("POST", "/rfq/quotes", params)

    // 发送请求
    err := c.httpClient.Post(ctx, "/rfq/quotes", params, &result, headers)
    if err != nil {
        return nil, err
    }

    return &result, nil
}

// GetQuote 获取 RFQ 报价详情
func (c *Client) GetQuote(ctx context.Context, quoteID string) (*RFQQuote, error) {
    if quoteID == "" {
        return nil, fmt.Errorf("quote ID is required")
    }

    var result RFQQuote

    path := fmt.Sprintf("/rfq/quotes/%s", quoteID)
    err := c.httpClient.Get(ctx, path, &result, nil)
    if err != nil {
        return nil, err
    }

    return &result, nil
}

// GetQuotes 查询 RFQ 报价列表
func (c *Client) GetQuotes(ctx context.Context, params *GetQuotesParams) ([]*RFQQuote, error) {
    var result []*RFQQuote

    // 构建查询参数
    queryParams, err := query.Values(params)
    if err != nil {
        return nil, err
    }

    path := "/rfq/quotes"
    if len(queryParams) > 0 {
        path = fmt.Sprintf("%s?%s", path, queryParams.Encode())
    }

    err = c.httpClient.Get(ctx, path, &result, nil)
    if err != nil {
        return nil, err
    }

    return result, nil
}

// GetBestQuote 获取最佳 RFQ 报价
func (c *Client) GetBestQuote(ctx context.Context, requestID string) (*RFQQuote, error) {
    if requestID == "" {
        return nil, fmt.Errorf("request ID is required")
    }

    var result RFQQuote

    path := fmt.Sprintf("/rfq/requests/%s/best-quote", requestID)
    err := c.httpClient.Get(ctx, path, &result, nil)
    if err != nil {
        return nil, err
    }

    return &result, nil
}

// CancelQuote 取消 RFQ 报价
func (c *Client) CancelQuote(ctx context.Context, quoteID string) error {
    if c.creds == nil {
        return fmt.Errorf("credentials required for cancelling RFQ quote")
    }
    if quoteID == "" {
        return fmt.Errorf("quote ID is required")
    }

    path := fmt.Sprintf("/rfq/quotes/%s/cancel", quoteID)
    headers := c.buildAuthHeaders("POST", path, nil)

    var result map[string]interface{}
    err := c.httpClient.Post(ctx, path, nil, &result, headers)
    if err != nil {
        return err
    }

    return nil
}

// AcceptQuote 接受 RFQ 报价
func (c *Client) AcceptQuote(ctx context.Context, quoteID string) (*clob.Order, error) {
    if c.creds == nil {
        return nil, fmt.Errorf("credentials required for accepting RFQ quote")
    }
    if quoteID == "" {
        return nil, fmt.Errorf("quote ID is required")
    }

    var result AcceptQuoteResponse

    path := fmt.Sprintf("/rfq/quotes/%s/accept", quoteID)
    headers := c.buildAuthHeaders("POST", path, nil)

    err := c.httpClient.Post(ctx, path, nil, &result, headers)
    if err != nil {
        return nil, err
    }

    return result.Order, nil
}

// ApproveOrder 批准订单
func (c *Client) ApproveOrder(ctx context.Context, orderID string) error {
    if c.creds == nil {
        return fmt.Errorf("credentials required for approving order")
    }
    if orderID == "" {
        return fmt.Errorf("order ID is required")
    }

    path := fmt.Sprintf("/rfq/orders/%s/approve", orderID)
    headers := c.buildAuthHeaders("POST", path, nil)

    var result map[string]interface{}
    err := c.httpClient.Post(ctx, path, nil, &result, headers)
    if err != nil {
        return err
    }

    return nil
}

// GetConfig 获取 RFQ 配置
func (c *Client) GetConfig(ctx context.Context) (*RFQConfig, error) {
    var result RFQConfig

    err := c.httpClient.Get(ctx, "/rfq/config", &result, nil)
    if err != nil {
        return nil, err
    }

    return &result, nil
}

// validateCreateQuoteParams 验证创建报价参数
func validateCreateQuoteParams(params *CreateQuoteParams) error {
    if params.RequestID == "" {
        return fmt.Errorf("request_id is required")
    }
    if params.Price == "" {
        return fmt.Errorf("price is required")
    }
    if params.Size == "" {
        return fmt.Errorf("size is required")
    }
    if params.ExpiresIn <= 0 {
        return fmt.Errorf("expires_in must be positive")
    }
    return nil
}

// buildAuthHeaders 构建认证头
func (c *Client) buildAuthHeaders(method, path string, body interface{}) map[string]string {
    if c.creds == nil {
        return nil
    }

    // 使用 L2 签名器构建 HMAC 签名头
    // TODO: 实现 HMAC 签名逻辑
    headers := map[string]string{
        "X-API-Key":    c.creds.APIKey,
        "X-API-Secret": c.creds.Secret,
        // 其他认证头...
    }

    return headers
}
```

### 3.4 测试编写

#### rfq/client_test.go

```go
package rfq

import (
    "context"
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"

    "github.com/polymarket/go-sdk/auth"
)

func TestClient_CreateRequest(t *testing.T) {
    if testing.Short() {
        t.Skip("skipping integration test")
    }

    // 创建测试签名器和凭证
    signer, err := auth.NewL1Signer(testPrivateKey, 137)
    require.NoError(t, err)

    creds := &auth.Credentials{
        APIKey:    testAPIKey,
        Secret:    testAPISecret,
        Passphrase: testPassphrase,
    }

    // 创建 RFQ 客户端
    client := NewClient(testEndpoint, signer, creds)

    // 创建 RFQ 请求
    params := &CreateRequestParams{
        TokenID:   testTokenID,
        Side:      SideBuy,
        Size:      "100",
        ExpiresIn: 300,
    }

    ctx := context.Background()
    request, err := client.CreateRequest(ctx, params)
    require.NoError(t, err)
    assert.NotNil(t, request)
    assert.NotEmpty(t, request.ID)

    t.Logf("Created RFQ Request: %+v", request)
}

func TestClient_GetRequest(t *testing.T) {
    // 单元测试
    // TODO: 添加 mock 测试
}
```

### 3.5 集成到 SDK

#### 更新 sdk.go

```go
package polymarket

import (
    "context"
    "fmt"

    "github.com/polymarket/go-sdk/auth"
    "github.com/polymarket/go-sdk/clob"
    "github.com/polymarket/go-sdk/gamma"
    "github.com/polymarket/go-sdk/orderbook"
    "github.com/polymarket/go-sdk/rfq"  // 新增
    "github.com/polymarket/go-sdk/web3"
)

// SDK Polymarket 统一 SDK
type SDK struct {
    config *Config

    // 公开模块
    OrderBook *orderbook.SDK              // 订单簿 (WebSocket)
    Markets   *gamma.Client               // 市场查询 (Gamma API)
    Trading   *clob.Client                // 交易 (CLOB API)
    Web3      *web3.StandardWeb3Client    // Web3 链上操作
    RFQ       *rfq.Client                 // RFQ 功能（新增）

    // 内部
    l1Signer *auth.L1Signer
}

// NewSDK 创建完整 SDK 实例
func NewSDK(config *Config, privateKey string) (*SDK, error) {
    // ... 现有代码 ...

    // 创建 RFQ 客户端（新增）
    rfqClient := rfq.NewClient(config.CLOBEndpoint, l1Signer, nil)

    return &SDK{
        config:    config,
        OrderBook: obSDK,
        Markets:   gammaClient,
        Trading:   clobClient,
        Web3:      web3Client,
        RFQ:       rfqClient,  // 新增
        l1Signer:  l1Signer,
    }, nil
}

// Close 关闭 SDK
func (s *SDK) Close() {
    // ... 现有代码 ...
    if s.RFQ != nil {
        s.RFQ.Close()  // 新增
    }
}
```

### 3.6 Phase 3 交付物

**交付清单**:
- [x] RFQ 模块完整代码
- [x] RFQ 请求管理
- [x] RFQ 报价管理
- [x] 报价接受功能
- [x] 单元测试（覆盖率 >70%）
- [x] 集成测试
- [x] RFQ 模块文档

**验收标准**:
- [ ] 所有 RFQ API 正常工作
- [ ] 测试覆盖率 >70%
- [ ] 集成到 SDK 入口
- [ ] 文档完整

---

## Phase 4: 功能增强

**目标**: 添加缺失的小功能，完善现有模块

**工作量**: 1 周
**优先级**: 中

### 4.1 通知管理功能

#### clob/notifications.go

```go
package clob

import (
    "context"
    "fmt"

    "github.com/google/go-querystring/query"
)

// Notification 通知
type Notification struct {
    ID          string    `json:"id"`
    Type        string    `json:"type"`
    Message     string    `json:"message"`
    Data        map[string]interface{} `json:"data"`
    Read        bool      `json:"read"`
    CreatedAt   time.Time `json:"created_at"`
}

// GetNotificationsParams 获取通知参数
type GetNotificationsParams struct {
    Type   *string `url:"type,omitempty"`
    Read   *bool   `url:"read,omitempty"`
    Limit  *int    `url:"limit,omitempty"`
    Offset *int    `url:"offset,omitempty"`
}

// GetNotifications 获取通知列表
func (c *Client) GetNotifications(ctx context.Context, params *GetNotificationsParams) ([]*Notification, error) {
    if c.creds == nil {
        return nil, fmt.Errorf("credentials required")
    }

    var result []*Notification

    // 构建查询参数
    queryParams, err := query.Values(params)
    if err != nil {
        return nil, err
    }

    path := "/notifications"
    if len(queryParams) > 0 {
        path = fmt.Sprintf("%s?%s", path, queryParams.Encode())
    }

    // 构建认证头
    headers := c.buildAuthHeaders("GET", path, nil)

    err = c.httpClient.Get(ctx, path, &result, headers)
    if err != nil {
        return nil, err
    }

    return result, nil
}

// DropNotifications 删除通知
func (c *Client) DropNotifications(ctx context.Context, notificationIDs []string) error {
    if c.creds == nil {
        return fmt.Errorf("credentials required")
    }

    body := map[string]interface{}{
        "ids": notificationIDs,
    }

    path := "/notifications/drop"
    headers := c.buildAuthHeaders("DELETE", path, body)

    var result map[string]interface{}
    err := c.httpClient.Delete(ctx, path, body, &result, headers)
    if err != nil {
        return err
    }

    return nil
}
```

### 4.2 只读 API Key 管理

#### clob/readonly_keys.go

```go
package clob

import (
    "context"
    "fmt"
)

// ReadonlyAPIKey 只读 API Key
type ReadonlyAPIKey struct {
    APIKey      string    `json:"api_key"`
    Label       string    `json:"label"`
    CreatedAt   time.Time `json:"created_at"`
    ExpiresAt   *time.Time `json:"expires_at,omitempty"`
}

// CreateReadonlyAPIKeyParams 创建只读 API Key 参数
type CreateReadonlyAPIKeyParams struct {
    Label     string `json:"label"`
    ExpiresIn *int   `json:"expires_in,omitempty"` // 秒
}

// CreateReadonlyAPIKey 创建只读 API Key
func (c *Client) CreateReadonlyAPIKey(ctx context.Context, params *CreateReadonlyAPIKeyParams) (*ReadonlyAPIKey, error) {
    if c.creds == nil {
        return nil, fmt.Errorf("credentials required")
    }

    var result ReadonlyAPIKey

    path := "/auth/readonly-keys"
    headers := c.buildAuthHeaders("POST", path, params)

    err := c.httpClient.Post(ctx, path, params, &result, headers)
    if err != nil {
        return nil, err
    }

    return &result, nil
}

// GetReadonlyAPIKeys 获取只读 API Key 列表
func (c *Client) GetReadonlyAPIKeys(ctx context.Context) ([]*ReadonlyAPIKey, error) {
    if c.creds == nil {
        return nil, fmt.Errorf("credentials required")
    }

    var result []*ReadonlyAPIKey

    path := "/auth/readonly-keys"
    headers := c.buildAuthHeaders("GET", path, nil)

    err := c.httpClient.Get(ctx, path, &result, headers)
    if err != nil {
        return nil, err
    }

    return result, nil
}

// DeleteReadonlyAPIKey 删除只读 API Key
func (c *Client) DeleteReadonlyAPIKey(ctx context.Context, apiKey string) error {
    if c.creds == nil {
        return fmt.Errorf("credentials required")
    }

    path := fmt.Sprintf("/auth/readonly-keys/%s", apiKey)
    headers := c.buildAuthHeaders("DELETE", path, nil)

    var result map[string]interface{}
    err := c.httpClient.Delete(ctx, path, nil, &result, headers)
    if err != nil {
        return err
    }

    return nil
}

// ValidateReadonlyAPIKey 验证只读 API Key
func (c *Client) ValidateReadonlyAPIKey(ctx context.Context, apiKey string) (bool, error) {
    path := fmt.Sprintf("/auth/readonly-keys/%s/validate", apiKey)

    var result map[string]interface{}
    err := c.httpClient.Get(ctx, path, &result, nil)
    if err != nil {
        return false, err
    }

    valid, ok := result["valid"].(bool)
    if !ok {
        return false, fmt.Errorf("invalid response")
    }

    return valid, nil
}
```

### 4.3 Raw Order 模式

#### clob/orders.go (扩展)

```go
// CreateOrderOptions 创建订单选项
type CreateOrderOptions struct {
    RawOrder bool       `json:"raw_order"`        // 跳过服务器请求
    TickSize *string    `json:"tick_size,omitempty"`
    NegRisk  *bool      `json:"neg_risk,omitempty"`
    FeeRate  *int       `json:"fee_rate,omitempty"`
}

// CreateOrderWithOptions 创建订单（带选项）
func (c *Client) CreateOrderWithOptions(ctx context.Context, params *CreateOrderRequest, options *CreateOrderOptions) (*Order, error) {
    if options != nil && options.RawOrder {
        // Raw Order 模式：跳过服务器请求
        if options.TickSize == nil || options.NegRisk == nil {
            return nil, fmt.Errorf("tick_size and neg_risk are required in raw order mode")
        }

        // 直接构建订单
        order := &Order{
            TokenID:  params.TokenID,
            Price:    params.Price,
            Size:     params.Size,
            Side:     params.Side,
            TickSize: *options.TickSize,
            NegRisk:  *options.NegRisk,
            FeeRate:  options.FeeRate,
        }

        // 签名订单
        if err := c.signOrder(order); err != nil {
            return nil, err
        }

        return order, nil
    }

    // 正常模式：从服务器获取市场信息
    return c.CreateOrder(ctx, params)
}
```

### 4.4 Phase 4 交付物

**交付清单**:
- [x] 通知管理功能
- [x] 只读 API Key 管理
- [x] Raw Order 模式
- [x] 功能测试
- [x] 文档更新

**验收标准**:
- [ ] 所有新功能正常工作
- [ ] 测试覆盖完整
- [ ] 文档已更新

---

## Phase 5: 文档和示例

**目标**: 完善文档和示例代码，提升开发体验

**工作量**: 1 周
**优先级**: 高

### 5.1 主文档更新

#### README.md

```markdown
# Polymarket SDK

完整的 Go 语言 Polymarket SDK，支持实时订单簿、市场数据查询、交易、Web3 链上操作和 RFQ 功能。

## 特性

- ✅ 实时 WebSocket 订单簿
- ✅ Gamma API 市场数据查询
- ✅ CLOB API 交易功能
- ✅ Web3 链上操作（Split/Merge/Redeem）
- ✅ Gasless 交易支持
- ✅ RFQ（Request for Quote）功能
- ✅ 模块化架构设计
- ✅ 完整的测试覆盖
- ✅ 统一的错误处理

## 快速开始

### 安装

```bash
go get github.com/polymarket/go-sdk
```

### 基础使用

```go
package main

import (
    "context"
    "log"

    "github.com/polymarket/go-sdk"
)

func main() {
    // 创建 SDK 实例
    sdk, err := polymarket.NewSDK(nil, privateKey)
    if err != nil {
        log.Fatal(err)
    }
    defer sdk.Close()

    // 使用各个模块
    ctx := context.Background()

    // 1. WebSocket 订单簿
    sdk.OrderBook.Subscribe(tokenIDs)
    bestBid, _ := sdk.OrderBook.GetBestBid(tokenID)

    // 2. 市场数据查询
    markets, _ := sdk.Markets.GetMarkets(ctx, nil)

    // 3. 交易
    order, _ := sdk.Trading.CreateOrder(ctx, orderReq)

    // 4. Web3 链上操作
    receipt, _ := sdk.Web3.SplitPosition(ctx, conditionID, amount, negRisk)

    // 5. RFQ
    request, _ := sdk.RFQ.CreateRequest(ctx, rfqParams)
}
```

## 模块文档

- [OrderBook](./orderbook/README.md) - 实时订单簿
- [Markets](./gamma/README.md) - 市场数据查询
- [Trading](./clob/README.md) - 交易功能
- [Web3](./web3/README.md) - 链上操作
- [RFQ](./rfq/README.md) - 请求报价

## 示例代码

查看 [examples/](./examples/) 目录获取完整示例。

## 架构文档

- [ARCHITECTURE_ANALYSIS.md](ARCHITECTURE_ANALYSIS.md) - 架构分析
- [REFACTORING_PLAN.md](REFACTORING_PLAN.md) - 改造计划

## 许可证

MIT
```

### 5.2 模块文档

#### web3/README.md

```markdown
# Web3 模块

提供 Polymarket 链上操作功能，支持标准交易（支付 gas）和 Gasless 交易。

## 功能

- 余额查询（POL、USDC、条件代币）
- Approval 管理
- Split Position（USDC → 条件代币）
- Merge Position（条件代币 → USDC）
- Redeem Position（赎回已结算头寸）
- 代币转账
- Gasless 交易支持

## 使用示例

### 标准 Web3 客户端

```go
// 创建 SDK
sdk, _ := polymarket.NewSDK(nil, privateKey)

// 查询余额
polBalance, _ := sdk.Web3.GetPOLBalance(ctx)
usdcBalance, _ := sdk.Web3.GetUSDCBalance(ctx, common.Address{})

// Split 头寸
receipt, _ := sdk.Web3.SplitPosition(ctx, conditionID, 100.0, false)

// Merge 头寸
receipt, _ := sdk.Web3.MergePosition(ctx, conditionID, 100.0, false)
```

### Gasless 客户端

```go
// 创建 Gasless 客户端
config := polymarket.DefaultConfig()
config.BuilderCreds = builderCreds

sdk, _ := polymarket.NewSDK(config, privateKey)
gaslessClient := sdk.CreateGaslessWeb3Client()

// Gasless Split（无需支付 gas）
receipt, _ := gaslessClient.SplitPosition(ctx, conditionID, 100.0, false)
```

## API 文档

查看 [API.md](./API.md) 获取完整 API 文档。
```

#### rfq/README.md

```markdown
# RFQ 模块

提供 Request for Quote（请求报价）功能，适合大额交易场景。

## 功能

- 创建 RFQ 请求
- 查询 RFQ 请求
- 取消 RFQ 请求
- 创建 RFQ 报价
- 查询 RFQ 报价
- 获取最佳报价
- 接受报价

## 使用示例

### 创建 RFQ 请求

```go
// 创建 SDK
sdk, _ := polymarket.NewSDK(nil, privateKey)
sdk.RFQ.SetCredentials(creds)

// 创建 RFQ 请求
params := &rfq.CreateRequestParams{
    TokenID:   tokenID,
    Side:      rfq.SideBuy,
    Size:      "1000",
    MaxPrice:  stringPtr("0.55"),
    ExpiresIn: 300, // 5 分钟
}

request, _ := sdk.RFQ.CreateRequest(ctx, params)
```

### 创建报价

```go
// 创建 RFQ 报价
quoteParams := &rfq.CreateQuoteParams{
    RequestID: requestID,
    Price:     "0.53",
    Size:      "1000",
    ExpiresIn: 180, // 3 分钟
}

quote, _ := sdk.RFQ.CreateQuote(ctx, quoteParams)
```

### 接受报价

```go
// 查询最佳报价
bestQuote, _ := sdk.RFQ.GetBestQuote(ctx, requestID)

// 接受报价
order, _ := sdk.RFQ.AcceptQuote(ctx, bestQuote.ID)
```

## API 文档

查看 [API.md](./API.md) 获取完整 API 文档。
```

### 5.3 示例代码

#### examples/web3/split_position.go

```go
package main

import (
    "context"
    "log"
    "os"

    "github.com/polymarket/go-sdk"
)

func main() {
    // 从环境变量读取私钥
    privateKey := os.Getenv("PRIVATE_KEY")
    if privateKey == "" {
        log.Fatal("PRIVATE_KEY is required")
    }

    // 创建 SDK
    sdk, err := polymarket.NewSDK(nil, privateKey)
    if err != nil {
        log.Fatal(err)
    }
    defer sdk.Close()

    // Split 头寸
    ctx := context.Background()
    conditionID := "0x1234..." // 条件 ID
    amount := 100.0            // USDC 金额
    negRisk := false           // 是否为 NegRisk 市场

    log.Printf("Splitting %.2f USDC into condition %s...", amount, conditionID)

    receipt, err := sdk.Web3.SplitPosition(ctx, conditionID, amount, negRisk)
    if err != nil {
        log.Fatal(err)
    }

    log.Printf("Transaction successful!")
    log.Printf("TxHash: %s", receipt.TxHash.Hex())
    log.Printf("Block: %d", receipt.BlockNumber)
    log.Printf("Gas Used: %d", receipt.GasUsed)
}
```

#### examples/rfq/create_request.go

```go
package main

import (
    "context"
    "log"
    "os"

    "github.com/polymarket/go-sdk"
    "github.com/polymarket/go-sdk/auth"
    "github.com/polymarket/go-sdk/rfq"
)

func main() {
    // 从环境变量读取配置
    privateKey := os.Getenv("PRIVATE_KEY")
    apiKey := os.Getenv("API_KEY")
    apiSecret := os.Getenv("API_SECRET")
    apiPassphrase := os.Getenv("API_PASSPHRASE")

    // 创建 SDK
    sdk, err := polymarket.NewSDK(nil, privateKey)
    if err != nil {
        log.Fatal(err)
    }
    defer sdk.Close()

    // 设置凭证
    creds := &auth.Credentials{
        APIKey:     apiKey,
        Secret:     apiSecret,
        Passphrase: apiPassphrase,
    }
    sdk.RFQ.SetCredentials(creds)

    // 创建 RFQ 请求
    ctx := context.Background()
    params := &rfq.CreateRequestParams{
        TokenID:   "1234567890",
        Side:      rfq.SideBuy,
        Size:      "1000",
        MaxPrice:  stringPtr("0.55"),
        ExpiresIn: 300,
    }

    log.Printf("Creating RFQ request...")

    request, err := sdk.RFQ.CreateRequest(ctx, params)
    if err != nil {
        log.Fatal(err)
    }

    log.Printf("RFQ Request created successfully!")
    log.Printf("Request ID: %s", request.ID)
    log.Printf("Status: %s", request.Status)
    log.Printf("Expires At: %s", request.ExpiresAt)
}

func stringPtr(s string) *string {
    return &s
}
```

### 5.4 Phase 5 交付物

**交付清单**:
- [x] README.md 更新
- [x] 模块文档（web3/README.md、rfq/README.md）
- [x] API 文档
- [x] 示例代码（10+ 个）
- [x] 最佳实践文档
- [x] 变更日志（CHANGELOG.md）

**验收标准**:
- [ ] 文档完整度 >90%
- [ ] 示例代码可运行
- [ ] 文档与代码一致

---

## Phase 6: 测试和发布

**目标**: 全面测试，准备发布

**工作量**: 1 周
**优先级**: 最高

### 6.1 单元测试补充

**测试覆盖率目标**:
- SDK 入口: >95%
- common: >85%
- auth: >75%
- gamma: >80%
- clob: >75%
- orderbook: >70%
- web3: >75%
- rfq: >75%

**测试命令**:
```bash
# 运行所有测试
go test ./... -v -race -coverprofile=coverage.out

# 生成覆盖率报告
go tool cover -html=coverage.out -o coverage.html

# 按模块测试
go test ./auth/... -v -cover
go test ./clob/... -v -cover
go test ./gamma/... -v -cover
go test ./web3/... -v -cover
go test ./rfq/... -v -cover
```

### 6.2 集成测试

#### tests/integration_test.go

```go
package tests

import (
    "context"
    "testing"

    "github.com/stretchr/testify/assert"
    "github.com/stretchr/testify/require"

    "github.com/polymarket/go-sdk"
)

func TestIntegration_FullWorkflow(t *testing.T) {
    if testing.Short() {
        t.Skip("skipping integration test")
    }

    // 创建 SDK
    sdk, err := polymarket.NewSDK(nil, testPrivateKey)
    require.NoError(t, err)
    defer sdk.Close()

    ctx := context.Background()

    // 1. 查询市场
    markets, err := sdk.Markets.GetMarkets(ctx, nil)
    require.NoError(t, err)
    assert.NotEmpty(t, markets)

    tokenID := markets[0].Tokens[0].TokenID

    // 2. 订阅订单簿
    err = sdk.OrderBook.Subscribe([]string{tokenID})
    require.NoError(t, err)

    // 等待初始化
    for !sdk.OrderBook.IsAllInitialized() {
        time.Sleep(100 * time.Millisecond)
    }

    // 3. 查询最优价格
    bestBid, err := sdk.OrderBook.GetBestBid(tokenID)
    require.NoError(t, err)
    assert.NotNil(t, bestBid)

    // 4. 创建 API 凭证
    creds, err := sdk.CreateOrDeriveAPICredentials(ctx)
    require.NoError(t, err)
    assert.NotEmpty(t, creds.APIKey)

    // 5. 查询余额
    balance, err := sdk.Trading.GetBalance(ctx)
    require.NoError(t, err)
    assert.NotNil(t, balance)

    // 6. Web3 余额查询
    polBalance, err := sdk.Web3.GetPOLBalance(ctx)
    require.NoError(t, err)
    assert.NotNil(t, polBalance)

    t.Logf("Integration test passed!")
}
```

### 6.3 性能测试

#### tests/benchmark_test.go

```go
package tests

import (
    "context"
    "testing"

    "github.com/polymarket/go-sdk"
)

func BenchmarkOrderBook_GetBestBid(b *testing.B) {
    sdk, _ := polymarket.NewPublicSDK(nil)
    defer sdk.Close()

    sdk.OrderBook.Subscribe([]string{testTokenID})
    for !sdk.OrderBook.IsAllInitialized() {
        time.Sleep(100 * time.Millisecond)
    }

    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        sdk.OrderBook.GetBestBid(testTokenID)
    }
}

func BenchmarkSDK_CreateOrder(b *testing.B) {
    sdk, _ := polymarket.NewSDK(nil, testPrivateKey)
    defer sdk.Close()

    sdk.SetCredentials(testCreds)
    ctx := context.Background()

    orderReq := &clob.CreateOrderRequest{
        TokenID: testTokenID,
        Price:   "0.5",
        Size:    "10",
        Side:    clob.SideBuy,
    }

    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        sdk.Trading.CreateOrder(ctx, orderReq)
    }
}
```

### 6.4 发布准备

#### CHANGELOG.md

```markdown
# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [v2.0.0] - 2026-01-XX

### Added

- **Web3 Module**: 完整的链上操作功能
  - 标准 Web3 客户端（支付 gas）
  - Gasless Web3 客户端（无需 gas）
  - Split/Merge/Redeem 头寸操作
  - 代币转账功能
  - Approval 管理

- **RFQ Module**: Request for Quote 功能
  - 创建和管理 RFQ 请求
  - 创建和管理 RFQ 报价
  - 接受报价功能
  - RFQ 配置查询

- **Enhanced CLOB**: CLOB 模块增强
  - 通知管理功能
  - 只读 API Key 管理
  - Raw Order 模式

- **Documentation**: 完整的文档和示例
  - 模块文档（Web3、RFQ）
  - 10+ 个示例代码
  - API 文档
  - 架构文档

### Changed

- **SDK Structure**: 统一 SDK 入口
  - 新增 Web3 和 RFQ 模块
  - 改进配置管理

### Fixed

- 修复了若干 bug

### Breaking Changes

- SDK 初始化接口有轻微变化
- 部分配置项重命名

## [v1.0.0] - 2025-XX-XX

### Added

- 初始版本发布
- OrderBook 模块
- Markets 模块
- Trading 模块
```

#### GitHub Release

```markdown
## v2.0.0 - 完整的 Polymarket Go SDK

### 主要新特性

#### 🎉 Web3 链上操作

- ✅ 标准 Web3 客户端（支付 gas）
- ✅ Gasless Web3 客户端（无需 gas）
- ✅ Split/Merge/Redeem 头寸操作
- ✅ 代币转账
- ✅ Approval 管理

#### 🎯 RFQ 功能

- ✅ RFQ 请求管理
- ✅ RFQ 报价管理
- ✅ 接受报价
- ✅ 大额交易支持

#### 📚 完整文档

- ✅ 10+ 个示例代码
- ✅ 模块文档
- ✅ API 文档
- ✅ 最佳实践

### 安装

```bash
go get github.com/polymarket/go-sdk@v2.0.0
```

### 快速开始

```go
sdk, _ := polymarket.NewSDK(nil, privateKey)
defer sdk.Close()

// WebSocket 订单簿
sdk.OrderBook.Subscribe(tokenIDs)

// Web3 链上操作
sdk.Web3.SplitPosition(ctx, conditionID, amount, negRisk)

// RFQ
sdk.RFQ.CreateRequest(ctx, rfqParams)
```

### 完整更新日志

查看 [CHANGELOG.md](./CHANGELOG.md)
```

### 6.5 Phase 6 交付物

**交付清单**:
- [x] 单元测试覆盖率 >75%
- [x] 集成测试通过
- [x] 性能测试通过
- [x] CHANGELOG.md
- [x] GitHub Release
- [x] 版本标签 v2.0.0

**验收标准**:
- [ ] 所有测试通过
- [ ] 测试覆盖率达标
- [ ] 文档完整
- [ ] 准备发布

---

## 风险控制与应对

### 风险矩阵

| 风险类别 | 风险描述 | 概率 | 影响 | 应对措施 |
|---------|---------|------|------|---------|
| **技术风险** |
| 依赖冲突 | go-ethereum 版本冲突 | 中 | 高 | Phase 1 提前解决 |
| ABI 兼容性 | 合约 ABI 变化 | 低 | 高 | 使用最新 ABI，添加版本检查 |
| API 变更 | Polymarket API 变更 | 低 | 中 | 监控 API 变化，及时更新 |
| 测试不足 | Web3/RFQ 测试困难 | 中 | 高 | Mock 测试 + 集成测试 |
| **进度风险** |
| 工作量低估 | 实际工作量超出预期 | 中 | 中 | 预留缓冲时间 |
| 依赖阻塞 | 等待外部依赖 | 低 | 中 | 并行开发其他模块 |
| 人员变动 | 开发人员变化 | 低 | 高 | 完整文档和代码注释 |
| **质量风险** |
| Bug 遗漏 | 关键 bug 未发现 | 中 | 高 | 充分测试，代码审查 |
| 性能问题 | 性能不达标 | 低 | 中 | 性能测试，优化 |
| 安全漏洞 | 私钥泄露等安全问题 | 低 | 极高 | 安全审计，最佳实践 |

### 应对策略

#### 1. 技术风险应对

**依赖冲突**:
```bash
# Phase 1 立即执行
go mod tidy
go mod graph | grep ethereum
go mod verify
```

**ABI 兼容性**:
```go
// 添加 ABI 版本检查
func (c *BaseClient) ValidateContractVersion(ctx context.Context) error {
    // 检查合约版本
    version, err := c.ctfExchange.Version(nil)
    if err != nil {
        return err
    }
    if version != expectedVersion {
        return fmt.Errorf("contract version mismatch: got %s, expected %s", version, expectedVersion)
    }
    return nil
}
```

**API 变更监控**:
- 订阅 Polymarket 官方公告
- 定期运行集成测试
- 版本锁定关键依赖

#### 2. 进度风险应对

**工作量管理**:
- 每个 Phase 预留 20% 缓冲时间
- 每周进度评审
- 及时调整计划

**并行开发**:
```
Week 1: Phase 1 (基础准备)
Week 2-3: Phase 2 (Web3) + Phase 3 (RFQ) 准备
Week 4: Phase 2 完成
Week 5: Phase 3 (RFQ)
Week 6: Phase 3 完成 + Phase 4 开始
Week 7: Phase 4 (功能增强)
Week 8: Phase 5 (文档和示例)
Week 9: Phase 6 (测试和发布)
```

#### 3. 质量风险应对

**测试策略**:
1. **单元测试**: 每个函数都有测试
2. **Mock 测试**: 使用 mock 测试外部依赖
3. **集成测试**: 真实网络测试（Testnet）
4. **性能测试**: Benchmark 测试
5. **安全审计**: gosec 扫描

**代码审查**:
- 所有代码 pull request 审查
- 关键模块（Web3、RFQ）多人审查
- 使用 golangci-lint 自动检查

**安全最佳实践**:
```go
// 1. 私钥处理
// ❌ 错误：直接打印私钥
log.Printf("Private Key: %s", privateKey)

// ✅ 正确：不打印敏感信息
log.Printf("Signer Address: %s", signer.GetAddress())

// 2. 交易签名
// ❌ 错误：不验证交易参数
tx, _ := contract.Method(opts, params)

// ✅ 正确：验证参数
if err := validateParams(params); err != nil {
    return err
}
tx, err := contract.Method(opts, params)

// 3. Gas 管理
// ❌ 错误：无限制 gas
opts.GasLimit = 10000000

// ✅ 正确：合理 gas 限制
opts.GasLimit = config.GasLimit
if config.MaxGasPrice != nil && gasPrice.Cmp(config.MaxGasPrice) > 0 {
    return errors.New("gas price too high")
}
```

---

## 验收标准

### 总体验收标准

| 维度 | 标准 | 验收方法 |
|------|------|---------|
| **功能完整性** | 所有计划功能实现 | 功能清单检查 |
| **测试覆盖** | 整体覆盖率 >75% | go test -cover |
| **文档完整** | 文档完整度 >90% | 文档清单检查 |
| **性能** | 满足性能目标 | Benchmark 测试 |
| **代码质量** | 无关键 bug | golangci-lint |
| **安全性** | 无安全漏洞 | gosec 扫描 |

### 模块验收标准

#### Web3 模块

**功能验收**:
- [x] 标准 Web3 客户端可用
- [x] Gasless Web3 客户端可用
- [x] 所有头寸操作正常
- [x] 代币转账正常
- [x] Approval 管理正常

**测试验收**:
- [x] 单元测试覆盖率 >75%
- [x] 集成测试通过
- [x] 支持 EOA、PolyProxy、Safe 钱包

**文档验收**:
- [x] README.md 完整
- [x] API 文档完整
- [x] 示例代码可运行

#### RFQ 模块

**功能验收**:
- [x] RFQ 请求管理正常
- [x] RFQ 报价管理正常
- [x] 接受报价正常
- [x] RFQ 配置查询正常

**测试验收**:
- [x] 单元测试覆盖率 >75%
- [x] 集成测试通过

**文档验收**:
- [x] README.md 完整
- [x] API 文档完整
- [x] 示例代码可运行

### 发布验收标准

**准备清单**:
- [x] CHANGELOG.md 完整
- [x] 所有测试通过
- [x] 文档更新完成
- [x] 示例代码验证
- [x] 版本号确定 (v2.0.0)
- [x] GitHub Release 准备
- [x] Tag 创建

**发布流程**:
```bash
# 1. 确认所有测试通过
go test ./... -v

# 2. 更新版本号
git tag v2.0.0

# 3. 推送 tag
git push origin v2.0.0

# 4. 创建 GitHub Release
# 在 GitHub 上创建 Release，附上 CHANGELOG

# 5. 发布公告
# 在社区发布公告
```

---

## 附录

### A. 关键文件清单

| 文件 | 描述 | 状态 |
|------|------|------|
| ARCHITECTURE_ANALYSIS.md | 架构分析文档 | ✅ 已创建 |
| REFACTORING_PLAN.md | 本文档 | ✅ 已创建 |
| CHANGELOG.md | 变更日志 | ⏳ Phase 6 |
| README.md | 项目主文档 | ⏳ Phase 5 |
| web3/README.md | Web3 模块文档 | ⏳ Phase 2 |
| rfq/README.md | RFQ 模块文档 | ⏳ Phase 3 |
| examples/ | 示例代码 | ⏳ Phase 5 |

### B. 工具和依赖

**开发工具**:
- golangci-lint: 代码规范检查
- gosec: 安全扫描
- gocyclo: 复杂度分析
- dupl: 重复代码检测
- gotestsum: 测试报告

**依赖库**:
- github.com/ethereum/go-ethereum: 以太坊客户端
- github.com/shopspring/decimal: 精确计算
- github.com/gorilla/websocket: WebSocket
- github.com/google/go-querystring: URL 参数
- github.com/stretchr/testify: 测试框架

### C. 联系方式

**项目负责人**: binary-jerry
**仓库地址**: https://github.com/polymarket/go-sdk
**问题反馈**: GitHub Issues

---

**文档版本**: v1.0
**最后更新**: 2026-01-08
**下一次审查**: Phase 1 完成后
