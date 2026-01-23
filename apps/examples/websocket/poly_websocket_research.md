# Polymarket WebSocket 实时数据订阅指南

本文档详细介绍 Polymarket WebSocket 的功能、测试结果及套利策略应用。

## 目录

- [概览](#概览)
- [快速开始](#快速开始)
- [Channel 类型详解](#channel-类型详解)
- [测试结果汇总](#测试结果汇总)
- [消息处理最佳实践](#消息处理最佳实践)
- [套利策略指南](#套利策略指南)
- [延迟与性能](#延迟与性能)

---

## 概览

### 测试状态

| 测试项 | 状态 | 核心验证点 |
|--------|------|------------|
| Market Channel | ✅ 通过 | 订单簿实时推送，~295 条/秒 |
| User Channel - Order | ✅ 通过 | PLACEMENT/UPDATE/CANCELLATION 消息正常 |
| User Channel - Trade | ✅ 通过 | Maker/Taker 成交消息均可接收 |

### 目录结构

```
websocket/
├── market/     # Market Channel 订单簿订阅测试
├── order/      # User Channel 订单消息测试
├── trade/      # User Channel 成交消息测试 (Maker + Taker)
└── README.md   # 本文档
```

---

## 快速开始

### 运行测试

```bash
# Market Channel - 订单簿数据
go run ./apps/examples/websocket/market/

# Order Channel - 订单状态变化
go run ./apps/examples/websocket/order/

# Trade Channel - 成交消息 (需要 API 凭证)
go run ./apps/examples/websocket/trade/
```

### 两种 Channel 对比

| 特性 | Market Channel | User Channel |
|------|----------------|--------------|
| 订阅参数 | Token ID | Condition ID |
| 认证要求 | **无** (公开数据) | **需要** API Key |
| 数据内容 | 订单簿快照/增量 | 订单状态/成交消息 |
| 典型用途 | 行情监控、做市 | 订单管理、仓位追踪 |

---

## Channel 类型详解

### 1. Market Channel (公开订单簿)

#### 功能

- 实时订单簿快照与增量更新
- BBO (Best Bid/Offer) 查询
- 订单簿深度查询
- 买卖盘总量、中间价、价差计算

#### 订阅方式

```go
// 一个市场有两个 token: Up/Down 或 YES/NO
tokenIDs := market.GetClobTokenIDs()
marketClient.Subscribe(tokenIDs)
```

#### API 方法

| 方法 | 说明 |
|------|------|
| `GetBBO()` | 获取最优买卖价 |
| `GetDepth(levels)` | 获取指定档位深度 |
| `GetTotalBidSize()` | 买盘总量 |
| `GetTotalAskSize()` | 卖盘总量 |
| `GetMidPrice()` | 中间价 |
| `GetSpread()` | 买卖价差 |

---

### 2. User Channel - Order (订单状态)

#### 消息类型

| 类型 | 触发时机 | 关键字段 |
|------|----------|----------|
| `PLACEMENT` | 订单创建成功（订单簿挂单成功） | order_id, price, original_size, side |
| `UPDATE` | 订单状态变化 (部分/全部成交) | original_size, size_matched, associate_trades |
| `CANCELLATION` | 订单取消成功 | order_id |

#### Size 字段说明

| 字段 | 含义 | 用途 |
|------|------|------|
| `original_size` | 订单原始挂单数量 | 可用于校验挂单数量是否与下单请求一致 |
| `size_matched` | 已成交数量 | 追踪订单成交进度，部分成交时逐步累加 |

> **提示**: `original_size` 应与下单请求中的 size 一致，可用于验证订单是否正确创建

#### 订阅方式

```go
// 需要 API 凭证认证
userClient.Subscribe([]string{market.ConditionID})
```

---

### 3. User Channel - Trade (成交消息)

#### 消息类型

| 状态 | 含义 | 是否需要处理 |
|------|------|--------------|
| `MATCHED` | 订单匹配成功 | ✅ **核心消息** |
| `MINED` | 交易已上链 | ⚠️ 可忽略 (极少失败) |
| `CONFIRMED` | 交易已确认 | ⚠️ 可忽略 |
| `FAILED` | 交易失败 | ✅ 需要处理异常 |

---

## 测试结果汇总

### Market Channel 测试

**测试环境**: Bitcoin Up or Down 15m 市场

| 指标 | 结果 |
|------|------|
| 更新频率 | **~295 条/秒** (15秒内收到 4430 条) |
| 订单簿初始化 | < 5 秒 |
| 推送延迟 | 毫秒级 |

**验证通过项**:
- ✅ BBO 获取 (Up/Down 两个 token)
- ✅ 订单簿深度查询
- ✅ 买卖盘总量统计
- ✅ 中间价/价差计算
- ✅ 实时增量更新

---

### Order Channel 测试

**测试流程**:
1. 下低价 Maker 单 → 收到 `PLACEMENT`
2. 撤单 → 收到 `CANCELLATION`

| 验证项 | 结果 |
|--------|------|
| PLACEMENT 消息 | ✅ 下单后立即收到 |
| CANCELLATION 消息 | ✅ 撤单后立即收到 |
| OrderID 匹配 | ✅ WS 与 REST 返回一致 |

**延迟测量** (CN + Japan VPN → EU-West):

| 操作 | 延迟 |
|------|------|
| 下单 → PLACEMENT | 817ms |
| 撤单 → CANCELLATION | 370ms |

---

### Trade Channel 测试

**测试市场**: Bitcoin Up or Down - January 22, 1:30PM-1:45PM ET

#### 测试流程

```
步骤 1: Maker 买单
  ├─ 下单: BUY 5 @ 0.41 (Best Bid=0.42, 保守 2%)
  ├─ REST 确认: Status=LIVE (挂单成功)
  ├─ WS 收到: Order PLACEMENT
  ├─ 等待成交...
  ├─ WS 收到: Trade MATCHED + Order UPDATE (几乎同时)
  └─ REST 确认: Status=MATCHED, SizeMatched=5

步骤 2: Taker 卖单
  ├─ 下单: SELL 5 @ 0.37 (Best Bid=0.38, 穿透盘口)
  ├─ WS 收到: Trade MATCHED (立即成交)
  └─ REST 确认: Status=MATCHED, SizeMatched=5
```

#### 成交详情

| 角色 | 下单价 | 成交价 | 数量 | 价格改善 |
|------|--------|--------|------|----------|
| Maker 买单 | 0.41 | 0.41 | 5 | - |
| Taker 卖单 | 0.37 | 0.40 | 5 | +0.03 ✅ |

#### 关键发现

**消息流对比**:

```
Maker 单: Order PLACEMENT → (等待) → Order UPDATE + Trade MATCHED → Trade MINED
Taker 单: Trade MATCHED (立即，无 Order PLACEMENT) → Trade MINED
```

**⚠️ 重要: Maker 单的 Trade 消息字段问题**

| 订单类型 | Trade.Price | Trade.Size | 是否可用 |
|----------|-------------|------------|----------|
| **Maker** | 0.59 (对手方视角) | 100 (对手方数量) | ❌ 均不可用 |
| **Taker** | 0.40 (真实价格) | 5 (真实数量) | ✅ 可直接使用 |

> **Maker 单的 Trade 消息是对手方视角**:
> - `Trade.Price` = 1 - 实际价格 (互补价格)
> - `Trade.Size` = 对手方的成交数量，不是自己的成交数量
>
> **解决方案**: Maker 单请使用 `Order UPDATE` 消息获取准确的 `price` 和 `size_matched`

---

## 消息处理最佳实践

### 统一成交信息获取方案

| 订单类型 | 推荐消息来源 | 获取字段 | 备注 |
|----------|--------------|----------|------|
| **Maker** | Order UPDATE | price, size_matched, side | original_size 可用于校验挂单数量 |
| **Taker** | Trade MATCHED | price, size, side | Trade 消息字段均可信 |

> **注意**: Maker 单的 Trade 消息中 price 和 size 均为对手方视角，不可使用

### 代码示例

```go
// Maker 单处理 - 使用 Order UPDATE (价格和数量准确)
case order := <-orderChan:
    if order.Type == "PLACEMENT" {
        // 校验挂单数量是否正确
        originalSize := order.OriginalSize  // ✅ 挂单数量
        log.Printf("Maker 挂单成功: %s %.2f @ %.4f", order.Side, originalSize, order.Price)
    }

    if order.Type == "UPDATE" && order.SizeMatched > 0 {
        price := order.Price              // ✅ 真实成交价格
        sizeMatched := order.SizeMatched  // ✅ 已成交数量
        originalSize := order.OriginalSize // 可对比判断是否全部成交
        side := order.Side
        tradeIDs := order.AssociateTrades

        log.Printf("Maker 成交: %s %.2f/%.2f @ %.4f", side, sizeMatched, originalSize, price)
    }

// Taker 单处理 - 使用 Trade MATCHED
case trade := <-tradeChan:
    if trade.Status == "MATCHED" {
        price := trade.Price  // ✅ 真实成交价格
        size := trade.Size    // ✅ 真实成交数量
        side := trade.Side

        log.Printf("Taker 成交: %s %.2f @ %.4f", side, size, price)
    }
    // MINED/CONFIRMED 消息可忽略
```

### 订单状态说明

| 状态 | 含义 | 在订单簿 | 后续操作 |
|------|------|----------|----------|
| `LIVE` | 挂单中 | ✅ 是 | 等待成交或撤单 |
| `MATCHED` | 已成交 | ❌ 否 | 完成 |
| `DELAYED` | 延迟处理 | ⏳ 等待 | 继续监听 |
| `CANCELED` | 已取消 | ❌ 否 | 完成 |

---

## 套利策略指南

### 策略 1: 做市 (Market Making)

**核心优势**: Market Channel 的高频更新 (~295条/秒)

```go
// 实时监控 BBO 变化
for update := range marketClient.Updates() {
    bbo := orderbook.GetBBO()
    spread := orderbook.GetSpread()

    if spread > minProfitableSpread {
        // 在买卖两侧挂单
        placeBidOrder(bbo.Bid + tickSize)
        placeAskOrder(bbo.Ask - tickSize)
    }
}
```

**关键指标**:
- 价差 (Spread): `GetSpread()`
- 买卖盘深度: `GetDepth(levels)`
- 流动性评估: `GetTotalBidSize()` / `GetTotalAskSize()`

---

### 策略 2: Up/Down 价格套利

**原理**: 理论上 P(Up) + P(Down) ≈ 1

```go
// 监控两个 token 的价格
upBBO := upOrderbook.GetBBO()
downBBO := downOrderbook.GetBBO()

totalBid := upBBO.Bid + downBBO.Bid
totalAsk := upBBO.Ask + downBBO.Ask

// 套利信号
if totalBid > 1.0 + fee {
    // 卖出两边 (锁定利润)
    sellUp(upBBO.Bid)
    sellDown(downBBO.Bid)
}

if totalAsk < 1.0 - fee {
    // 买入两边 (锁定利润)
    buyUp(upBBO.Ask)
    buyDown(downBBO.Ask)
}
```

**注意事项**:
- 需同时持有 Up 和 Down 仓位对冲
- 考虑交易费用 (通常 0.5-1%)
- 滑点风险: 使用 `GetDepth()` 评估

---

### 策略 3: 大单跟踪 (Order Flow)

**原理**: 大单进入会影响价格走势

```go
// 监控订单簿深度变化
prevDepth := orderbook.GetDepth(10)

for update := range marketClient.Updates() {
    currDepth := orderbook.GetDepth(10)

    // 检测大单
    bidDelta := currDepth.TotalBidSize - prevDepth.TotalBidSize
    askDelta := currDepth.TotalAskSize - prevDepth.TotalAskSize

    if bidDelta > largeOrderThreshold {
        // 大买单进入，可能推高价格
        followBuy()
    }

    prevDepth = currDepth
}
```

---

### 策略 4: 快速交易 (Scalping)

**适用场景**: 高波动市场 (如 Bitcoin Up or Down 15m)

```go
// 结合 Market + User Channel
go func() {
    for trade := range userClient.TradeUpdates() {
        if trade.Status == "MATCHED" {
            // 成交确认后立即反向平仓
            closePosition(trade)
        }
    }
}()

// 捕捉短期波动
for update := range marketClient.Updates() {
    midPrice := orderbook.GetMidPrice()

    if isPriceSpike(midPrice) {
        placeTakerOrder(oppositeSide)
    }
}
```

---

## 延迟与性能

### 实测数据

**测试环境**: 本地 CN + Japan VPN → EU-West 服务器

| 环节 | 实测延迟 | EU-West 部署预估 |
|------|----------|------------------|
| Market Channel 更新 | ~3ms/条 | < 5ms |
| 下单 → PLACEMENT | 817ms | < 100ms |
| 撤单 → CANCELLATION | 370ms | < 50ms |
| 成交 → MATCHED | ~2s | < 500ms |
| MATCHED → MINED | ~16s | ~15s (链上) |

### 性能优化建议

1. **服务器部署**: EU-West 区域可降低网络延迟 80%+
2. **连接复用**: 保持 WebSocket 长连接，避免重连开销
3. **消息过滤**: 只订阅关注的市场，减少不必要的数据处理
4. **并行处理**: Market Channel 和 User Channel 使用独立 goroutine

### 高可用设计

```go
// 双重验证模式 (WS + REST)
go func() {
    for {
        order := restClient.GetOrder(orderID)
        if order.SizeMatched > 0 && !wsConfirmed {
            log.Warn("REST 检测到成交但 WS 未收到，检查订阅状态")
        }
        time.Sleep(3 * time.Second)
    }
}()
```

---

## 常见问题

### Q: 为什么 Maker 单的 Trade 消息字段不能用？

Polymarket 的 Trade 消息中，Maker 单的 `price` 和 `size` 字段都是**对手方视角**:
- `price` = 1 - 实际价格 (互补价格，因为二元期权 买方价格 + 卖方价格 = 1)
- `size` = 对手方的成交数量，不是自己的成交数量

**解决方案**: 对于 Maker 单，使用 `Order UPDATE` 消息获取准确的 `price` 和 `size_matched`。

### Q: 如何区分 Maker 和 Taker 单？

- **Maker**: 先收到 `PLACEMENT`，订单状态为 `LIVE`，等待一段时间后才成交
- **Taker**: 下单后立即收到 `Trade MATCHED`，无 `PLACEMENT` 阶段

### Q: MINED 消息是否需要处理？

通常不需要。`MINED` 表示交易已上链，失败率极低。除非你需要：
- 严格的交易审计
- 处理链上失败的异常情况

### Q: 如何定位当前活跃的 15m 市场？

Bitcoin Up or Down 15m 使用滚动 slug: `btc-updown-15m-{epoch}`

```go
// 自动定位当前市场
market := findCurrentMarketBySlug("btc-updown-15m")
```

---

## 附录

### A. 完整消息示例

**Order PLACEMENT**:
```json
{
  "type": "PLACEMENT",
  "id": "0xe8c870274b867a7f59f746ad8384ea333cd3bfb7edbdc7aa64ab79d829793bce",
  "market": "0xf86a7fc2cc2278406e242a137a7185abd20bd096afcccfe9c1850cd08a85d75e",
  "price": "0.41",
  "original_size": "5",
  "size_matched": "0",
  "side": "BUY"
}
```

**Order UPDATE** (Maker 成交):
```json
{
  "type": "UPDATE",
  "id": "0xe8c870274b867a7f59f746ad8384ea333cd3bfb7edbdc7aa64ab79d829793bce",
  "price": "0.41",
  "original_size": "5",
  "size_matched": "5",
  "side": "BUY",
  "associate_trades": ["80cb4adb-5f8d-49dd-b239-a9300b70f74c"]
}
```

**Trade MATCHED** (Taker):
```json
{
  "status": "MATCHED",
  "id": "a27fa4b7-55c6-4c81-a2ae-51b5f1cb6fba",
  "market": "0xf86a7fc2cc2278406e242a137a7185abd20bd096afcccfe9c1850cd08a85d75e",
  "price": "0.4",
  "size": "5",
  "side": "SELL",
  "owner": "af4e5515-a5ea-c226-0944-06424182af4e"
}
```

**Trade MINED**:
```json
{
  "status": "MINED",
  "id": "80cb4adb-5f8d-49dd-b239-a9300b70f74c",
  "market": "0xf86a7fc2cc2278406e242a137a7185abd20bd096afcccfe9c1850cd08a85d75e",
  "price": "0.59",
  "size": "100",
  "side": "BUY"
}
```

### B. 错误处理

| 错误场景 | 处理建议 |
|----------|----------|
| WS 断连 | 自动重连 + 重新订阅 |
| 订阅失败 | 检查 Condition ID 是否有效 |
| 认证失败 | 检查 API Key 和签名 |
| 消息解析错误 | 记录日志 + 跳过 |

### C. 测试日志参考

```
=== User Channel 成交测试 (Maker + Taker) ===
目标市场: Bitcoin Up or Down 15m

市场: Bitcoin Up or Down - January 22, 1:30PM-1:45PM ET
Condition ID: 0xf86a7fc2cc2278406e242a137a7185abd20bd096afcccfe9c1850cd08a85d75e

=== 步骤 1: 下 Maker 买单 ===
Maker 买单: BUY 5 @ 0.41
[ORDER] type=PLACEMENT id=0xe8c870... price=0.41 size=5 side=Up
REST 订单状态: Status=LIVE (确认是 Maker 单)

等待成交...
[TRADE] status=MATCHED price=0.59 size=100 side=BUY
[ORDER] type=UPDATE id=0xe8c870... SizeMatched=5

PASS: WS 和 REST 都检测到成交

=== 步骤 2: 下 Taker 卖单 ===
Taker 卖单: SELL 5 @ 0.37
[TRADE] status=MATCHED price=0.4 size=5 side=SELL
REST 订单状态: Status=MATCHED (确认是 Taker 单)

============================================================
Maker 成交 (Order UPDATE): true
Taker 成交 (Trade MATCHED): true
PASS: Maker 和 Taker 成交都已验证!
============================================================
```
