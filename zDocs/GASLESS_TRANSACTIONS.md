# Polymarket Gasless 交易指南

本文档整理了 Polymarket SDK 中的 Gasless（无 Gas）交易模式。Gasless 交易允许用户在无需持有 POL（Matic）代币的情况下进行操作。

## 1. 核心原理

Gasless 的本质是：**用户签名，Relayer 跑腿，Proxy Wallet 执行**。

1.  **用户 (EOA)**: 签署一个 EIP-712 消息，内容是“我授权 Proxy Wallet 执行操作 X”。
2.  **Relayer (Builder)**: 接收签名，验证 Builder API Key，然后将交易发送到区块链并**支付 Gas**。
3.  **Proxy Wallet**: 接收链上交易，验证用户的签名无误后，执行操作 X (如 Split/Merge)。

## 1.1 ProxyWallet / SafeWallet / NegRisk（简要）

- **ProxyWallet vs SafeWallet**：是**钱包类型**，由 `signature_type` 决定（1=Proxy，2=Safe），影响签名与执行路径。
- **NegRisk**：是**市场类型**，决定是否走 `NegRiskAdapter` 合约；与钱包类型无关。
- **结论**：钱包类型与 NegRisk 是两个独立维度，可组合使用。

## 2. Token 操作 (Split/Merge/Redeem)

这部分操作直接改变链上状态（铸造/销毁 Token），因此必须走 Relayer 通道才能免 Gas。

> **代码路径**: `@polymarket-sdk/polygon/`

### 核心功能

*   **Split (铸造)**: Proxy Wallet 将持有的 USDC 拆分为条件代币。
*   **Merge (销毁)**: Proxy Wallet 将持有的条件代币合并回 USDC。
*   **Redeem (赎回)**: 市场结算后，Proxy Wallet 将获胜代币兑换回 USDC。

### SDK 方法

SDK 封装了与 Relayer 交互的复杂性。你只需要配置 **Builder API Key**。

| 操作 | Gasless 方法 | 说明 |
| :--- | :--- | :--- |
| **Split** | `SplitPositionGasless` | 拆分 Proxy Wallet 里的 USDC |
| **Merge** | `MergePositionGaslessWithTokens` | 合并 Proxy Wallet 里的 Token |
| **Redeem** | `RedeemPositionGasless` | 赎回 Proxy Wallet 里的 Token |

**使用示例**:

```go
// 必须配置 Builder Credentials
config := polygon.DefaultConfig()
config.BuilderAPIKey = "..." 
// ...

client, _ := polygon.NewRelayerClient(privateKey, config)

// 执行 Split (无需 POL)
// 实际上是命令 Proxy Wallet 去执行 Split
resp, err := client.SplitPositionGasless(conditionID, amount)
```

## 3. 订单操作 (Order)

订单操作（下单/撤单）主要发生在链下撮合引擎 (CLOB)。

*   **挂单/撤单**: 纯链下签名消息，**天然无 Gas**。
*   **成交**: 当订单被撮合时，Polymarket 的交易所合约会执行结算。Gas 费由交易所或对手方承担（对于 Taker 或者是系统），用户无需支付。

因此，`sdk.Trading` 模块的所有操作默认就是“Gasless”的，不需要额外的 Relayer 配置（只需要 Trading API Key）。

## 4. 总结

*   **Proxy Wallet** 是你的资产金库。
*   **Builder/Relayer** 是帮你付 Gas 开启金库大门的钥匙。
*   **Gasless SDK** 帮你把这把钥匙用起来。
