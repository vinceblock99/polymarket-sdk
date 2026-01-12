# Polymarket Gasless 交易指南

本文档整理了 Polymarket SDK 中的 Gasless（无 Gas）交易模式。Gasless 交易允许用户在无需持有 POL（Matic）代币的情况下进行操作，主要分为两类：基于 Relayer 的 Token 操作和基于 CLOB 的订单操作。

## 1. Token 操作 (Split/Merge) - 基于 Relayer

这部分逻辑主要由 Relayer 代理执行，用户只需对交易内容进行签名，由 Relayer 代付 Gas 并提交上链。

> **代码路径**: `@polymarket-sdk/polygon/`
>
> 核心实现参考 `gasless.go`, `split.go`, `merge.go`。

### 核心功能

*   **Split (铸造)**: 将 USDC 拆分为条件代币 (Binary Outcome Tokens)。
*   **Merge (销毁)**: 将条件代币合并回 USDC。
*   **Redeem (赎回)**: 市场决算后赎回获胜代币（部分支持/规划中）。

### 实现逻辑简介

1.  **构建交易**: SDK 构造对应的合约调用数据（如 `splitPosition`）。
2.  **签名**: 用户使用 EOA 钱包或代理钱包对交易数据进行 EIP-712 或 eth_sign 签名。
3.  **Relayer 提交**: 签名后的 payload 发送给 Polymarket Relayer (`relayer-v2.polymarket.com`)。
4.  **链上执行**: Relayer 验证签名，垫付 Gas 将交易发送至 Polygon 区块链。

### SDK 方法对照

| 操作 | 普通方法 (需 Gas) | Gasless 方法 (无需 Gas) | 对应文件 |
| :--- | :--- | :--- | :--- |
| **Split** | `SplitPosition` | `SplitPositionGasless` | `polygon/split.go`, `polygon/gasless.go` |
| **Merge** | `MergePosition` | `MergePositionGasless` | `polygon/merge.go`, `polygon/gasless.go` |

**使用示例**:

```go
// 需配置 GaslessClient
client, _ := polygon.NewGaslessClient(privateKey, config)

// 执行 Split (无需 POL)
resp, err := client.SplitPositionGasless(conditionID, amount)
```

---

## 2. 订单操作 (Order) - 基于 CLOB

订单系统的设计天然是 Gasless 的。所有挂单、撤单操作均在链下撮合引擎 (CLOB) 完成，撮合成功后的链上结算也由交易所（或 Relayer）承担 Gas 费用。

> **代码路径**: `@polymarket-sdk/clob/`
>
> 核心实现参考 `orders.go`, `client.go`。

### 核心功能

*   **Create/Post Order**: 创建并提交订单。
*   **Cancel Order**: 取消订单。
*   **Cancel All**: 批量/全部取消。

### 实现逻辑简介

1.  **链下签名**: 用户对订单参数（价格、数量、TokenID 等）进行 EIP-712 签名。
2.  **API 提交**: 签名后的订单通过 HTTP 请求发送至 CLOB API。
3.  **撮合与结算**:
    *   **挂单/撤单**: 仅更新链下订单簿，**完全 0 Gas**。
    *   **成交**: 撮合成功后，系统自动将匹配结果提交上链，Gas 费由系统承担，用户无感。

### SDK 方法对照

SDK 中的 CLOB 方法均为 HTTP API 封装，不涉及链上交互，因此全部为 Gasless。

| 操作 | SDK 方法 | 说明 |
| :--- | :--- | :--- |
| **创建订单** | `CreateOrder` / `CreateOrders` | 创建签名并提交，支持单笔或批量 |
| **取消订单** | `CancelOrder` / `CancelOrders` | 取消指定订单 |
| **取消全部** | `CancelAllOrders` | 取消账户下所有活跃订单 |
| **按条件取消** | `CancelOrdersByMarket` / `CancelOrdersByAsset` | 根据市场或资产 ID 批量取消 |

**使用示例**:

```go
// 创建 CLOB 客户端
client := clob.NewClobClient(chainID, keyCredential, nil)

// 下单 (无需 Gas, 仅需 API Key 鉴权和 EIP-712 签名)
resp, err := client.CreateOrder(ctx, createOrderRequest)

// 撤单 (无需 Gas)
err := client.CancelOrder(ctx, orderID)
```

## 总结

在 Polymarket SDK 中，"Gasless" 体现在两个层面：

1.  **主动的 Gasless (Polygon 层)**: 针对 Token 的铸造和销毁，通过 `SplitPositionGasless` 等专用方法调用 Relayer。
2.  **天然的 Gasless (CLOB 层)**: 针对交易订单，所有 `clob` 包下的操作均为链下交互，天然无需 Gas。
