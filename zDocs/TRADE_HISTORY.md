# 交易历史查询 (Trade History)

## API 方法

### 基础查询

```go
// 最近交易
trades, err := sdk.Trading.GetRecentTrades(ctx, 10)

// 按市场查询
trades, err := sdk.Trading.GetTradesByMarket(ctx, marketID, 20)

// 按资产查询
trades, err := sdk.Trading.GetTradesByAsset(ctx, tokenID, 20)

// 按时间范围查询
after := time.Now().Add(-24 * time.Hour).Format(time.RFC3339)
before := time.Now().Format(time.RFC3339)
trades, err := sdk.Trading.GetTradesByTimeRange(ctx, after, before, 100)
```

### 通用查询（支持多条件）

```go
trades, err := sdk.Trading.GetTrades(ctx, &trading.TradesQueryParams{
    Market:  marketID,
    AssetID: tokenID,
    Maker:   makerAddress,
    Before:  beforeTimestamp,
    After:   afterTimestamp,
    Limit:   100,
})
```

## 数据结构

### Trade 核心字段

```go
type Trade struct {
    ID              string        `json:"id"`
    Market          string        `json:"market"`
    AssetID         string        `json:"asset_id"`
    Side            string        `json:"side"`         // "BUY" 或 "SELL"
    Price           string        `json:"price"`        // 字符串格式
    Size            string        `json:"size"`         // 字符串格式
    Outcome         string        `json:"outcome"`      // "Up" 或 "Down"
    TraderSide      string        `json:"trader_side"` // "MAKER" 或 "TAKER"
    Status          string        `json:"status"`       // "MINED", "CONFIRMED"
    FeeRateBps      string        `json:"fee_rate_bps"`
    TakerOrderID    string        `json:"taker_order_id"`
    TransactionHash string        `json:"transaction_hash"`
    MakerOrders     []*MakerOrder `json:"maker_orders"`
    MatchTime       string        `json:"match_time"`   // Unix 时间戳字符串
}
```

**关键字段**：
- `TraderSide`: "MAKER"（挂单，通常有返佣）或 "TAKER"（吃单，支付费用）
- `Outcome`: "Up" 或 "Down"，与 `Side` 结合描述交易方向
- 所有数值字段（Price, Size, FeeRateBps）为字符串类型

## 示例

### 查看最近交易

```go
trades, err := sdk.Trading.GetRecentTrades(ctx, 10)
if err != nil {
    log.Fatal(err)
}

for _, trade := range trades {
    fmt.Printf("方向: %s, 价格: %s, 数量: %s, 角色: %s\n",
        trade.Side, trade.Price, trade.Size, trade.TraderSide)
}
```

### 分析 Maker/Taker 比例

```go
trades, _ := sdk.Trading.GetRecentTrades(ctx, 100)
var makerCount, takerCount int
for _, trade := range trades {
    if trade.TraderSide == "MAKER" {
        makerCount++
    } else {
        takerCount++
    }
}
fmt.Printf("Maker: %d, Taker: %d\n", makerCount, takerCount)
```

## 注意事项

- 需要 L2 认证（Trading API Key）
- 时间格式使用 ISO 8601（RFC3339）
- 所有数值字段为字符串类型，需手动转换
- SDK 自动处理分页，直接返回 `[]*Trade`
