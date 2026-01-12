# Polymarket Gasless 交易指南

## 目录

1. [核心概念](#核心概念)
2. [Gasless 操作分类](#gasless-操作分类)
3. [架构组件](#架构组件)
4. [使用方法](#使用方法)
5. [常见问题](#常见问题)

---

## 核心概念

### 什么是 Gasless？

**Gasless = 用户无需支付 Gas 费的操作**

在 Polymarket，有两类 Gasless 操作：

| 类型 | 操作 | 实现方式 | Gas 支付方 |
|------|------|---------|----------|
| **链下操作** | 下单、改单、撤单 | CLOB API | 无需 Gas ✅ |
| **链上操作** | Split/Merge/Redeem、订单成交 | Relayer 代付 | Polymarket ✅ |

**关键优势**：
- ✅ 无需持有 POL（Polygon 原生代币）
- ✅ 只需 USDC 即可开始交易
- ✅ 每笔链上操作节省 $0.01-$0.05

---

## Gasless 操作分类

### 1. 订单操作（链下 API）

这些操作通过 CLOB API 执行，**本身就不需要 Gas**：

| 操作 | 方法 | 需要 Gas？ | 说明 |
|------|------|-----------|------|
| **下单** | `PostOrder()` | ❌ 否 | 链下订单簿操作 |
| **撤单** | `Cancel()` | ❌ 否 | 删除订单簿中的订单 |
| **批量撤单** | `CancelAll()` | ❌ 否 | 批量删除订单 |
| **查询订单** | `GetOrders()` | ❌ 否 | 只读操作 |
| **查询余额** | `GetBalance()` | ❌ 否 | 只读操作 |

**使用示例**：
```go
// 下单 - 无需 Gas
order, _ := client.CreateOrder(orderArgs, nil)
result, _ := client.PostOrder(order, OrderTypeGTC)
// ✅ 完全免费，无需等待区块确认

// 撤单 - 无需 Gas
client.Cancel(orderID)
// ✅ 立即生效，无需 Gas
```

**工作流程**：
```
用户 → CLOB API → 订单簿更新
         (HTTP)     (内存操作)

Gas 费: $0 ✅
延迟: <100ms
```

### 2. 订单成交（链上自动执行）

当订单匹配成功时，**Relayer 自动提交链上交易并支付 Gas**：

**流程**：
```
1. CLOB 匹配订单（链下）
   Taker: 买 5 YES @ $0.60
   Maker: 卖 5 YES @ $0.60
   ✅ 匹配成功

2. Relayer 批量打包（自动）
   - 收集多个匹配的订单
   - 构建批量交易
   - 用自己的 POL 支付 Gas

3. 链上执行（自动）
   POST to https://relayer-v2.polymarket.com/submit
   Gas: ~543,630 gas × 1,970 Gwei ≈ $0.14
   支付方: Polymarket Relayer

4. 用户收益（无感知）
   - 条件代币余额更新
   - USDC 余额更新
   - Gas 费: $0 ✅
```

**用户视角**：
```go
// 1. 下单
client.PostOrder(order, OrderTypeGTC)

// 2. 等待成交...（自动）

// 3. 查看余额更新
balance, _ := client.GetTokenBalance(tokenID)
// ✅ 订单已成交，Gas 由 Relayer 支付
```

### 3. Token 操作（链上 Gasless）

需要主动调用 Gasless 方法的链上操作：

| 操作 | 标准方法 | Gasless 方法 | 用途 |
|------|---------|-------------|------|
| **Split** | `SplitPosition()` | `SplitPositionGasless()` | USDC → YES + NO |
| **Merge** | `MergePosition()` | `MergePositionGasless()` | YES + NO → USDC |
| **Redeem** | `RedeemPosition()` | （未来支持） | 赢家代币 → USDC |

**使用示例**：
```go
// Split - Gasless 模式
receipt, _ := sdk.Polygon.SplitPositionGasless(conditionID, amount)

// 工作流程：
// 1. 获取 Nonce from Relayer
// 2. 构建并签名交易
// 3. 提交到 Relayer
// 4. Relayer 代付 Gas 并执行
// 5. 返回交易回执

fmt.Printf("✅ Split 成功！Gas: $0\n")
```

**标准模式对比**：
```go
// Split - 标准模式（需要 POL）
receipt, _ := sdk.Polygon.SplitPosition(conditionID, amount)
// ❌ 需要钱包有 POL 支付 Gas (~$0.02)
```

---

## 架构组件

### 核心组件

```
┌─────────────────────────────────────────────────────────┐
│                  Polymarket 架构                         │
├─────────────────────────────────────────────────────────┤
│                                                          │
│  链下层 (Gasless by Design)                              │
│  ┌────────────────────────────────────────────┐        │
│  │  CLOB API                                  │        │
│  │  - 订单簿管理                                │        │
│  │  - 订单匹配                                  │        │
│  │  - 余额查询                                  │        │
│  └────────────────────────────────────────────┘        │
│                      ↓                                   │
│  链上层 (Relayer 代付 Gas)                               │
│  ┌────────────────────────────────────────────┐        │
│  │  Relayer (relayer-v2.polymarket.com)      │        │
│  │  - 接收 Gasless 请求                        │        │
│  │  - 验证签名                                  │        │
│  │  - 支付 Gas                                 │        │
│  │  - 提交链上交易                              │        │
│  └────────────────────────────────────────────┘        │
│                      ↓                                   │
│  ┌────────────────────────────────────────────┐        │
│  │  Polygon Blockchain                        │        │
│  │  - CTF Exchange 合约                        │        │
│  │  - 条件代币合约                              │        │
│  │  - USDC 合约                                │        │
│  └────────────────────────────────────────────┘        │
│                                                          │
└─────────────────────────────────────────────────────────┘
```

### 1. CLOB API（订单簿）

**端点**: `https://clob.polymarket.com`

**功能**:
- 订单管理（创建、取消、查询）
- 链下订单匹配
- 余额查询

**特点**:
- ✅ 完全免费（HTTP API）
- ✅ 低延迟（<100ms）
- ✅ 无需钱包连接

### 2. Relayer（中继器）

**端点**: `https://relayer-v2.polymarket.com`

**功能**:
```
GET  /nonce?address=<address>&type=<PROXY|SAFE>  # 获取 nonce
POST /submit                                       # 提交 Gasless 交易
```

**职责**:
- 接收用户签名的交易
- 验证签名有效性
- 用自己的 POL 支付 Gas
- 提交到区块链

**支持的操作**:
- ✅ Split/Merge Token
- ✅ 批量订单成交
- ✅ Redeem（未来）

### 3. Builder 签名服务器

**端点**: `https://builder-signing-server.vercel.app/sign`

**作用**: 为 Relayer 请求生成认证 Headers

**使用场景**:
- 没有自己的 Builder 凭证
- 快速开发和测试
- 个人开发者

---

## 使用方法

### 场景 1: 订单操作（默认 Gasless）

```go
package main

import "github.com/polymarket/go-sdk"

func main() {
    // 创建 SDK
    sdk, _ := polymarket.NewSDK(nil, privateKey)

    // ✅ 场景 1: 下单（链下 API，无需 Gas）
    orderArgs := &polymarket.OrderArgs{
        TokenID:    "123456789",
        Side:       polymarket.BUY,
        Price:      0.60,
        Size:       5.0,
        Expiration: 0,
        Nonce:      1,
    }

    order, _ := sdk.CLOB.CreateOrder(orderArgs, nil)
    result, _ := sdk.CLOB.PostOrder(order, polymarket.OrderTypeGTC)

    // ✅ Gas 费: $0（链下操作）
    // ⏱️ 延迟: <100ms

    // ✅ 场景 2: 撤单（链下 API，无需 Gas）
    sdk.CLOB.Cancel(result.OrderID)

    // ✅ Gas 费: $0（链下操作）
    // ⏱️ 延迟: <100ms

    // ✅ 场景 3: 订单成交（Relayer 自动代付 Gas）
    // 当订单匹配时，Relayer 自动执行链上交易
    // 用户无感知，Gas 由 Polymarket 支付
}
```

### 场景 2: Token 操作（主动调用 Gasless）

```go
func tokenOperations() {
    sdk, _ := polymarket.NewSDK(nil, privateKey)

    conditionID := common.HexToHash("0x...")
    amount := big.NewInt(1000000) // 1.0 USDC

    // ✅ Split: USDC → YES + NO（Gasless）
    receipt, _ := sdk.Polygon.SplitPositionGasless(conditionID, amount)
    // Gas 费: $0（Relayer 代付 ~$0.02）
    // 延迟: ~3-5 秒（等待区块确认）

    // ✅ Merge: YES + NO → USDC（Gasless）
    receipt, _ = sdk.Polygon.MergePositionGasless(conditionID, amount)
    // Gas 费: $0（Relayer 代付 ~$0.015）

    fmt.Printf("✅ 操作成功！交易: %s\n", receipt.TxHash.Hex())
}
```

### 场景 3: 完整交易流程

```go
func fullTradingFlow() {
    sdk, _ := polymarket.NewSDK(nil, privateKey)

    // 步骤 1: Split USDC（Gasless）
    conditionID := common.HexToHash("0x...")
    sdk.Polygon.SplitPositionGasless(conditionID, big.NewInt(10_000000))
    // ✅ 获得 10 YES + 10 NO，Gas: $0

    // 步骤 2: 卖出 YES（链下 API）
    order := createSellOrder(yesTokenID, 5.0, 0.70)
    sdk.CLOB.PostOrder(order, polymarket.OrderTypeGTC)
    // ✅ 挂单成功，Gas: $0

    // 步骤 3: 等待成交（Relayer 自动执行）
    // 当有买家匹配时，Relayer 自动提交链上交易
    // Gas: $0（Polymarket 支付）

    // 步骤 4: 市场结算后赎回（未来支持 Gasless）
    // sdk.Polygon.RedeemPositionGasless(conditionID, amounts)
}
```

---

## 常见问题

### Q1: 哪些操作不需要 Gas？

**A**: 分为两类：

**完全不需要 Gas（链下操作）**:
- ✅ 下单（PostOrder）
- ✅ 撤单（Cancel/CancelAll）
- ✅ 查询订单（GetOrders）
- ✅ 查询余额（GetBalance）
- ✅ 查询市场（GetMarkets）

**Gasless（Relayer 代付）**:
- ✅ Token Split/Merge
- ✅ 订单成交执行
- 🔜 Token Redeem（规划中）

### Q2: 订单成交时需要我支付 Gas 吗？

**A**: 不需要！完全由 Relayer 自动处理。

```
你的体验：
1. 下单 → 立即返回（链下）
2. 等待成交...
3. 余额更新 ✅

Relayer 在后台做的事：
1. 监控订单匹配
2. 批量打包成交订单
3. 用自己的 POL 支付 Gas
4. 提交链上交易
5. 更新用户余额

你的 Gas 费: $0 ✅
```

### Q3: 为什么 Split/Merge 需要主动调用 Gasless 方法？

**A**: 因为这些是用户主动发起的链上操作，不同于订单成交（由系统触发）。

```go
// 订单成交（系统自动触发）
PostOrder(order) → 等待匹配 → Relayer 自动执行
                                    ↓
                              Gas 由系统支付 ✅

// Split/Merge（用户主动触发）
SplitPositionGasless(conditionID, amount)
    ↓
构建签名 → 提交 Relayer → Relayer 代付 Gas ✅
```

### Q4: Gasless 有使用限制吗？

**A**: 有以下限制：

**钱包类型限制**:
- ✅ PolyProxy 钱包（signature_type=1）- 支持
- ✅ Safe 钱包（signature_type=2）- 支持
- ❌ EOA 钱包（signature_type=0）- 不支持

**配额限制**:
- 使用公共签名服务器：可能有每日配额
- 成为 Builder：更高配额
- 超出配额：降级到标准模式（自己支付 Gas）

**降级策略**:
```go
// 尝试 Gasless
receipt, err := sdk.Polygon.SplitPositionGasless(conditionID, amount)
if err != nil {
    // 降级到标准模式（需要 POL）
    receipt, err = sdk.Polygon.SplitPosition(conditionID, amount)
}
```

### Q5: 如何申请成为 Builder？

**A**:
1. 访问 `https://polymarket.com/settings?tab=builder`
2. 设置 Builder Profile（名称、头像）
3. 点击 "Create New" 生成 API Keys
4. 保存凭证：`apiKey`, `secret`, `passphrase`

**Builder 权益**:
- 更高的 Gasless 配额
- 订单归属追踪
- 费用分成
- Builder 排行榜

### Q6: 订单操作和 Token 操作的 Gas 费对比？

| 操作类型 | 标准模式 | Gasless 模式 | 说明 |
|---------|---------|-------------|------|
| **下单** | $0 | $0 | 链下操作，本就免费 |
| **撤单** | $0 | $0 | 链下操作，本就免费 |
| **订单成交** | $0* | $0 | *Relayer 支付 |
| **Split** | ~$0.02 POL | $0 | Relayer 代付 |
| **Merge** | ~$0.015 POL | $0 | Relayer 代付 |
| **Redeem** | ~$0.01 POL | 🔜 规划中 | - |

### Q7: 为什么订单成交时我没有签名？

**A**: 因为订单签名在**下单时**就完成了（EIP-712）。

```
下单时（你做的）：
├─ 1. 创建订单数据
├─ 2. EIP-712 签名
└─ 3. 提交到 CLOB
      ↓
订单簿等待匹配...
      ↓
成交时（Relayer 做的）：
├─ 1. 验证订单签名（你下单时的签名）
├─ 2. 支付 Gas
└─ 3. 链上执行

你只需要签名一次！✅
```

### Q8: 高频交易能节省多少成本？

**举例**（做市策略）:

```
场景: 每天执行 100 笔操作
├─ 下单/撤单: 80 笔（链下）→ Gas: $0
├─ Split/Merge: 20 笔（链上）→ Gas: $0（Gasless）
└─ 订单成交: 50 笔（Relayer 执行）→ Gas: $0

标准模式成本:
├─ 下单/撤单: $0（本就链下）
├─ Split/Merge: 20 × $0.018 = $0.36
└─ 总计: $0.36/天 × 30 = $10.8/月

Gasless 模式成本:
└─ 总计: $0 ✅

月节省: $10.8
年节省: $129.6
```

---

## 技术架构

### Gasless Token 操作流程

```
用户端                Relayer                  区块链
  │                      │                       │
  ├─ 1. 获取 Nonce ────→│                       │
  │   GET /nonce         │                       │
  │←───── 123 ───────────┤                       │
  │                      │                       │
  ├─ 2. 构建交易         │                       │
  │   encodeSplit()      │                       │
  │                      │                       │
  ├─ 3. 签名交易         │                       │
  │   eth_sign()         │                       │
  │                      │                       │
  ├─ 4. 获取 Headers ───→│                       │
  │   POST /sign         │                       │
  │←──── Headers ────────┤                       │
  │                      │                       │
  ├─ 5. 提交请求 ───────→│                       │
  │   POST /submit       │                       │
  │                      ├─ 6. 验证签名          │
  │                      ├─ 7. 支付 Gas          │
  │                      ├─ 8. 提交交易 ────────→│
  │                      │                       ├─ 执行
  │                      │←──── tx hash ─────────┤
  │←──── Response ───────┤                       │
  │                      │                       │
```

### 订单成交流程

```
用户端                CLOB                Relayer              区块链
  │                    │                    │                   │
  ├─ 1. 创建订单       │                    │                   │
  │   EIP-712 签名     │                    │                   │
  │                    │                    │                   │
  ├─ 2. 提交订单 ─────→│                    │                   │
  │   POST /order      │                    │                   │
  │←──── 订单 ID ──────┤                    │                   │
  │                    │                    │                   │
  │                    ├─ 3. 匹配订单       │                   │
  │                    │   （链下）          │                   │
  │                    │                    │                   │
  │                    ├─ 4. 批量打包 ─────→│                   │
  │                    │                    │                   │
  │                    │                    ├─ 5. 支付 Gas      │
  │                    │                    ├─ 6. 提交 ────────→│
  │                    │                    │                   ├─ 执行
  │                    │                    │←──── receipt ─────┤
  │                    │←──── 成功 ─────────┤                   │
  │←──── 余额更新 ──────┤                    │                   │
  │                    │                    │                   │

Gas 费: $0（用户视角）✅
实际 Gas: $0.14（Relayer 支付）
```

---

## 配置

### 正确的端点配置

| 组件 | URL | 用途 |
|------|-----|------|
| **CLOB** | `https://clob.polymarket.com` | 订单操作 API |
| **Relayer** | `https://relayer-v2.polymarket.com` | Token Gasless 操作 |
| **Sign Server** | `https://builder-signing-server.vercel.app/sign` | Builder Headers |

### SDK 配置

```go
// 默认配置（推荐）
sdk, _ := polymarket.NewSDK(nil, privateKey)
// ✅ 自动使用正确的端点
// ✅ 订单操作：链下 API（免费）
// ✅ Token 操作：Gasless（Relayer 代付）

// 自定义配置
config := &polymarket.Config{
    CLOBEndpoint:    "https://clob.polymarket.com",
    BuilderEndpoint: "https://relayer-v2.polymarket.com",
    UseGasless:      true, // 启用 Token Gasless
}
sdk, _ := polymarket.NewSDK(config, privateKey)
```

---

## 费用总结

### 完整的费用视图

| 操作 | Gas 费（用户） | 实际成本（系统） | 说明 |
|------|-------------|---------------|------|
| **下单** | $0 | $0 | 链下 HTTP API |
| **撤单** | $0 | $0 | 链下 HTTP API |
| **订单成交** | $0 | ~$0.14 | Relayer 支付 |
| **Split** | $0 | ~$0.02 | Relayer 支付 |
| **Merge** | $0 | ~$0.015 | Relayer 支付 |
| **查询** | $0 | $0 | 链下读取 |

### 为什么 Polymarket 愿意支付 Gas？

**商业模式**:
- 降低用户门槛 → 增加交易量
- 交易手续费收入 > Gas 成本
- 做市商提供流动性 → 平台抽成

**费用平衡**:
```
用户每笔交易的手续费: ~0.1-1%
Relayer 每笔交易的 Gas: ~$0.01-0.14
平台净收益: 正向 ✅
```

---

## 参考资源

- **Polymarket CLOB API**: https://docs.polymarket.com/developers/clob
- **Relayer API**: https://relayer-v2.polymarket.com
- **Builder Program**: https://polymarket.com/settings?tab=builder
- **Polygon Scan**: https://polygonscan.com

---

**更新日志**:
- 2026-01-12: 添加 Order 类操作说明，精简 Token 操作部分
- 2026-01-11: 初始版本
