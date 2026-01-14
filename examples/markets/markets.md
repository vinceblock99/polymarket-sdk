# 市场数据 API 示例

展示如何使用 Polymarket 的公开 API 获取市场数据，**无需任何认证**。

## 运行方式

```bash
go run examples/markets/main.go
```

## 功能演示

示例代码演示以下功能：

1. **获取活跃市场** - `GetActiveMarkets`
2. **Token IDs 详解** - 展示如何获取和使用 Token IDs
3. **WebSocket 订单簿测试** - 订阅并获取实时价格
4. **获取精选市场** - `GetFeaturedMarkets`
5. **搜索市场** - `SearchMarkets`
6. **获取市场详情** - `GetMarketBySlug`
7. **获取 NegRisk 市场** - `GetNegRiskMarkets`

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

=== 1. 获取活跃市场 ===
找到 5 个活跃市场:
1. Will Bitcoin be above $100k on Jan 1, 2026?
   市场 ID: 0x1234...
   Slug: will-bitcoin-be-above-100k
   Volume: 1234567.89
   Token IDs: [12345, 67890]
   YES Token: 12345
   NO Token: 67890

=== 2. Token IDs 详解 ===
💡 Token ID 用途:
   • 订阅实时订单簿 (sdk.OrderBook.Subscribe)
   • 创建交易订单 (sdk.Trading.CreateOrder)
   • 查询持仓和余额

=== WebSocket 订单簿测试 ===
✓ WebSocket 连接成功！
   Best Bid: 0.45 @ 1000
   Best Ask: 0.55 @ 1000
   Mid Price: 0.50
   Spread: 0.10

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
- [完整示例代码](./main.go)
