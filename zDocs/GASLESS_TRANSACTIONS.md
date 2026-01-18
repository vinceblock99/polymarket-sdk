# Polymarket Gasless 交易指南

本文档整理了 Polymarket SDK 中的 Gasless（无 Gas）交易模式。Gasless 交易允许用户在无需持有 POL（Matic）代币的情况下进行操作。

## 1. 核心原理

Gasless 的本质是：**用户签名，Relayer 跑腿，Proxy Wallet 执行**。

1.  **用户 (EOA)**: 签署一个 EIP-712 消息，内容是“我授权 Proxy Wallet 执行操作 X”。
2.  **Relayer (Builder)**: 接收签名，验证 Builder API Key，然后将交易发送到区块链并**支付 Gas**。
3.  **Proxy Wallet**: 接收链上交易，验证用户的签名无误后，执行操作 X (如 Split/Merge)。

> **关键更新**: SDK 使用独立的 `BuilderSigner` (`auth/builder_signer.go`) 来生成符合 Relayer 要求的签名头 (`POLY_BUILDER_*`)，确保鉴权通过。

## 1.1 ProxyWallet / SafeWallet / NegRisk（简要）

- **ProxyWallet vs SafeWallet**：是**钱包类型**，由 `signature_type` 决定（1=Proxy，2=Safe），影响签名与执行路径。
- **NegRisk**：是**市场类型**，决定是否走 `NegRiskAdapter` 合约；与钱包类型无关。
- **结论**：钱包类型与 NegRisk 是两个独立维度，可组合使用。

## 2. Token 操作 (Split/Merge/Redeem)

这部分操作直接改变链上状态（铸造/销毁 Token），因此必须走 Relayer 通道才能免 Gas。

> **代码路径**: `@polymarket-sdk/polygon/`

### 核心功能

*   **Split (铸造)**: Proxy Wallet 将持有的 USDC 拆分为条件代币 (YES + NO)。
*   **Merge (销毁)**: Proxy Wallet 将持有的条件代币合并回 USDC。
*   **Redeem (赎回)**: 市场结算后，Proxy Wallet 将获胜代币兑换回 USDC。

### SDK 方法

SDK 封装了与 Relayer 交互的复杂性。你只需要配置 **Builder API Key**。

| 操作 | 普通市场方法 | NegRisk 市场方法 |
| :--- | :--- | :--- |
| **Split** | `SplitPositionGasless` | `SplitPositionGaslessNegRisk` |
| **Merge** | `MergePositionGaslessWithTokens` | `MergePositionGaslessWithTokensNegRisk` |
| **Redeem** | `RedeemPositionGasless` | `RedeemPositionGaslessNegRisk` |

### 快速开始

#### 初始化

```go
config := polygon.DefaultConfig()
// 必须配置 Builder Credentials
config.BuilderAPIKey = "..." 
config.BuilderSecret = "..."
// ...

// 创建客户端 (自动使用 BuilderSigner)
client, _ := polygon.NewRelayerClient(privateKey, config)
```

#### 调用示例

```go
// 1. Split (USDC -> Tokens)
resp, err := client.SplitPositionGasless(conditionID, amount)

// 2. Merge (Tokens -> USDC)
// 需指定 Token ID
resp, err := client.MergePositionGaslessWithTokens(conditionID, amount, yesID, noID)

// 3. Redeem (Winning Tokens -> USDC)
// 自动赎回 YES 和 NO
resp, err := client.RedeemPositionGasless(conditionID)
```

## 3. 订单操作 (Order)

订单操作（下单/撤单）主要发生在链下撮合引擎 (CLOB)。

*   **挂单/撤单**: 纯链下签名消息，**天然无 Gas**。
*   **成交**: 撮合后由交易所合约执行结算，Gas 费由交易所或对手方承担。

因此，`sdk.Trading` 模块的操作不需要 Builder Key，只需要 Trading API Key。

## 4. 总结

*   **Proxy Wallet** 是你的资产金库。
*   **Builder/Relayer** 是帮你付 Gas 开启金库大门的钥匙（使用 `BuilderSigner`）。
*   **Gasless SDK** 帮你把这把钥匙用起来。
