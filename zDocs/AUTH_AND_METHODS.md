# Polymarket 认证与 SDK 方法指南

本文档基于 Polymarket SDK 代码逻辑与官方规范，整理了 **认证体系**、**核心方法分类** 及 **使用流程**。

## 目录

1. [认证体系架构](#1-认证体系架构)
2. [SDK 模块与方法](#2-sdk-模块与方法)
3. [使用流程与代码示例](#3-使用流程与代码示例)
4. [安全建议](#4-安全建议)

---

## 1. 认证体系架构

Polymarket 采用 **双层认证架构 (L1 & L2)**，将身份验证与日常操作解耦，以提高安全性。

### Layer 1 (L1) - 身份验证层
*   **核心密钥**: Ethereum 私钥 (Private Key)。
*   **认证方式**: EIP-712 签名。
*   **用途**:
    1.  **管理 API 凭证**: 创建 (`Create`) 或衍生 (`Derive`) L2 层的 API Key。
    2.  **签名关键操作**: 如签署订单 (Sign Order)、提现等高敏感操作。
*   **特点**: 私钥不直接参与 HTTP 请求通信，仅用于本地签名。

### Layer 2 (L2) - 业务操作层
*   **核心密钥**: API 凭证 (`APIKey`, `Secret`, `Passphrase`)。
*   **认证方式**: HMAC-SHA256 签名 (生成 `POLY_SIGNATURE` 等 HTTP Headers)。
*   **用途**:
    1.  **日常交易**: 提交订单、取消订单。
    2.  **数据查询**: 查询私有账户数据（余额、持仓、成交历史）。
*   **特点**: 凭证可撤销、可轮换，适合服务器端部署。

---

## 2. SDK 模块与方法

SDK 按照功能领域划分为四个主要模块，对应不同的认证需求：

### 2.1 Auth 模块 (认证)
> **代码路径**: `@polymarket-sdk/auth/`

负责底层的签名与凭证管理，通常由其他模块内部调用。

*   **CredentialsManager**: 管理 API 凭证的创建与存储。
    *   `CreateAPIKey`: 随机生成新凭证。
    *   `DeriveAPIKey`: 基于 Nonce 确定性衍生凭证（推荐）。
*   **L1Signer**: 处理 EIP-712 签名（订单、认证消息）。
*   **L2Signer**: 处理 HTTP 请求的 HMAC 签名。

### 2.2 Market 模块 (市场数据)
> **代码路径**: `@polymarket-sdk/market/` (原 gamma)

提供公开的市场查询接口，**无需认证** (Public Methods)。

*   **查询列表**: `GetMarkets`, `GetAllMarkets`, `GetActiveMarkets`, `GetNewMarkets`...
*   **查询单个**: `GetMarket`, `GetMarketBySlug`.
*   **辅助查询**: 按标签/分类/搜索 (`GetMarketsByTag`, `GetMarketsBySearch`).

### 2.3 OrderBook 模块 (实时行情)
> **代码路径**: `@polymarket-sdk/orderbook/`

通过 WebSocket 维护本地实时订单簿，**无需认证** (Public Methods)。

*   **订阅**: `Subscribe`.
*   **查询**: `GetBestBid`, `GetBestAsk`, `GetMidPrice`, `GetSpread`.
*   **深度与计算**: `GetDepth`, `ScanAsksBelow` (计算均价), `SimulateBuyAsks` (模拟吃单).

### 2.4 Trading 模块 (交易)
> **代码路径**: `@polymarket-sdk/trading/` (原 clob)

核心交易功能，需 **L1 (签名)** 和 **L2 (通信)** 双重认证。

*   **订单管理**: `CreateOrder` (签名+提交), `CancelOrder`, `CancelAllOrders`.
*   **账户信息**: `GetBalanceAllowance` (余额), `GetTrades` (历史成交).
*   **内部逻辑**: 自动处理 L1 签名（EIP-712）和 L2 鉴权头。

---

## 3. 使用流程与代码示例

### 场景 A: 初始化完整 SDK (推荐)

使用 `NewSDK` 可自动初始化所有模块。

```go
// 1. 准备配置
config := polymarket.DefaultConfig()
privateKey := os.Getenv("POLY_PRIVATE_KEY")

// 2. 初始化 SDK (自动处理 L1/L2 连接)
sdk, err := polymarket.NewSDK(config, privateKey)
if err != nil {
    log.Fatal(err)
}

// 3. 检查并获取 L2 凭证 (如果不存在则自动创建/衍生)
// SDK 内部会自动维护 Creds，这里仅作演示
if err := sdk.Trading.EnsureCredentials(ctx); err != nil {
    log.Fatal("Auth failed:", err)
}
```

### 场景 B: 仅查询市场 (Public Only)

无需私钥，仅使用 Market 或 OrderBook 模块。

```go
// 1. 初始化市场客户端
marketClient := market.NewClient(nil) // 使用默认配置

// 2. 查询热门市场
markets, _ := marketClient.GetPopularMarkets(ctx, 10)
for _, m := range markets {
    fmt.Printf("Market: %s, ID: %s\n", m.Question, m.ID)
}
```

### 场景 C: 执行交易 (完整流程)

```go
// 1. 订阅行情 (获取实时价格)
sdk.OrderBook.Subscribe([]string{tokenID})
// ...等待数据同步...
bestAsk, _ := sdk.OrderBook.GetBestAsk(tokenID)

// 2. 构建并提交订单
// 注意: CreateOrder 内部会自动进行 L1 签名(私钥) 和 L2 认证(API Key)
orderReq := &trading.CreateOrderRequest{
    TokenID:   tokenID,
    Side:      trading.OrderSideBuy,
    Price:     bestAsk.Price,
    Size:      decimal.NewFromFloat(10.0),
    Type:      trading.OrderTypeGTC,
}

resp, err := sdk.Trading.CreateOrder(ctx, orderReq)
if err != nil {
    log.Fatal("Order failed:", err)
}
fmt.Printf("Order Submitted: %s\n", resp.OrderID)
```

---

## 4. 安全建议

1.  **私钥保护**:
    *   绝不将私钥硬编码在代码中。
    *   生产环境应通过环境变量 (`OS_ENV`) 或密钥管理服务 (KMS/Vault) 加载。
2.  **凭证管理**:
    *   推荐使用 `DeriveAPICredentials` (衍生模式)，它基于私钥和 Nonce 确定性生成凭证，无需在服务器持久化存储 `APIKey/Secret` 文件。
    *   SDK 的 `CreateOrDeriveAPICredentials` 方法默认采用此模式。
3.  **最小权限**:
    *   如果只需读取数据，请使用 `NewPublicSDK` 或单独初始化 `market`/`orderbook` 客户端，避免加载私钥。
