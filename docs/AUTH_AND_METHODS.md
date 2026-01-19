# Polymarket 认证架构与 SDK 指南

本文档全面解析 Polymarket 的**双层钱包架构**、**认证凭证体系**及 SDK 各模块的**正确使用方式**。

---

## 1. 核心架构：EOA 与 Proxy Wallet

理解 Polymarket 的账户结构是使用 SDK 的前提。详细概念请参考 [核心概念文档](CONCEPTS_EOA_PROXY_BUILDER.md)。

### 1.1 双地址模型

用户在 Polymarket 上拥有两个关联地址：

| 角色 | 地址类型 | 示例 | 控制权 | 用途 |
| :--- | :--- | :--- | :--- | :--- |
| **EOA** | 外部账户 | `0xA13d...` (Magic/MetaMask) | **私钥** | **签名者**。生成 Trading Key、签署所有操作指令。 |
| **Proxy** | 智能合约钱包 | `0xD725...` (Polymarket 分配) | **EOA** | **资产金库**。**持有所有资金与头寸**、执行链上操作。 |

> **关键点**:
> 1. 您持有 EOA 的私钥，但链上资产（USDC 和 YES/NO Tokens）实际上存储在 Proxy Wallet 中。EOA 只是控制 Proxy Wallet 的“遥控器”。
> 2. **Proxy Wallet 地址** 与 **Builder API Key 绑定地址** 通常是**同一个**。

### 1.2 Proxy Wallet 签名类型

Proxy Wallet 下单需要指定 `signature_type`，它由账户的登录方式决定：

- **0**: 直接使用 EOA 下单（不走 Proxy Wallet，仅限老用户或特殊模式）
- **1**: Magic/Email 登录（邮箱/短信钱包）
- **2**: Browser Wallet 登录（MetaMask / Coinbase Wallet）

> **注意**: 下单时 `Funder/Maker` 通常应填写 Proxy Wallet 地址（因为钱在那里），而签名则由 EOA 完成。

---

## 2. 认证凭证体系 (Keys & Auth)

SDK 使用两套完全独立的凭证系统，分别对应不同的业务场景。

### 2.1 凭证对比表

| 特性 | **Trading API Key** (L2) | **Builder API Key** (Relayer) |
| :--- | :--- | :--- |
| **核心用途** | **CLOB 交易** (下单/撤单) | **Gasless 链上操作** (Split/Merge/Redeem) |
| **对应模块** | `sdk.Trading` | `sdk.Polygon` |
| **获取方式** | **自动衍生** (由 L1 私钥生成) | **手动获取** (Polymarket 网站设置) |
| **服务端点** | `clob.polymarket.com` | `relayer-v2.polymarket.com` |
| **鉴权实现** | `L2Signer` (标准 API 签名) | `BuilderSigner` (独立 HMAC 签名) |

### 2.2 详细说明

#### A. Layer 1 (L1) - 身份主权
*   **凭证**: EOA 私钥 (Private Key)。
*   **作用**: 整个账户的最高控制权。用于对所有请求进行 EIP-712 签名。SDK 初始化时**必须**提供。

#### B. Layer 2 (L2) - 交易会话 (Trading)
*   **凭证**: Trading API Key/Secret/Passphrase。
*   **机制**: SDK 使用 **EOA 私钥** 通过 `CreateOrDeriveAPICredentials` 自动获取。
*   **适用**: 高频交易场景，用于 CLOB 接口鉴权。

#### C. Relayer - 链上代理 (Builder)
*   **凭证**: Builder API Key/Secret/Passphrase。
*   **作用**: 授权使用 Polymarket 的 Relayer 服务（即“跑腿服务”）。
*   **机制**: 只有提供了有效的 Builder Key，Relayer 才会接受您的 Gasless 请求并代付 Gas。
*   **实现**: SDK 内部使用 `@polymarket-sdk/auth/builder_signer.go` 生成包含 `POLY_BUILDER_API_KEY` 等专用 Header 的请求。
*   **地址**: Builder 绑定的地址即为您的 Proxy Wallet 地址。
*   **适用**: Split/Merge/Redeem 等涉及链上状态变更的操作。

---

## 3. SDK 模块与认证要求

| 模块 | 代码路径 | 认证要求 | 功能描述 |
| :--- | :--- | :--- | :--- |
| **Market** | `sdk.Market` | **无 (Public)** | 查询市场元数据 (Gamma API)。 |
| **OrderBook** | `sdk.OrderBook` | **无 (Public)** | WebSocket 实时订单簿推送。 |
| **Trading** | `sdk.Trading` | **L1 私钥 + L2 Key** | 下单、撤单。SDK 自动处理 L2 Key。 |
| **Polygon** | `sdk.Polygon` | **L1 私钥 + Builder Key** | 通过 Relayer 驱动 Proxy Wallet 进行链上操作 (Gasless)。 |
| **Auth** | `sdk.Auth` | **L1 私钥** | 底层签名工具。 |

---

## 4. 标准使用流程

### 场景 A: 仅做交易 (Trading Only)
**不需要 Builder Key。**

```go
// 1. 仅需 EOA 私钥
sdk, _ := polymarket.NewSDK(nil, eoaPrivateKey)

// 2. SDK 自动衍生 Trading 凭证
creds, _ := sdk.Trading.CreateOrDeriveAPICredentials(ctx)

// 3. 开始交易 (资金在 Proxy Wallet 中，但操作由 SDK 处理)
sdk.Trading.CreateOrder(ctx, &trading.CreateOrderRequest{...})
```

### 场景 B: 链上操作 (Gasless Ops)
**需要操作 Token (Split/Merge) 或提取资金时。**

1.  访问 [Polymarket Builder Settings](https://polymarket.com/settings?tab=builder) 获取 API Key。
2.  配置到 `confidential/config.json`。

```go
// 1. 加载包含 Builder Key 的配置
config, _ := config.LoadConfig()

// 2. 初始化 SDK
sdk, _ := polymarket.NewSDK(sdkConfig, config.EOA.PrivateKey)

// 3. 执行 Gasless Split (USDC -> YES/NO)
// 流程: EOA 签名 -> 发送给 Relayer (使用 BuilderSigner 鉴权) -> Relayer 上链 -> Proxy Wallet 执行
sdk.Polygon.SplitPositionGasless(ctx, conditionID, amount)
```

---

## 5. 常见问题 (FAQ)

**Q: 为什么我在 Polygonscan 上看到是 Proxy Wallet 在转账，而不是我的 EOA？**
A: 因为 Proxy Wallet 才是您资产的真正持有者。EOA 只是发号施令的人。

**Q: 需要充值 MATIC 吗？**
A: 不需要。只要使用 SDK 的 Gasless 模式并配置了 Builder Key，所有链上操作均由 Relayer 代付 Gas。
