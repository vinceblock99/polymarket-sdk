# 市场数据 API 示例

展示如何使用 Polymarket 的公开 API 获取市场数据，**无需任何认证**。

## 运行方式

```bash
go run examples/markets/main.go
```

## 功能演示

示例代码演示以下功能：

1. **获取指定市场的开盘/收盘时间** - `GetMarket` (ID: 1183491)
2. **获取活跃市场** - `GetActiveMarkets`
3. **Token IDs 详解** - 展示如何获取和使用 Token IDs
4. **WebSocket 订单簿测试** - 订阅并获取实时价格
5. **获取精选市场** - `GetFeaturedMarkets`
6. **搜索市场** - `SearchMarkets`
7. **获取市场详情** - `GetMarketBySlug`
8. **获取 NegRisk 市场** - `GetNegRiskMarkets`

完整代码请参考：[main.go](./main.go)

## 快速参考

### 初始化

```go
sdk := polymarket.NewPublicSDK(nil)
defer sdk.Close()
```

### 主要方法

```go
// 获取活跃市场
markets, _ := sdk.Markets.GetActiveMarkets(ctx, 10)

// 搜索市场
results, _ := sdk.Markets.SearchMarkets(ctx, "Bitcoin", 5)

// 获取市场详情
market, _ := sdk.Markets.GetMarketBySlug(ctx, "market-slug")

// 获取 Token IDs（用于交易和订单簿）
tokenIDs := market.GetClobTokenIDs()
yesToken := market.GetYesToken()
noToken := market.GetNoToken()

// 订阅订单簿
sdk.OrderBook.Subscribe(tokenIDs)
bbo, _ := sdk.OrderBook.GetBBO(tokenIDs[0])
```

### 15m 市场推算逻辑（Market Rotator）

对于周期性市场（如 Bitcoin Up or Down 15m），可以通过 `Slug` 的时间戳后缀进行数学推算，无需遍历列表：

```go
// Base Slug: btc-updown-15m-1768491900
// Step: 900s (15min)
// New Slug = Prefix + (OldEpoch + 900)

baseEpoch, prefix, _ := parseSlugEpoch("btc-updown-15m-1768491900")
currentEpoch := (time.Now().Unix() - baseEnd.Unix()) / 900 * 900 + baseEpoch
slug := fmt.Sprintf("%s%d", prefix, currentEpoch)
```

参考 `examples/markets/market_rotator/main.go` 了解完整实现。

## Token IDs 说明

Token ID 是 CLOB 系统中用于标识市场结果的唯一标识符：

- **YES Token**: 代表"是"的结果（通常是 `tokenIDs[0]`）
- **NO Token**: 代表"否"的结果（通常是 `tokenIDs[1]`）

### 用途

- 订阅实时订单簿：`sdk.OrderBook.Subscribe(tokenIDs)`
- 创建交易订单：`sdk.Trading.CreateOrder(ctx, &params{TokenID: tokenIDs[0]})`
- 查询持仓和余额：`sdk.Trading.GetTokenBalance(ctx, tokenID)`

## 输出示例

```
=== Polymarket 市场数据 API 测试 ===
（无需任何认证凭证）

=== 0. 指定市场时间信息 ===
市场: Bitcoin Up or Down - January 15, 10:30AM-10:45AM ET
Market ID: 1183491
开盘时间: 2026-01-15T15:30:00Z
收盘时间: 2026-01-15T15:45:00Z
已运行: 15.00 分钟

=== 1. 获取活跃市场 ===
找到 5 个活跃市场:
1. Will Bitcoin be above $100k on Jan 1, 2026?
   ...

=== 2. Token IDs 详解 ===
💡 Token ID 用途:
   • 订阅实时订单簿 (sdk.OrderBook.Subscribe)
   ...

=== WebSocket 订单簿测试 ===
✓ WebSocket 连接成功！
   ...

✅ 市场数据 API 测试完成!
```

## 常见问题

**Q: 需要认证吗？**  
A: 不需要。Market 和 OrderBook API 完全公开，无需任何认证。

**Q: Token IDs 有什么用？**  
A: 用于订阅订单簿、创建交易订单、查询持仓和余额。

**Q: 如何进行交易？**  
A: 交易需要使用 Trading API，需要 L1 私钥。参考：`examples/trading/main.go`

## 相关资源

- [Market 模块文档](../../market/README.md)
- [API Endpoints 参考](../../zDocs/ENDPOINTS.md)
- [15m 市场自动查找逻辑](../../zDocs/FIND_CURRENT_MARKET.md)
- [完整示例代码](./main.go)
