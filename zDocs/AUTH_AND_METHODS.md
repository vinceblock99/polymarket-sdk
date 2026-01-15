# Polymarket 认证架构与 SDK 指南

本文档全面解析 Polymarket 的**双层钱包架构**、**认证凭证体系**及 SDK 各模块的**正确使用方式**。

---

## 1. 核心架构：EOA 与 Proxy Wallet

理解 Polymarket 的账户结构是使用 SDK 的前提。

### 1.1 双地址模型

用户在 Polymarket 上拥有两个关联地址：

| 角色 | 地址类型 | 示例 | 控制权 | 用途 |
| :--- | :--- | :--- | :--- | :--- |
| **EOA** | 外部账户 | `0xA13d...` (Magic/MetaMask) | **私钥** | **签名者**。生成 Trading Key、发起所有操作。 |
| **Proxy** | 智能合约钱包 | `0xD725...` (Polymarket 分配) | **Relayer** | **执行者**。持有资金、执行 Gasless 链上操作。 |

> **关键点**: 您持有 EOA 的私钥，但链上交易记录（如在 Polygonscan 上）通常显示由 Proxy Wallet 发起，这是因为使用了 Gasless Relayer 机制。

### 1.2 Proxy Wallet 签名类型

Proxy Wallet 下单需要指定 `signature_type`，它由账户的登录方式决定：

- **0**: 直接使用 EOA 下单（不走 Proxy Wallet）
- **1**: Magic/Email 登录（邮箱/短信钱包）
- **2**: Browser Wallet 登录（MetaMask / Coinbase Wallet）

> **注意**: `builder.address` 是 L2 凭证相关信息，不等同于 Proxy Wallet 地址。下单时 `Funder/Maker` 必须使用 Proxy Wallet 地址，并与对应的 `signature_type` 匹配，否则会出现 `invalid signature`。

---

## 2. 认证凭证体系 (Keys & Auth)

SDK 使用两套完全独立的凭证系统，分别对应不同的业务场景。**混用会导致 401 错误。**

### 2.1 凭证对比表

| 特性 | **Trading API Key** (L2) | **Builder API Key** (Relayer) |
| :--- | :--- | :--- |
| **核心用途** | **CLOB 交易** (下单/撤单/查余额) | **Gasless 链上操作** (Split/Merge/Redeem) |
| **对应模块** | `sdk.Trading` | `sdk.Polygon` |
| **获取方式** | **自动衍生** (由 L1 私钥生成) | **手动获取** (Polymarket 网站设置) |
| **服务端点** | `clob.polymarket.com` | `relayer-v2.polymarket.com` |
| **配置要求** | 无需配置 (SDK 自动管理) | 需填入 `config.json` |

### 2.2 详细说明

#### A. Layer 1 (L1) - 身份主权
*   **凭证**: EOA 私钥 (Private Key)。
*   **作用**: 整个账户的最高控制权。用于对所有请求进行 EIP-712 签名。SDK 初始化时**必须**提供。

#### B. Layer 2 (L2) - 交易会话 (Trading)
*   **凭证**: Trading API Key/Secret/Passphrase（都通过**EOA 私钥**生成）。
*   **机制**: SDK 使用 **EOA 私钥** 通过 `CreateOrDeriveAPICredentials` 自动获取。此凭证用于 HMAC 请求签名。
*   **适用**: 高频交易场景。
*   **创建 vs 衍生（官方文档规范）**:
    - **Derive**: `GET /auth/derive-api-key`（无请求体，签名在头部，默认 nonce=0）。确定性返回已有凭证，适合“找回”同一 nonce 下的 Key。
    - **Create**: `POST /auth/api-key`。创建全新凭证，适合首次注册或需要新凭证时。
    - 两者均需要 EOA 私钥完成 L1 签名（`POLY_SIGNATURE` 等头部字段）。

#### C. Relayer - 链上代理 (Builder)
*   **凭证**: Builder API Key/Secret/Passphrase。
*   **获取方式**:
    1. 访问 https://polymarket.com/settings?tab=builder
    2. 在 "Builder Keys" 部分点击 "+ Create New"
    3. 复制三个凭证字段
*   **机制**: 用于验证 Relayer 服务调用权限。
*   **适用**: Split/Merge/Redeem 等涉及合约交互的操作。

---

## 3. SDK 模块与认证要求

| 模块 | 代码路径 | 认证要求 | 功能描述 |
| :--- | :--- | :--- | :--- |
| **Market** | `sdk.Market` | **无 (Public)** | 查询市场元数据 (Gamma API)。 |
| **OrderBook** | `sdk.OrderBook` | **无 (Public)** | WebSocket 实时订单簿推送。 |
| **Trading** | `sdk.Trading` | **L1 私钥 + L2 Key** | 下单、撤单、查询账户 CLOB 余额。SDK 自动处理 L2 Key。 |
| **Polygon** | `sdk.Polygon` | **L1 私钥 + Builder Key** | 调用 CTF 合约进行铸造/销毁/赎回。支持 Gasless。 |
| **Auth** | `sdk.Auth` | **L1 私钥** | 底层签名工具，一般由其他模块内部调用。 |

---

## 4. 标准使用流程

### 场景 A: 仅做交易 (Trading Only)
**绝大多数用户的场景。不需要 Builder Key。**

```go
// 1. 仅需 EOA 私钥
sdk, _ := polymarket.NewSDK(nil, eoaPrivateKey)

// 2. SDK 自动衍生 Trading 凭证 (无需手动配置)
// 首次运行会自动注册 Key，后续运行会计算出相同的 Key
creds, _ := sdk.Trading.CreateOrDeriveAPICredentials(ctx)

// 3. 开始交易
sdk.Trading.CreateOrder(ctx, &trading.CreateOrderRequest{...})
```

### 场景 B: 链上操作 (Gasless Ops)
**仅当需要操作底层 Token 时。**

1.  访问 [Polymarket Builder Settings](https://polymarket.com/settings?tab=builder) 获取 API Key。
2.  配置到 `confidential/config.json`。

```go
// 1. 加载包含 Builder Key 的配置
config, _ := config.LoadConfig()

// 2. 初始化 SDK
sdk, _ := polymarket.NewSDK(sdkConfig, config.EOA.PrivateKey)

// 3. 执行 Gasless Split (USDC -> YES/NO)
// 内部流程: EOA 签名 -> Relayer 验证 Builder Key -> Proxy Wallet 执行合约
sdk.Polygon.SplitPosition(ctx, conditionID, amount)
```

---

## 5. 常见问题 (FAQ)

**Q: 为什么我在 Polygonscan 上看到是 Proxy Wallet 在转账，而不是我的 EOA？**
A: 这是 Gasless 机制的特性。Relayer 接收您的签名后，指示 Proxy Wallet 执行操作并代付 Gas。您的资产实际上存储在 Proxy Wallet 中（针对链上 Token）或 CLOB 系统中（针对交易保证金）。

**Q: 需要充值 MATIC 吗？**
A: 不需要。只要使用 SDK 的默认 Gasless 模式，所有链上操作均由 Relayer 代付 Gas。
