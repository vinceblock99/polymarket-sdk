# Polymarket CLOB 认证与方法完整指南

## 文档概述

本文档整合了 Polymarket CLOB 的认证架构、PrivateKey/API 凭证的作用，以及所有可用方法（L1/L2/Public）的完整说明。

**生成日期**: 2026-01-08  
**参考文档**: 
- [Polymarket CLOB L1 Methods](https://docs.polymarket.com/developers/CLOB/clients/methods-l1)
- [Polymarket CLOB L2 Methods](https://docs.polymarket.com/developers/CLOB/clients/methods-l2)
- [Polymarket CLOB Public Methods](https://docs.polymarket.com/developers/CLOB/clients/methods-public)

---

## 目录

1. [认证架构概览](#1-认证架构概览)
2. [PrivateKey 的作用](#2-privatekey-的作用)
3. [API 凭证的作用](#3-api-凭证的作用)
4. [L1 认证详解](#4-l1-认证详解)
5. [L2 认证详解](#5-l2-认证详解)
6. [L1 Methods](#6-l1-methods)
7. [L2 Methods](#7-l2-methods)
8. [Public Methods](#8-public-methods)
9. [使用示例](#9-使用示例)
10. [安全最佳实践](#10-安全最佳实践)

---

## 1. 认证架构概览

### 双层认证架构

Polymarket CLOB 采用**双层认证架构**，分离身份验证和请求认证：

```
┌─────────────────────────────────────────────────┐
│              Polymarket 认证架构                │
├─────────────────────────────────────────────────┤
│                                                 │
│  Layer 1 (L1 Auth)                             │
│  ┌──────────────────────────────────────────┐  │
│  │  用途: 身份验证 + 凭证生成                │  │
│  │  密钥: 私钥 (Private Key)                 │  │
│  │  签名: EIP-712                            │  │
│  │  操作:                                     │  │
│  │   - 创建 API Key                          │  │
│  │   - 衍生 API Key                          │  │
│  │   - 签署订单                              │  │
│  └──────────────────────────────────────────┘  │
│                      ↓                          │
│              生成 API 凭证                      │
│                      ↓                          │
│  Layer 2 (L2 Auth)                             │
│  ┌──────────────────────────────────────────┐  │
│  │  用途: API 请求认证                        │  │
│  │  密钥: API Key + Secret + Passphrase     │  │
│  │  签名: HMAC-SHA256                        │  │
│  │  操作:                                     │  │
│  │   - 提交订单                              │  │
│  │   - 取消订单                              │  │
│  │   - 查询余额                              │  │
│  │   - 查询交易历史                          │  │
│  └──────────────────────────────────────────┘  │
│                                                 │
└─────────────────────────────────────────────────┘
```

### 为什么需要两层？

**安全性考虑**:
- **L1 (私钥)**: 用途单一、风险可控、非托管
- **L2 (API 凭证)**: 可撤销、权限隔离、便于管理

**类比理解**:
- L1 认证 = 身份证（证明身份，用于重要场合）
- L2 认证 = 银行卡密码（日常操作，可以更改）

### 认证层级

```
Public Methods (无需认证)
    ↓
L1 Methods (需要 PrivateKey)
    ↓
L2 Methods (需要 API 凭证)
```

---

## 2. PrivateKey 的作用

### 概述

**PrivateKey（私钥）** 是认证体系的基础，用于 L1 层认证和订单签名。

### 核心作用

| # | 功能 | 代码示例 | 是否需要网络 | 使用频率 |
|---|------|---------|------------|---------|
| 1 | 创建 L1 签名器 | `auth.NewL1Signer(privateKey, chainID)` | ❌ 否 | 一次 |
| 2 | 签名普通消息 | `l1Signer.SignMessage(message)` | ❌ 否 | 按需 |
| 3 | 签名 EIP-712 数据 | `l1Signer.SignTypedData(typedData)` | ❌ 否 | 按需 |
| 4 | 签名 CLOB 认证 | `l1Signer.SignClobAuth(timestamp, nonce)` | ❌ 否 | 创建凭证时 |
| 5 | 创建 API 凭证 | `l1Signer.CreateAPICredentials(ctx, endpoint)` | ✅ 是 | 一次 |
| 6 | 衍生 API 凭证 | `l1Signer.DeriveAPICredentials(ctx, endpoint, nonce)` | ✅ 是 | 按需 |
| 7 | 签名订单 | `l1Signer.SignOrder(order, exchangeAddress)` | ❌ 否 | 每次下单 |

### 关键结论

- ✅ PrivateKey 是起点，用于 L1 认证和订单签名
- ❌ PrivateKey **不能直接**用于 L2 API 请求认证
- ✅ 必须先用 PrivateKey 获取 API 凭证（需要网络请求）

### 安全提示

⚠️ **重要**: 
- 永远不要将私钥提交到版本控制系统
- 使用环境变量或密钥管理系统存储私钥
- Polymarket 永远不会要求你提供私钥

---

## 3. API 凭证的作用

### 概述

**API 凭证** 是 L2 认证的核心，用于日常 API 请求认证。

### 凭证组成

```go
type Credentials struct {
    APIKey     string // API Key
    Secret     string // Secret (Base64 编码)
    Passphrase string // Passphrase
}
```

### 核心作用

| 功能 | 说明 | 使用场景 |
|------|------|---------|
| L2 认证 | 所有 L2 API 请求必需（HMAC-SHA256） | 日常交易操作 |
| 订单管理 | 创建、取消、查询订单 | 交易策略执行 |
| 账户查询 | 余额、交易历史、通知 | 账户管理 |
| 凭证管理 | 查询、删除 API 凭证 | 安全维护 |

### 签名算法

```go
// HMAC-SHA256 签名
message = method + path + timestamp + body
signature = Base64(HMAC-SHA256(secret, message))
```

### 获取方式

1. **通过 PrivateKey 创建**（推荐首次使用）
2. **通过 PrivateKey 衍生**（推荐已有 nonce）
3. **使用已有凭证**（推荐日常使用）

### 凭证安全

⚠️ **重要**:
- API 凭证可以随时撤销和重新创建
- 丢失凭证可以通过 nonce 重新衍生
- 建议定期轮换凭证（每月一次）

---

## 4. L1 认证详解

### 认证原理

**核心**: 使用**私钥**签署 **EIP-712 类型数据**

```
Private Key → EIP-712 Typed Data → Signature → L1 Auth Headers
```

### EIP-712 签名过程

```go
// 1. 定义类型结构
Types: {
    "ClobAuth": [
        { name: "address",   type: "address" },
        { name: "timestamp", type: "string" },
        { name: "nonce",     type: "uint256" },
        { name: "message",   type: "string" }
    ]
}

// 2. 定义域（防止跨链攻击）
Domain: {
    name:    "ClobAuthDomain",
    version: "1",
    chainId: 137  // Polygon 主网
}

// 3. 计算 hash
domainSeparator = keccak256(encode(Domain))
messageHash     = keccak256(encode(Message))
finalHash       = keccak256("\x19\x01" + domainSeparator + messageHash)

// 4. 签名
signature = sign(finalHash, privateKey)
```

### L1 请求头格式

```http
POLY_ADDRESS:   0x742d35cc6634c0532925a3b844bc9e7595f0beb
POLY_SIGNATURE: 0x7d8f7e5d4c3b2a1f0e9d8c7b6a5f4e3d2c1b0a9f8e7d6c5b4a3f2e1d0c9b8a7f...
POLY_TIMESTAMP: 1704672000
POLY_NONCE:     0
```

### EIP-712 优势

- ✅ **可读性**: 钱包显示结构化数据
- ✅ **安全性**: Domain 防止跨链/跨合约重放攻击
- ✅ **标准化**: 以太坊生态统一标准

---

## 5. L2 认证详解

### 认证原理

**核心**: 使用 **API 凭证** 签署 **HMAC-SHA256**

```
API Credentials → Construct Message → HMAC-SHA256 → L2 Auth Headers
```

### HMAC-SHA256 签名步骤

```go
// 1. 准备消息
method    = "POST"
path      = "/orders"
timestamp = "1704672000000"  // 毫秒级时间戳
body      = `{"tokenId":"123","side":"BUY",...}`

message = method + path + timestamp + body

// 2. 解码 Base64 secret
secretBytes = Base64Decode(secret)

// 3. 计算 HMAC-SHA256
mac = HMAC-SHA256(secretBytes, message)

// 4. Base64 编码结果
signature = Base64Encode(mac)
```

### L2 请求头格式

```http
POLY_ADDRESS:    0x742d35cc6634c0532925a3b844bc9e7595f0beb
POLY_API_KEY:    pk_f8a3c9d2-e1b4-4d5e-9f8a-3c9d2e1b4d5e
POLY_PASSPHRASE: MySecurePassphrase123
POLY_TIMESTAMP:  1704672000000
POLY_SIGNATURE:  dGVzdHNpZ25hdHVyZTEyMzQ1Ng==
```

---

## 6. L1 Methods

### 概述

**L1 Methods** 需要钱包签名器（PrivateKey），但**不需要**用户 API 凭证。主要用于初始设置和订单签名。

**参考文档**: [Polymarket CLOB L1 Methods](https://docs.polymarket.com/developers/CLOB/clients/methods-l1)

### 客户端初始化

```go
l1Signer, err := auth.NewL1Signer(privateKey, 137)
```

### 6.1 API Key 管理

#### `createApiKey()`

**签名**: `CreateAPICredentials(ctx, clobEndpoint) (*Credentials, error)`

**作用**: 创建新的 API Key（L2 凭证）
- 每个钱包只能有一个活跃的 API Key
- 创建新 Key 会**使旧的失效**

#### `deriveApiKey()`

**签名**: `DeriveAPICredentials(ctx, clobEndpoint, nonce) (*Credentials, error)`

**作用**: 使用特定 nonce 衍生现有的 API Key
- **确定性**: 相同 nonce → 相同凭证
- 适合多环境管理（生产/测试/开发）

#### `createOrDeriveApiKey()`

**签名**: `CreateOrDeriveAPIKeys(ctx) (*Credentials, error)`

**作用**: 便利方法，先尝试衍生（默认 nonce=0），失败则创建新的
- **推荐用于初始设置**

### 6.2 订单签名

#### `createOrder()`

**签名**: `SignOrder(order *OrderPayload, exchangeAddress) (string, error)`

**作用**: 创建并签名限价订单（本地，不上传到 CLOB）
- 用于提前签名订单或实现自定义订单提交逻辑
- 需要通过 L2 方法 `postOrder()` 提交

**参数**:
```go
type OrderPayload struct {
    Salt        string // 256位随机数
    Maker       string // 订单创建者地址
    Signer      string // 签名者地址
    Taker       string // 接收者地址（通常为零地址）
    TokenID     string // ERC1155 token ID
    MakerAmount string // 创建者支付金额
    TakerAmount string // 接收者支付金额
    Expiration  string // 过期时间（Unix timestamp）
    Nonce       string // 链上 nonce
    FeeRateBps  string // 费率（基点）
    Side        int    // 0=BUY, 1=SELL
    SignatureType int  // 签名类型
}
```

#### `createMarketOrder()`

**签名**: 类似 `createOrder()`，但用于市价单

**作用**: 创建并签名市价订单（本地，不上传到 CLOB）

### L1 Methods 总结

| 方法 | 作用 | 是否需要网络 | 使用场景 |
|------|------|------------|---------|
| `createApiKey()` | 创建新的 API 凭证 | ✅ 是 | 首次设置 |
| `deriveApiKey()` | 衍生确定性 API 凭证 | ✅ 是 | 多环境管理 |
| `createOrDeriveApiKey()` | 创建或衍生 API 凭证 | ✅ 是 | 推荐初始设置 |
| `createOrder()` | 签名限价订单 | ❌ 否 | 提前签名订单 |
| `createMarketOrder()` | 签名市价订单 | ❌ 否 | 提前签名市价单 |

---

## 7. L2 Methods

### 概述

**L2 Methods** 需要用户 API 凭证（L2 认证头），用于执行交易和管理用户头寸。

**参考文档**: [Polymarket CLOB L2 Methods](https://docs.polymarket.com/developers/CLOB/clients/methods-l2)

### 客户端初始化

```go
l2Signer := auth.NewL2Signer(address, creds)
```

### 7.1 订单创建和管理

| 方法 | 作用 |
|------|------|
| `createAndPostOrder()` | 创建、签名并发布限价订单（一步完成） |
| `createAndPostMarketOrder()` | 创建、签名并发布市价订单（一步完成） |
| `postOrder()` | 发布已签名的订单到 CLOB |
| `postOrders()` | 批量发布已签名的订单 |
| `cancelOrder()` | 取消特定订单 |
| `cancelOrders()` | 批量取消订单 |
| `cancelAll()` | 取消所有未完成订单 |
| `cancelMarketOrders()` | 取消所有市价订单 |

### 7.2 订单和交易查询

| 方法 | 作用 |
|------|------|
| `getOrder()` | 获取特定订单的详细信息 |
| `getOpenOrders()` | 获取所有未完成的订单 |
| `getTrades()` | 获取交易记录 |
| `getTradesPaginated()` | 分页获取交易记录 |

### 7.3 余额和授权

| 方法 | 作用 |
|------|------|
| `getBalanceAllowance()` | 获取账户余额和授权信息 |
| `updateBalanceAllowance()` | 更新缓存的余额和授权信息 |

### 7.4 API Key 管理（L2）

| 方法 | 作用 |
|------|------|
| `getApiKeys()` | 获取账户关联的所有 API Key |
| `deleteApiKey()` | 删除（撤销）当前认证的 API Key |

### 7.5 通知

| 方法 | 作用 |
|------|------|
| `getNotifications()` | 获取 L2 认证用户的所有事件通知 |
| `dropNotifications()` | 标记通知为已读/已忽略 |

**通知类型**:
- Order Cancellation (1): 用户的订单被取消
- Order Fill (2): 用户的订单被成交
- Market Resolved (4): 市场已结算

---

## 8. Public Methods

### 概述

**Public Methods** 无需签名器或用户凭证，主要用于读取市场数据、价格和订单簿。

**参考文档**: [Polymarket CLOB Public Methods](https://docs.polymarket.com/developers/CLOB/clients/methods-public)

### 客户端初始化

```go
client := polymarket.NewPublicSDK(config)
```

### 方法列表

| 类别 | 方法 | 作用 |
|------|------|------|
| **健康检查** | `getOk()` | 检查 CLOB 服务是否正常运行 |
| **市场信息** | `getMarket()` | 获取特定市场的详细信息 |
| | `getMarkets()` | 获取所有市场的列表 |
| **订单簿** | `getOrderBook()` | 获取特定市场的订单簿 |
| **价格** | `getPrice()` | 获取特定市场的当前价格 |
| | `getLastTradePrice()` | 获取特定市场的最新交易价格 |
| **市场配置** | `getTickSize()` | 获取市场的 tick size |
| | `getFeeRate()` | 获取市场的费率 |

---

## 9. 使用示例

### 9.1 初始设置流程

```go
// 步骤 1: 使用 PrivateKey 创建 L1 签名器
privateKey := os.Getenv("POLY_PRIVATE_KEY")
l1Signer, err := auth.NewL1Signer(privateKey, 137)

// 步骤 2: 创建或衍生 API 凭证
manager := auth.NewCredentialsManager(l1Signer, "https://clob.polymarket.com")
creds, err := manager.CreateOrDeriveAPIKeys(ctx)

// 步骤 3: 保存 API 凭证（用于后续使用）
// 保存到环境变量或安全存储

// 步骤 4: 创建 L2 签名器
l2Signer := auth.NewL2Signer(l1Signer.GetAddress(), creds)
```

### 9.2 日常交易流程

```go
// 步骤 1: 使用保存的 API 凭证创建 L2 签名器
creds := &auth.Credentials{
    APIKey:     os.Getenv("POLY_API_KEY"),
    Secret:     os.Getenv("POLY_SECRET"),
    Passphrase: os.Getenv("POLY_PASSPHRASE"),
}
l2Signer := auth.NewL2Signer(address, creds)

// 步骤 2: 查询市场数据（Public Methods）
orderBook, _ := client.GetOrderBook(tokenID)
price, _ := client.GetPrice(tokenID)

// 步骤 3: 签名订单（L1，使用 PrivateKey）
order := &auth.OrderPayload{
    Salt:        "123456789",
    Maker:       l1Signer.GetAddress(),
    Signer:      l1Signer.GetAddress(),
    Taker:       "0x0000000000000000000000000000000000000000",
    TokenID:     "78910111213",
    MakerAmount: "100000000", // 100 USDC (6 decimals)
    TakerAmount: "50000000",  // 0.5 price
    Expiration:  "0",
    Nonce:       "1",
    FeeRateBps:  "0",
    Side:        0,           // BUY
    SignatureType: 0,         // EOA
}

exchangeAddress := "0x4bFb41d5B3570DeFd03C39a9A4D8De6b8982e"
signature, _ := l1Signer.SignOrder(order, exchangeAddress)

// 步骤 4: 提交订单（L2，使用 API 凭证）
signedOrder := &SignedOrder{
    ...order,
    Signature: signature,
}
order, _ := client.PostOrder(signedOrder) // 使用 L2 认证
```

### 9.3 认证流程对比

| 操作 | 需要 | 方法类型 | 示例 |
|------|------|---------|------|
| 创建 API 凭证 | PrivateKey | L1 | `createApiKey()` |
| 签名订单 | PrivateKey | L1 | `createOrder()` |
| 提交订单 | API 凭证 | L2 | `postOrder()` |
| 查询订单 | API 凭证 | L2 | `getOrder()` |
| 查询市场 | 无 | Public | `getMarket()` |
| 查询订单簿 | 无 | Public | `getOrderBook()` |

---

## 10. 安全最佳实践

### 10.1 私钥管理

**❌ 错误做法**:
```go
// 硬编码私钥
privateKey := "0xabcdef123456..."
```

**✅ 正确做法**:
```go
// 从环境变量读取
privateKey := os.Getenv("PRIVATE_KEY")
if privateKey == "" {
    log.Fatal("PRIVATE_KEY not set")
}

// 或使用密钥管理系统
privateKey, err := kms.GetSecret("polymarket/private_key")
```

### 10.2 API 凭证管理

**❌ 错误做法**:
```go
// 凭证硬编码
creds := &auth.Credentials{
    APIKey:     "pk_abc123...",
    Secret:     "secret123",
    Passphrase: "pass123",
}
```

**✅ 正确做法**:
```go
// 从安全存储加载
creds, err := loadCredentialsFromVault()

// 或使用衍生（确定性）
creds, err := l1Signer.DeriveAPICredentials(ctx, endpoint, nonce)

// 定期轮换凭证
go func() {
    ticker := time.NewTicker(30 * 24 * time.Hour) // 每月
    for range ticker.C {
        newCreds, _ := l1Signer.CreateAPICredentials(ctx, endpoint)
        l2Signer.UpdateCredentials(newCreds)
    }
}()
```

### 10.3 时间戳验证

**防止重放攻击**:
```go
func isTimestampValid(timestamp string) bool {
    ts, _ := strconv.ParseInt(timestamp, 10, 64)
    now := time.Now().Unix()
    // 允许前后 5 分钟误差
    return abs(now - ts) <= 300
}
```

### 10.4 Nonce 管理

```go
// 每次创建 API Key 使用唯一 nonce
var nonceCounter int64 = 0

func getNextNonce() int64 {
    return atomic.AddInt64(&nonceCounter, 1)
}

// 或使用时间戳作为 nonce
nonce := time.Now().Unix()
```

---

## 总结

### 核心要点

1. **双层认证架构**
   - L1: 私钥 + EIP-712 → 创建凭证 + 签名订单
   - L2: API Key + HMAC → 认证请求

2. **PrivateKey 的作用**
   - 创建 L1 签名器
   - 创建/衍生 API 凭证
   - 签名订单

3. **API 凭证的作用**
   - L2 API 请求认证
   - 订单管理和账户查询

4. **方法分类**
   - **L1 Methods**: 需要 PrivateKey，用于初始设置
   - **L2 Methods**: 需要 API 凭证，用于日常交易
   - **Public Methods**: 无需认证，用于查询市场数据

### 完整认证流程

```
1. 初始化: privateKey → L1Signer
2. 创建凭证: L1Signer.CreateAPICredentials() → { apiKey, secret, passphrase }
3. 初始化 L2: Credentials → L2Signer
4. 日常使用: L2Signer.GetAuthHeaders() → POLY_* headers → Send HTTP request
5. 订单签名: L1Signer.SignOrder() → Order signature → Submit with L2 headers
```

### 最佳实践

1. **首次使用**: 使用 PrivateKey 创建 API 凭证，保存凭证
2. **日常使用**: 使用保存的 API 凭证进行 L2 操作
3. **订单签名**: 使用 PrivateKey 签名订单（L1）
4. **订单提交**: 使用 API 凭证提交订单（L2）
5. **市场查询**: 使用 Public Methods（无需认证）

---

**文档版本**: v1.0  
**最后更新**: 2026-01-08  
**维护者**: Claude Code
