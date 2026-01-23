# Polymarket Polygon 模块

Polygon 模块提供直接与 Polygon 链上 CTF Exchange 智能合约交互的功能，支持条件代币的 Split、Merge 和 Redeem 操作。

## 功能特性

### 核心功能

1. **Split Position** (分割头寸)
   - USDC → YES + NO 条件代币
   - 用于做市、套利策略
   - 1:1 分割比例

2. **Merge Position** (合并头寸)
   - YES + NO → USDC
   - 提前退出市场
   - 无需等待结算

3. **Redeem Position** (赎回头寸)
   - 获胜代币 → USDC
   - 市场结算后执行
   - 收取 0.8% 手续费

4. **余额查询**
   - POL (Polygon 原生代币)
   - USDC (ERC-20)
   - 条件代币 (ERC-1155)

### 交易模式与 Gasless ⭐

本模块核心优势是支持 **Gasless (免 Gas)** 交易。

- **原理**：用户签名 → Relayer 代付 Gas 上链 → Proxy Wallet 执行。
- **费用**：Gas 费由 Polymarket 承担，用户只需持有 USDC。
- **钱包类型**（配置 `signature_type`）：
    - `1` = **Proxy Wallet** (Magic/Email 用户，默认)
    - `2` = **Safe Wallet** (MetaMask/Gnosis Safe 用户)
- **市场类型**：
    - **普通市场**：直接调用 Split/Merge/Redeem。
    - **NegRisk 市场**：调用带 `*NegRisk` 后缀的方法（底层走 `NegRiskAdapter` 合约）。

> **结论**：钱包类型与 NegRisk 是两个独立维度，可任意组合。

## 快速开始

### 安装

```bash
go get github.com/polymarket/go-sdk
```

### 初始化 (Gasless 模式)

```go
package main

import (
    "math/big"
    "github.com/polymarket/go-sdk/polygon"
    "github.com/ethereum/go-ethereum/common"
)

func main() {
    // 1. 配置 Builder API Key (必须)
    config := polygon.DefaultConfig()
    config.BuilderConfig = &polygon.BuilderConfig{
        Address:    "0xProxyWalletAddress...", // 通常是你的 Proxy Wallet 地址
        APIKey:     "your-builder-api-key",
        Secret:     "your-builder-secret",
        Passphrase: "your-builder-passphrase",
    }

    // 2. 创建 Relayer 客户端
    // privateKey: 你的 EOA 私钥 (用于签名)
    client, err := polygon.NewRelayerClient("your-private-key-hex", config)
    if err != nil { panic(err) }
    
    // ... 开始操作
}
```

## API 参考

### 1. Split Position (USDC → Tokens)

将 USDC 拆分为等量的 YES 和 NO 代币。

```go
// 普通市场
resp, err := client.SplitPositionGasless(
    conditionID, // 市场的 ConditionID (bytes32)
    amount,      // 拆分金额 (wei), e.g. 1 USDC = 1000000
)

// NegRisk 市场
resp, err := client.SplitPositionGaslessNegRisk(conditionID, amount)
```

### 2. Merge Position (Tokens → USDC)

将等量的 YES 和 NO 代币合并回 USDC。
**注意**：需要传入明确的 Token ID（可从 `Market` 对象获取）。

```go
// 普通市场
resp, err := client.MergePositionGaslessWithTokens(
    conditionID,
    amount,
    yesTokenID, // YES Token ID (big.Int)
    noTokenID,  // NO Token ID (big.Int)
)

// NegRisk 市场
resp, err := client.MergePositionGaslessWithTokensNegRisk(
    conditionID, amount, yesTokenID, noTokenID,
)
```

### 3. Redeem Position (Winning Tokens → USDC)

市场决议后，赎回获胜的代币。
**注意**：默认同时赎回 YES 和 NO（以此覆盖所有可能获胜的 Outcome）。

```go
// 普通市场 (自动赎回所有 Outcome)
resp, err := client.RedeemPositionGasless(conditionID)

// NegRisk 市场 (需指定每个 Token 的赎回数量)
// amounts 对应 outcome index 顺序
resp, err := client.RedeemPositionGaslessNegRisk(conditionID, amounts)
```

### 4. 余额查询

```go
// 查询 USDC
bal, _ := client.GetUSDCBalance(proxyAddress)

// 查询特定 Token (YES/NO)
bal, _ := client.GetTokenBalance(tokenID, proxyAddress)

// 查询 POL (Matic)
bal, _ := client.GetPOLBalance()
```

## 配置说明

`polygon.Config` 关键字段：

| 字段 | 说明 | 默认值 |
| :--- | :--- | :--- |
| `RPCEndpoint` | Polygon RPC 节点 | `https://polygon-rpc.com` |
| `ChainID` | 链 ID | `137` (Mainnet) |
| `SignatureType` | 钱包类型 (`0`=EOA, `1`=Proxy, `2`=Safe) | `1` |
| `BuilderConfig` | Relayer 认证信息 | `nil` (必须手动配置) |
| `NegRiskAdapterAddress` | NegRisk 适配器合约地址 | (内置主网地址) |

## 常见问题

1.  **ConditionID 从哪来？**
    从 `sdk.Market` 对象中获取 `ConditionID` 字段。不同市场的 ConditionID 是唯一的。

2.  **TokenID 从哪来？**
    从 `sdk.Market` 对象中获取 `TokenID` (CLOB Token ID) 或使用 `GetYesNoTokenIDs()` 方法。

3.  **为什么需要 Builder Key？**
    Gasless 交易通过 Relayer 发送，Builder Key 是使用 Relayer 服务的凭证。可在 Polymarket 官网设置页面申请。
