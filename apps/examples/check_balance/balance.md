# USDC 余额对比工具

## 功能说明

这个工具可以查询并对比三种视角的 USDC 余额，帮助理解 Polymarket 的钱包架构：

1. **CLOB 交易系统余额** - Polymarket 交易所记录的可用余额。
2. **EOA 链上余额** - 您的 Magic.link/MetaMask 钱包地址余额。
3. **Proxy Wallet 链上余额** - 您的智能合约钱包余额（Polymarket 资产主账户）。

## 运行方式

```bash
# 从项目根目录运行
go run examples/check_balance/main.go
```

## 输出示例

```
=== USDC 余额对比工具 ===

这个工具展示三种不同的 USDC 余额：
1. CLOB 交易系统余额（用于订单交易）
2. EOA 链上余额（您的 Magic.link 钱包）
3. Proxy Wallet 链上余额（智能合约钱包）

地址信息:
  EOA 地址 (Magic.link):  0xe2e6... (控制者)
  Proxy Wallet 地址:       0x0e38... (资产持有者)

======================================================================

1️⃣ CLOB 交易系统余额
   (Trading API - 用于订单交易)

   ✓ USDC 余额:  100.5 USDC
   ✓ USDC 授权:  1000.0 USDC

   说明: 这是 Polymarket 撮合引擎"看到"的可用余额。
         实际上，这通常对应于 Proxy Wallet 中已 Approve 给交易所合约的资金。

======================================================================

2️⃣ EOA 钱包链上余额
   (Polygon 区块链 - 您的 Magic.link 钱包)

   ✓ USDC 余额:  0.000000 USDC

   说明: 这是您 EOA 私钥直接持有的 USDC。
         在 Polymarket 体系中，这里通常没钱，除非您刚从交易所提现到这里。
         需要将这里的钱 Deposit (转账) 到 Proxy Wallet 才能用于交易。

======================================================================

3️⃣ Proxy Wallet 链上余额
   (Polygon 区块链 - 智能合约钱包)

   ✓ USDC 余额:  199.882760 USDC

   说明: 【核心资产账户】
         这是您在 Polymarket 上的真正“银行账户”。
         - 存放所有用于交易的 USDC
         - 存放所有持仓的 Token (YES/NO)
         - 所有的 Split/Merge/Redeem 都在这里发生

======================================================================
```

## 关键理解

### 三种余额的区别

| 余额类型 | 查询方式 | 实际持有者 | 用途 |
|---------|---------|-----------|------|
| **CLOB 交易系统** | `Trading.GetCollateralBalance()` | Proxy Wallet (经授权) | 网站订单交易 |
| **EOA 链上余额** | `Polygon.GetUSDCBalance(EOA)` | EOA | 充值跳板 |
| **Proxy 链上余额** | `Polygon.GetUSDCBalance(Proxy)` | **Proxy Wallet** | **核心资产存储** |

### 为什么有三种余额？

1.  **EOA (外部账户)**: 只是个入口。你用私钥控制它，但它不存大钱。
2.  **Proxy Wallet (代理钱包)**: 你的主账户。Polymarket 为你创建的保险箱。钱和仓位都在这。这样做是为了安全和支持 Gasless 操作。
3.  **CLOB 余额**: 这是一个逻辑概念。它表示 Proxy Wallet 里有多少钱是“准备好”用于挂单的（即 Approved 并且未被占用的）。

## 常见问题

### Q: 为什么我的 USDC 都在 Proxy Wallet？
**A:** 这是正确的！Polymarket 的设计就是让资产停留在 Proxy Wallet 里。这样您可以享受到 Gasless 交易的便利。

### Q: 如何把 Proxy Wallet 的 USDC 转到 EOA？
**A:** 您需要在 Polymarket 网站上点击 "Withdraw"。后台会通过 Relayer 指挥您的 Proxy Wallet 把钱转回给您的 EOA。

## 代码说明

### 查询 CLOB 系统余额
```go
// 需要 Trading API 凭证
balance, _ := sdk.Trading.GetCollateralBalance(ctx)
```

### 查询链上余额
```go
// 查询 Proxy Wallet 的链上 USDC (这是您的真实资产)
proxyAddr := common.HexToAddress(proxyAddress)
proxyBalance, _ := sdk.Polygon.GetUSDCBalance(proxyAddr)
```

## 相关文档
- [核心概念：EOA、Proxy 与 Builder](../../../zDocs/CONCEPTS_EOA_PROXY_BUILDER.md)
