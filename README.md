# Polymarket Go SDK

一个完整的 Go 语言 SDK，用于与 Polymarket 预测市场交互，涵盖实时行情、市场数据、交易执行及链上操作。

## 项目结构

```text
polymarket-sdk/
├── sdk.go              # 统一 SDK 入口
├── go.mod              # Go 模块定义
├── go.sum              # 依赖锁定
├── Makefile            # 构建脚本
├── internal/           # 内部实现包
│   ├── auth/           # 认证模块 (L1 EIP-712 / L2 HMAC)
│   ├── config/         # 配置管理
│   ├── market/         # 市场数据模块 (Public API)
│   ├── orderbook/      # 订单簿模块 (WebSocket)
│   ├── polygon/        # 链上操作模块 (USDC/CTF)
│   ├── trading/        # 交易模块 (CLOB API)
│   └── websocket/      # WebSocket 模块 (订单簿/订单/成交)
├── pkg/                # 公共工具包
│   ├── aws/            # AWS 服务集成 (Secrets Manager)
│   ├── common/         # 公共常量与端点
│   ├── errors/         # 错误定义
│   ├── http/           # HTTP 客户端
│   ├── logger/         # 日志工具
│   └── utils/          # 通用工具函数
├── apps/               # 应用程序
│   ├── makerladder/    # MakerLadder 做市策略
│   └── examples/       # 使用示例代码
└── docs/               # 文档
```

## 架构概览

SDK 采用模块化设计，统一入口 `NewSDK` 自动初始化各子模块：

```go
sdk, _ := polymarket.NewSDK(config, privateKey)
// sdk.Markets   - 市场数据 (Public Gamma API)
// sdk.OrderBook - 实时行情 (Public WebSocket)
// sdk.Trading   - 交易执行 (L2 Auth CLOB API)
// sdk.Polygon   - 链上操作 (L1 Auth / Gasless)
// Auth 模块虽然主要由 Trading 内部调用，但也可用于独立的签名和凭证管理

// WebSocket 模块可独立使用:
// websocket.MarketManager - 订单簿实时数据 (Public)
// websocket.UserManager   - 订单/成交事件 (Private, 需 API Key)
```

## 模块功能说明

### 1. Markets 模块
> 提供市场元数据查询，基于 Gamma API，无需认证。

| 功能 | 方法示例 | 说明 |
| :--- | :--- | :--- |
| **市场列表** | `GetActiveMarkets`, `GetFeaturedMarkets` | 获取活跃或精选市场 |
| **市场详情** | `GetMarket`, `GetMarketBySlug`, `GetMarketByConditionID` | 获取单个市场详细信息 |
| **筛选搜索** | `SearchMarkets`, `GetMarketsByTag`, `GetMarketsByCategory` | 按关键词、标签或分类搜索 |
| **特殊市场** | `GetNegRiskMarkets`, `GetTopVolumeMarkets`, `GetEndingSoonMarkets` | 获取 NegRisk、高交易量或即将结束的市场 |
| **分页查询** | `GetMarkets`, `GetAllMarkets` | 基础列表查询，支持分页和自定义参数 |

*接口定义参考: `market/types.go` - `MarketAPI`*

### 2. OrderBook 模块
> 维护本地实时订单簿，无需认证。

| 功能 | 方法示例 | 说明 |
| :--- | :--- | :--- |
| **订阅** | `Subscribe([]string{tokenID})` | 订阅 Token 实时更新 |
| **最优价** | `GetBestBid`, `GetBestAsk`, `GetBBO` | 获取最佳买卖价及量 |
| **计算** | `GetMidPrice`, `GetSpread` | 计算中间价和价差 |
| **深度** | `GetDepth(tokenID, depth)` | 获取指定深度的买卖盘 |
| **模拟** | `SimulateBuyAsks`, `ScanAsksBelow` | 模拟吃单成本计算 |

*接口定义参考: `orderbook/types.go` - `ClientAPI`*

### 3. WebSocket 模块
> 提供实时 WebSocket 订阅，包含公开订单簿数据和私有订单/成交事件。

#### Market Channel (公开)
订阅实时订单簿更新，无需认证。

| 功能 | 方法示例 | 说明 |
| :--- | :--- | :--- |
| **订阅** | `Subscribe(tokenIDs)` | 订阅多个 Token 的订单簿 |
| **订单簿** | `GetOrderBook(tokenID)` | 获取指定 Token 的订单簿 |
| **状态** | `IsInitialized(tokenID)` | 检查订单簿是否初始化 |
| **更新** | `Updates()` | 获取更新通知 Channel |

```go
manager := websocket.NewMarketManager(config)
manager.Subscribe([]string{tokenID1, tokenID2})

for update := range manager.Updates() {
    ob := manager.GetOrderBook(update.TokenID)
    bbo := ob.GetBBO()
    logger.Info("BBO", "bid", bbo.Bid, "ask", bbo.Ask)
}
```

#### User Channel (私有)
订阅订单状态和成交事件，需要 API Key 认证。

| 功能 | 方法示例 | 说明 |
| :--- | :--- | :--- |
| **订阅** | `Subscribe(conditionIDs)` | 订阅市场的订单/成交事件 |
| **订单更新** | `OrderUpdates()` | 获取订单事件 Channel |
| **成交更新** | `TradeUpdates()` | 获取成交事件 Channel |
| **回调** | `OnOrder`, `OnTrade` | 设置事件回调 |

```go
auth := &websocket.WSAuthPayload{
    APIKey:     creds.APIKey,
    Secret:     creds.Secret,
    Passphrase: creds.Passphrase,
}
manager := websocket.NewUserManager(config, auth)
manager.Subscribe([]string{conditionID})

// 订单事件: PLACEMENT, UPDATE, CANCELLATION
for order := range manager.OrderUpdates() {
    logger.Info("order", "type", order.Type, "id", order.ID, "price", order.Price)
}

// 成交事件: MATCHED, MINED, CONFIRMED
for trade := range manager.TradeUpdates() {
    logger.Info("trade", "status", trade.Status, "price", trade.Price, "size", trade.Size)
}
```

#### 日志
WebSocket 模块使用全局 logger，日志输出到 `ws.log`：
```go
// 初始化全局 logger
cleanup := logger.Init("info", "logs")
defer cleanup()

// WebSocket 日志自动写入 logs/ws.log
```

*接口定义参考: `websocket/types.go`, `websocket/market_manager.go`, `websocket/user_manager.go`*

### 4. Trading 模块
> 核心交易功能，需 L2 (API Key) 认证。SDK 会自动处理签名。

| 功能 | 方法示例 | 说明 |
| :--- | :--- | :--- |
| **下单** | `CreateOrder` | 创建并提交订单 (GTC/FOK/GTD) |
| **撤单** | `CancelOrder`, `CancelAllOrders` | 撤销指定或全部订单 |
| **账户** | `GetBalanceAllowance` | 查询 USDC/Token 余额 |
| **历史** | `GetTrades` | 查询历史成交记录 |

*接口定义参考: `trading/types.go` - `Client` (interface)*

### 5. Polygon 模块
> 链上合约交互，需 L1 (私钥) 认证。支持 Gasless 模式。

| 功能 | 方法示例 | 说明 |
| :--- | :--- | :--- |
| **铸造** | `SplitPosition` | USDC → YES + NO |
| **销毁** | `MergePosition` | YES + NO → USDC |
| **赎回** | `RedeemPosition` | 结算后兑换获胜 Token |
| **配置** | `EnableGasless` | 默认启用 Relayer 代付 Gas |

*接口定义参考: `polygon/types.go` - `Client` (interface)*

### 6. Auth 模块
> 基础认证服务，负责签名和凭证管理。通常由 SDK 自动处理，但也可独立使用。

| 功能 | 方法示例 | 说明 |
| :--- | :--- | :--- |
| **L1 签名** | `NewL1Signer` | 创建 EIP-712 签名器 (私钥操作) |
| **L2 签名** | `NewL2Signer` | 创建 HMAC 签名器 (API 请求鉴权) |
| **凭证管理** | `CreateAPIKey`, `DeriveAPIKey` | 生成随机或确定性 API 凭证 |
| **结构定义** | `Credentials` | 定义 API Key, Secret, Passphrase 结构 |

*接口定义参考: `auth/signer.go`, `auth/credentials.go`*

---

## 快速开始

### 安装
```bash
go get github.com/polymarket/go-sdk
```

### 初始化

**1. 公开模式 (仅查询)**
无需私钥，仅可用 `Markets` 和 `OrderBook` 模块。
```go
config := polymarket.DefaultConfig()
sdk := polymarket.NewPublicSDK(config)
defer sdk.Close()

// 查询市场
markets, _ := sdk.Markets.GetActiveMarkets(ctx, 10)
```

**2. 完整模式 (交易 + 链上)**
需提供私钥，可用所有模块。
```go
privateKey := os.Getenv("PRIVATE_KEY")
sdk, err := polymarket.NewSDK(nil, privateKey)
if err != nil {
    log.Fatal(err)
}
defer sdk.Close()

// 首次使用自动创建/衍生 API 凭证
creds, _ := sdk.Trading.CreateOrDeriveAPICredentials(ctx)
```

### 配置说明 (Config)

```go
type Config struct {
    // API 端点
    GammaEndpoint string // Gamma API (市场数据)
    CLOBEndpoint  string // CLOB API (交易)
    WSEndpoint    string // WebSocket (订单簿实时数据)

    // 策略配置
    HTTPTimeout  time.Duration
    MaxRetries   int
    
    // Polygon / Gasless
    RPCEndpoint     string
    UseGasless      bool // 默认 true (免 Matic)
    DisablePolygon  bool // 测试环境可设为 true 跳过链上初始化
}
```

---

## MakerLadder 做市策略

MakerLadder 是一个自动化做市策略应用，支持网格挂单、对冲和市场轮换。

### 运行方式

```bash
# 本地配置文件
./makerladder -account etc/account.yaml -strategy etc/strategy.yaml

# AWS Secrets Manager (推荐生产环境)
./makerladder -account-source aws -account-secret "polymarket/account" -strategy etc/strategy.yaml
```

### 命令行参数

| 参数 | 默认值 | 说明 |
| :--- | :--- | :--- |
| `-account-source` | `local` | 账户配置来源: `local` 或 `aws` |
| `-account` | `etc/account.yaml` | 本地账户配置文件路径 (source=local) |
| `-account-secret` | - | AWS Secrets Manager 密钥名称 (source=aws) |
| `-strategy` | `etc/strategy.yaml` | 策略配置文件路径 |
| `-logDir` | `apps/makerladder/logs` | 日志目录 |

### AWS Secret 格式

在 AWS Secrets Manager 中存储的账户配置 JSON 格式：

```json
{
  "private_key": "0x...",
  "signature_type": 1,
  "builder": {
    "address": "0x...",
    "api_key": "...",
    "secret": "...",
    "passphrase": "..."
  }
}
```

### 配置文件示例

**account.yaml**
```yaml
private_key: "0x..."
signature_type: 1
builder:
  address: "0x..."
  api_key: "..."
  secret: "..."
  passphrase: "..."
```

**strategy.yaml**
```yaml
market:
  base_slug: "btc-updown-15m-1768747500"
  step_seconds: 900

grid:
  ladder_levels:
    - { price: 0.50, size: 10 }
    - { price: 0.45, size: 20 }
    - { price: 0.40, size: 30 }
  open_window_duration: "5m"
  initial_spread: 0.04

hedge:
  max_total_cost: 0.95
  hedge_price_decay: "exponential"
  hedge_retry_interval: "60s"
  max_position_size: 1000

endgame:
  close_window: "1m"
  panic_sell_threshold: 0.05

system:
  poll_interval: "1s"
  gasless_merge: true
  log_level: "info"
```

---

## 开发调试

### 常用指令

```bash
# 运行所有测试
go test ./...

# 运行特定模块测试 (如 trading)
go test ./trading/...

# 格式化代码
go fmt ./...

# 运行示例
go run examples/main.go
go run examples/trading/main.go
```

### 文档资源
*   [API Endpoints 参考](docs/ENDPOINTS.md) - 官方 API 端点完整列表
*   [认证鉴权详解 (Auth & Methods)](docs/AUTH_AND_METHODS.md)
*   [Gasless 交易指南](docs/GASLESS_TRANSACTIONS.md)