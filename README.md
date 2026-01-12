# Polymarket Go SDK

一个完整的 Go 语言 SDK，用于与 Polymarket 预测市场交互，支持实时订单簿、市场数据查询、交易和链上操作。

## 架构设计

### 模块结构

```
polymarket-sdk/
├── sdk.go              # 统一 SDK 入口
├── config.go           # 全局配置和常量
├── common/             # 公共模块
│   ├── errors.go       # 统一错误定义
│   ├── http.go         # HTTP 客户端封装
│   └── utils.go        # 工具函数
├── auth/               # 认证模块
│   ├── l1_signer.go    # L1 EIP-712 签名
│   ├── l2_signer.go    # L2 HMAC 签名
│   └── credentials.go  # 凭证管理
├── orderbook/          # 订单簿模块（WebSocket）
│   ├── sdk.go          # 订单簿 SDK
│   ├── manager.go      # 订单簿管理器
│   ├── ws_pool.go      # WebSocket 连接池
│   └── ws_client.go    # WebSocket 客户端
├── gamma/              # Gamma API（市场数据）
│   ├── client.go       # Gamma 客户端
│   └── markets.go      # 市场查询方法
├── clob/               # CLOB 交易模块
│   ├── client.go       # CLOB 客户端
│   ├── orders.go       # 订单操作
│   ├── account.go      # 账户查询
│   └── trades.go       # 交易历史
└── polygon/            # Polygon 链上操作
    ├── client.go       # Polygon 客户端
    ├── split.go        # Split 操作
    ├── merge.go        # Merge 操作
    ├── redeem.go       # Redeem 操作
    └── gasless.go      # Gasless 模式
```

## 模块功能

### OrderBook - 实时订单簿

**功能**: 通过 WebSocket 实时订阅订单簿数据，支持多 token 并发订阅。

**核心能力**:
- 实时订单簿快照和增量更新
- 自动连接池管理（每连接最多 50 个 token，自动分片）
- 指数退避自动重连机制
- 惰性排序优化（仅查询时排序，提升性能）
- 最优价格查询（Best Bid/Ask）
- 深度查询（指定深度的买卖盘）
- 扫描查询（价格区间内的订单）
- 更新通知（通过 channel 推送）

**适用场景**: 价格监控、套利检测、做市策略

### Markets - 市场数据查询

**功能**: 通过 Gamma API 查询市场信息，无需认证。

**核心能力**:
- 获取活跃市场列表
- 获取市场详情（问题、选项、流动性等）
- 搜索市场（关键词搜索）
- 按分类查询市场
- 获取市场 token 信息（YES/NO token ID）

**适用场景**: 市场发现、数据分析、策略研究

### Trading - 交易操作

**功能**: 通过 CLOB API 进行订单管理，需要 L2 认证。

**核心能力**:
- 创建订单（GTC/GTD/FOK/FAK）
- 取消订单
- 查询订单状态
- 查询订单历史
- 查询交易历史
- 查询账户余额和持仓
- 创建/衍生 API 凭证

**适用场景**: 自动化交易、策略执行、订单管理

### Polygon - 链上操作

**功能**: 直接与 Polygon 链上 CTF Exchange 合约交互，支持条件代币操作。

**核心能力**:
- **Split**: USDC → YES + NO 条件代币（做市、套利）
- **Merge**: YES + NO → USDC（提前退出、平仓）
- **Redeem**: 获胜代币 → USDC（市场结算后）
- 余额查询（POL、USDC、条件代币）
- Gasless 模式（无需 POL，Builder 代付 gas）

**适用场景**: 做市策略、套利策略、对冲策略、高频交易

### Auth - 认证系统

**功能**: 提供 L1 和 L2 双重认证机制。

**核心能力**:
- **L1 认证**: EIP-712 结构化数据签名，用于创建 API 凭证和签名订单
- **L2 认证**: HMAC-SHA256 签名，用于 API 请求认证
- 凭证管理（创建、衍生、存储）

## 功能特性

- ✅ **实时订单簿** - WebSocket 实时订阅，自动连接池管理
- ✅ **市场数据查询** - Gamma API 完整支持
- ✅ **交易操作** - 订单创建、取消、查询，支持多种订单类型
- ✅ **链上操作** - Split/Merge/Redeem，支持 Gasless 模式
- ✅ **双重认证** - L1 (EIP-712) 和 L2 (HMAC-SHA256)
- 🔥 **Gasless 模式** - 无需持有 POL，节省 gas 成本
- 🔄 **自动重连** - 指数退避重连机制
- 🛡️ **线程安全** - 所有 API 并发安全
- 🎯 **高精度计算** - 使用 decimal 库避免浮点精度问题

## 安装

```bash
go get github.com/polymarket/go-sdk
```

## 快速开始

### 公开 SDK（无需私钥）

```go
package main

import (
    "context"
    "log"
    "time"
    
    "github.com/polymarket/go-sdk"
)

func main() {
    // 创建公开 SDK（仅查询功能）
    sdk := polymarket.NewPublicSDK(nil)
    defer sdk.Close()

    ctx := context.Background()

    // 查询市场
    markets, _ := sdk.Markets.GetActiveMarkets(ctx, 10)
    for _, market := range markets {
        log.Printf("市场: %s", market.Question)
    }

    // 订阅订单簿
    tokenIDs := []string{"your-token-id"}
    sdk.OrderBook.Subscribe(tokenIDs)
    
    // 等待初始化
    for !sdk.OrderBook.IsAllInitialized() {
        time.Sleep(100 * time.Millisecond)
    }
    
    // 查询最优价格
    bestBid, _ := sdk.OrderBook.GetBestBid(tokenIDs[0])
    bestAsk, _ := sdk.OrderBook.GetBestAsk(tokenIDs[0])
    log.Printf("最优买价: %s @ %s", bestBid.Size, bestBid.Price)
    log.Printf("最优卖价: %s @ %s", bestAsk.Size, bestAsk.Price)
}
```

### 完整 SDK（需要私钥）

```go
package main

import (
    "context"
    "log"
    "math/big"
    "os"
    
    "github.com/polymarket/go-sdk"
    "github.com/polymarket/go-sdk/clob"
    "github.com/ethereum/go-ethereum/common"
)

func main() {
    privateKey := os.Getenv("PRIVATE_KEY")
    
    // 创建完整 SDK
    sdk, err := polymarket.NewSDK(nil, privateKey)
    if err != nil {
        log.Fatal(err)
    }
    defer sdk.Close()

    ctx := context.Background()
    log.Printf("钱包地址: %s", sdk.GetAddress())

    // 1. 创建 API 凭证
    creds, _ := sdk.CreateOrDeriveAPICredentials(ctx)

    // 2. 查询余额
    balance, _ := sdk.Trading.GetCollateralBalance(ctx)
    log.Printf("USDC 余额: %s", balance.Balance)

    // 3. 创建订单
    order, _ := sdk.Trading.CreateOrder(ctx, &clob.CreateOrderRequest{
        TokenID: "token-id",
        Side:    "BUY",
        Size:    "1.0",
        Price:   "0.50",
        Type:    "GTC",
    })

    // 4. Split 操作
    conditionID := common.HexToHash("0x...")
    amount := big.NewInt(1000000) // 1.0 USDC
    receipt, _ := sdk.Polygon.SplitPosition(conditionID, amount)
    log.Printf("Split 成功: %s", receipt.TxHash.Hex())
}
```

## SDK 初始化

### 公开 SDK

```go
sdk := polymarket.NewPublicSDK(nil)
// 可用: sdk.OrderBook, sdk.Markets
```

### 完整 SDK

```go
sdk, err := polymarket.NewSDK(nil, privateKey)
// 可用: sdk.OrderBook, sdk.Markets, sdk.Trading, sdk.Polygon
```

### 带凭证的交易 SDK

```go
creds := &auth.Credentials{
    APIKey:     "your-api-key",
    Secret:     "your-secret",
    Passphrase: "your-passphrase",
}
sdk, err := polymarket.NewTradingSDK(nil, privateKey, creds)
```

## 使用示例

### OrderBook - 实时订单簿

```go
// 订阅 token 列表
tokenIDs := []string{"token1", "token2"}
sdk.OrderBook.Subscribe(tokenIDs)

// 等待初始化
for !sdk.OrderBook.IsAllInitialized() {
    time.Sleep(100 * time.Millisecond)
}

// 查询最优价格
bestBid, _ := sdk.OrderBook.GetBestBid(tokenID)
bestAsk, _ := sdk.OrderBook.GetBestAsk(tokenID)

// 获取深度
bids, asks, _ := sdk.OrderBook.GetDepth(tokenID, 10)

// 监听更新
for update := range sdk.OrderBook.Updates() {
    log.Printf("Token %s 更新: %s", update.TokenID, update.EventType)
}
```

### Markets - 市场数据查询

```go
ctx := context.Background()

// 获取活跃市场
markets, _ := sdk.Markets.GetActiveMarkets(ctx, 10)

// 获取市场详情
market, _ := sdk.Markets.GetMarket(ctx, "market-slug")

// 搜索市场
results, _ := sdk.Markets.SearchMarkets(ctx, "bitcoin")
```

### Trading - 交易操作

```go
ctx := context.Background()

// 创建订单
order, _ := sdk.Trading.CreateOrder(ctx, &clob.CreateOrderRequest{
    TokenID: "token-id",
    Side:    "BUY",
    Size:    "1.0",
    Price:   "0.50",
    Type:    "GTC", // GTC, GTD, FOK, FAK
})

// 查询订单
order, _ := sdk.Trading.GetOrder(ctx, order.ID)

// 取消订单
_ = sdk.Trading.CancelOrder(ctx, order.ID)

// 查询交易历史
trades, _ := sdk.Trading.GetTrades(ctx, &clob.GetTradesParams{
    Market: "market-slug",
})
```

### Polygon - 链上操作

```go
ctx := context.Background()
conditionID := common.HexToHash("0x...")
address := common.HexToAddress(sdk.GetAddress())

// 查询余额
usdcBalance, _ := sdk.Polygon.GetUSDCBalance(address)
polBalance, _ := sdk.Polygon.GetPOLBalance()

// Split: 1 USDC → 1 YES + 1 NO
amount := big.NewInt(1000000) // 1.0 USDC
receipt, _ := sdk.Polygon.SplitPosition(conditionID, amount)

// Merge: 1 YES + 1 NO → 1 USDC
receipt, _ := sdk.Polygon.MergePosition(conditionID, amount)

// Redeem: 获胜代币 → USDC
indexSets := []*big.Int{big.NewInt(1)} // YES = 1, NO = 2
receipt, _ := sdk.Polygon.RedeemPosition(conditionID, indexSets)
```

### Gasless 模式

```go
import "github.com/polymarket/go-sdk/polygon"

// SDK 默认启用 Gasless 模式
// 无需持有 POL，Polymarket Builder 代付 gas 费

if gaslessClient, ok := sdk.Polygon.(*polygon.GaslessClient); ok {
    response, _ := gaslessClient.SplitPositionGasless(conditionID, amount)
    // Gas 费: $0 ✅
}

// 禁用 Gasless（需要 POL）
config := polymarket.DefaultConfig()
config.UseGasless = false
sdk, _ := polymarket.NewSDK(config, privateKey)
```

## 认证系统

Polymarket 使用双重认证机制：

**L1 认证** (EIP-712): 用于创建 API 凭证和签名订单
```go
l1Signer, _ := auth.NewL1Signer(privateKey, 137)
creds, _ := l1Signer.CreateAPICredentials(ctx, clobEndpoint)
```

**L2 认证** (HMAC-SHA256): 用于 API 请求认证
```go
l2Signer := auth.NewL2Signer(address, creds)
headers, _ := l2Signer.GetAuthHeaders("POST", "/orders", body)
```

**完整流程**:
```
私钥 → L1Signer → EIP-712 签名 → POST /auth/api-key → Credentials
Credentials → L2Signer → HMAC-SHA256 → API 请求头
```

## 配置

### 默认配置

```go
config := polymarket.DefaultConfig()
// 默认值：
// - Gamma API: https://gamma-api.polymarket.com
// - CLOB API: https://clob.polymarket.com
// - WebSocket: wss://ws-subscriptions-clob.polymarket.com/ws/market
// - Polygon RPC: https://polygon-rpc.com
// - Gasless: true
```

### 自定义配置

```go
config := &polymarket.Config{
    // API 端点
    GammaEndpoint: "https://market-api.polymarket.com",
    CLOBEndpoint:  "https://clob.polymarket.com",
    WSEndpoint:    "wss://ws-subscriptions-clob.polymarket.com/ws/market",
    
    // HTTP 配置
    HTTPTimeout:   30 * time.Second,
    MaxRetries:    3,
    RetryDelayMs:  1000,
    
    // WebSocket 配置
    MaxTokensPerConn:     50,
    ReconnectMinInterval: 1000,
    ReconnectMaxInterval: 30000,
    ReconnectMaxAttempts: 0, // 0 = 无限重连
    
    // Polygon 配置
    RPCEndpoint:     "https://polygon-rpc.com",
    BuilderEndpoint: "https://builder.polymarket.com",
    UseGasless:      true,
}

sdk, _ := polymarket.NewSDK(config, privateKey)
```

## 合约地址（Polygon Mainnet）

| 合约 | 地址 |
|------|------|
| CTF Exchange | `0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e` |
| NegRisk Exchange | `0xC5d563A36AE78145C45a50134d48A1215220f80a` |
| NegRisk Adapter | `0xd91E80cF2E7be2e162c6513ceD06f1dD0dA35296` |
| Collateral (USDC) | `0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174` |
| Conditional Tokens | `0x4D97DCd97eC945f40cF65F87097ACe5EA0476045` |

## 策略示例

### 套利机会检测

```go
for update := range sdk.OrderBook.Updates() {
    yesAsk, _ := sdk.OrderBook.GetBestAsk(yesTokenID)
    noAsk, _ := sdk.OrderBook.GetBestAsk(noTokenID)
    
    if yesAsk != nil && noAsk != nil {
        priceSum := yesAsk.Price.Add(noAsk.Price)
        if priceSum.LessThan(decimal.NewFromInt(1)) {
            // 套利机会：Split → 卖出 → 利润
            log.Printf("套利机会! YES=%s + NO=%s = %s < 1",
                yesAsk.Price, noAsk.Price, priceSum)
        }
    }
}
```

### 做市策略

```go
// 1. Split USDC 创建双边流动性
conditionID := common.HexToHash("0x...")
amount := big.NewInt(1000000000) // 1000 USDC
sdk.Polygon.SplitPosition(conditionID, amount)

// 2. 挂双边卖单
sdk.Trading.CreateOrder(ctx, &clob.CreateOrderRequest{
    TokenID: yesTokenID, Side: "SELL", Size: "1000", Price: "0.55", Type: "GTC",
})
sdk.Trading.CreateOrder(ctx, &clob.CreateOrderRequest{
    TokenID: noTokenID, Side: "SELL", Size: "1000", Price: "0.47", Type: "GTC",
})
```

## 错误处理

```go
import "github.com/polymarket/go-sdk/common"

if errors.Is(err, common.ErrNotInitialized) {
    // 订单簿尚未初始化
} else if errors.Is(err, common.ErrTokenNotFound) {
    // Token 未找到
} else if errors.Is(err, common.ErrInsufficientBalance) {
    // 余额不足
}
```

## 开发命令

```bash
# 构建
go build ./...

# 测试
go test ./...

# 格式化
go fmt ./...

# 检查
go vet ./...

# 运行示例
go run examples/markets/main.go
go run examples/trading/main.go
go run examples/polygon/main.go
```

## 注意事项

1. **API 凭证**: 首次使用交易功能需调用 `CreateOrDeriveAPICredentials()`
2. **USDC 精度**: 6 位小数（1 USDC = 1,000,000）
3. **Gasless 模式**: 默认启用，无需持有 POL
4. **订单簿初始化**: 查询前等待 `IsAllInitialized()` 返回 true
5. **资源释放**: 使用完毕后调用 `Close()` 释放资源

## 依赖

- `github.com/gorilla/websocket` - WebSocket 客户端
- `github.com/shopspring/decimal` - 精确十进制运算
- `github.com/ethereum/go-ethereum` - EIP-712 签名和区块链交互

## 文档

- [合并改造方案](./zDocs/MERGE_PLAN.md) - 架构分析与实施计划
- [认证与方法](./zDocs/AUTH_AND_METHODS.md) - 认证流程和 API 方法
- [量化交易分析](./zDocs/QUANTITATIVE_TRADING_ANALYSIS.md) - Polygon 功能在量化策略中的重要性
- [Polygon 模块文档](./polygon/README.md) - 链上操作详细文档

## License

MIT
