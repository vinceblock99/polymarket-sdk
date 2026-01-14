# USDC 余额对比工具

## 功能说明

这个工具可以查询并对比三种不同的 USDC 余额：

1. **CLOB 交易系统余额** - Polymarket 交易所余额（用于订单交易）
2. **EOA 链上余额** - 您的 Magic.link 钱包余额（链上）
3. **Proxy Wallet 链上余额** - 智能合约钱包余额（链上）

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
  EOA 地址 (Magic.link):  0xe2e691cea4b6df5816a94978667149664b1d3e8f
  Proxy Wallet 地址:       0x0e38c9a0e67aeedf92ccbb155b1b6dc1f922003e

======================================================================

1️⃣ CLOB 交易系统余额
   (Trading API - 用于订单交易)

   ✓ USDC 余额:  100.5 USDC
   ✓ USDC 授权:  1000.0 USDC

   说明: 这是您在 Polymarket 交易所中的余额
         可用于创建和取消订单
         需要从 EOA 充值到 CLOB 系统

======================================================================

2️⃣ EOA 钱包链上余额
   (Polygon 区块链 - 您的 Magic.link 钱包)

   ✓ USDC 余额:  0.000000 USDC

   说明: 这是您 Magic.link 钱包中的链上 USDC
         可用于:
         - 充值到 CLOB 交易系统
         - Split Position (铸造 tokens)
         - 转账给其他人

======================================================================

3️⃣ Proxy Wallet 链上余额
   (Polygon 区块链 - 智能合约钱包)

   ✓ USDC 余额:  199.882760 USDC

   说明: 这是您的 Proxy Wallet 中的链上 USDC
         通常来源于:
         - Merge Position (销毁 tokens 后)
         - Gasless 操作的结果
         - 在 Polygonscan 看到的是这个地址的交易

======================================================================
```

## 关键理解

### 三种余额的区别

| 余额类型 | 查询方式 | 位置 | 用途 |
|---------|---------|------|------|
| **CLOB 交易系统** | `Trading.GetCollateralBalance()` | Polymarket 服务器 | 网站订单交易 |
| **EOA 链上余额** | `Polygon.GetUSDCBalance(EOA)` | Polygon 区块链 | 充值、Split、转账 |
| **Proxy 链上余额** | `Polygon.GetUSDCBalance(Proxy)` | Polygon 区块链 | Gasless 操作结果 |

### 为什么有三种余额？

1. **CLOB 系统余额** (类似 CEX)
   - 在 Polymarket 服务器上
   - 用于高频订单交易
   - 需要从 EOA 充值进去

2. **EOA 链上余额** (您的钱包)
   - 您从 CEX 提现后的第一站
   - 可以充值到 CLOB
   - 可以用于链上操作

3. **Proxy Wallet 余额** (智能合约)
   - Gasless 操作的结果存放处
   - 在 Polygonscan 看到的交易地址
   - 可以提现回 EOA

## 常见问题

### Q: 为什么我的 USDC 都在 Proxy Wallet？

**A:** 如果您在 Polymarket 网站交易过，所有链上操作都通过 Proxy Wallet 执行（Gasless 机制）。这是正常的！

### Q: 如何把 Proxy Wallet 的 USDC 转到 EOA？

**A:** 目前需要通过 Polymarket 网站的提现功能，或使用链上操作（需要 Gas）。

### Q: Trading 测试失败怎么办？

**A:** 如果看到 "Could not create api key" 错误，说明账户未注册：
1. 访问 https://polymarket.com
2. 连接您的钱包
3. 完成账户注册
4. 再次运行测试

## 代码说明

### 查询 CLOB 系统余额

```go
// 需要先生成 Trading API 凭证
creds, _ := sdk.Trading.CreateOrDeriveAPICredentials(ctx)

// 查询 CLOB 系统中的 USDC 余额
balance, _ := sdk.Trading.GetCollateralBalance(ctx)
fmt.Println("CLOB USDC:", balance.Balance)
```

### 查询链上余额

```go
// 查询 EOA 的链上 USDC
eoaAddr := common.HexToAddress(sdk.GetAddress())
eoaBalance, _ := sdk.Polygon.GetUSDCBalance(eoaAddr)

// 查询 Proxy Wallet 的链上 USDC
proxyAddr := common.HexToAddress(proxyAddress)
proxyBalance, _ := sdk.Polygon.GetUSDCBalance(proxyAddr)
```

## 相关文档

- [钱包架构详解](../../zDocs/WALLET_ARCHITECTURE.md)
- [认证体系详解](../../zDocs/AUTH_AND_METHODS.md)
- [故障排查指南](../../zDocs/TROUBLESHOOTING.md)
