# WebSocket 功能测试报告

本目录包含 Polymarket WebSocket 功能的测试示例，用于验证实时数据订阅能力。

## 测试状态

| 测试项 | 状态 | 备注 |
|--------|------|------|
| Market Channel | ✅ 已完成 | 订单簿订阅正常 |
| User Channel - Order | ✅ 已完成 | PLACEMENT/CANCELLATION 正常 |
| User Channel - Trade | ✅ 已完成 | Maker/Taker 成交消息正常 |

## 目录结构

```
websocket/
├── market/     # Market Channel 订单簿订阅测试 ✅
├── order/      # User Channel 订单消息测试 ✅
├── trade/      # User Channel 成交消息测试 ✅
└── README.md   # 本文档
```

---

## 1. Market Channel 测试 (`market/`)

### 功能说明

Market Channel 用于订阅市场订单簿数据，支持：
- 实时订单簿快照
- 增量更新推送
- BBO (Best Bid/Offer) 查询
- 订单簿深度查询

### 订阅方式

```go
// 按 Token ID 订阅（一个市场有两个 token: Up/Down 或 YES/NO）
tokenIDs := market.GetClobTokenIDs()
marketClient.Subscribe(tokenIDs)  // 订阅两个 token
```

### 测试结果

| 功能 | 状态 | 说明 |
|------|------|------|
| BBO 获取 | ✅ 成功 | 可获取 Up/Down 两个 token 的最优买卖价 |
| 订单簿深度 | ✅ 成功 | 支持按档位获取买卖盘深度 |
| 买卖单总量 | ✅ 成功 | `GetTotalBidSize()` / `GetTotalAskSize()` |
| 中间价 | ✅ 成功 | `GetMidPrice()` |
| 价差 | ✅ 成功 | `GetSpread()` |
| 实时更新 | ✅ 成功 | 15 秒内收到 **4430 条**更新，平均 ~295 条/秒 |

### 关键指标

- **更新频率**: ~295 条/秒（Bitcoin Up or Down 15m 市场）
- **延迟**: 毫秒级（WebSocket 推送）
- **订单簿初始化**: < 5 秒

### 套利策略参考

1. **高频更新**: 4430 条/15秒 的更新频率足以支持高频套利策略
2. **双向订阅**: 可同时监控 Up/Down 两个 token 的订单簿变化
3. **价差监控**: 实时获取 spread 变化，适合做市策略
4. **深度分析**: 可分析买卖盘深度，评估流动性和滑点

---

## 2. User Channel - Order 测试 (`order/`)

### 功能说明

User Channel (Order) 用于接收用户订单状态变化：
- PLACEMENT: 订单创建成功
- CANCELLATION: 订单取消成功
- UPDATE: 订单状态更新

### 订阅方式

```go
// 按 Condition ID 订阅（需要 API 凭证认证）
userClient.Subscribe([]string{market.ConditionID})
```

### 测试流程

1. 启动 User Channel 订阅
2. 下低价 Maker 单（确保不成交）
3. 验证收到 PLACEMENT 消息
4. 撤单
5. 验证收到 CANCELLATION 消息

### 测试结果

| 事件类型 | 状态 | 说明 |
|----------|------|------|
| PLACEMENT | ✅ 成功 | 下单后立即收到确认消息 |
| CANCELLATION | ✅ 成功 | 撤单后立即收到确认消息 |
| OrderID 匹配 | ✅ 成功 | WS 消息中的 OrderID 与下单返回一致 |

### 延迟测量

测试环境：本地 CN + Japan VPN → EU-West 服务器

| 操作 | 延迟 | 说明 |
|------|------|------|
| 下单 → PLACEMENT | **817ms** | REST API 发出 → WS 收到确认 |
| 撤单 → CANCELLATION | **370ms** | REST API 发出 → WS 收到确认 |

> **注**: 正式服务部署在 EU-West，延迟将显著降低（预计 < 100ms）

---

## 3. User Channel - Trade 测试 (`trade/`)

### 功能说明

User Channel (Trade) 用于接收用户成交消息：
- MATCHED: 订单匹配成功
- MINED: 交易已上链
- CONFIRMED: 交易已确认
- FAILED: 交易失败

### 订阅方式

```go
// 按 Condition ID 订阅（需要 API 凭证认证）
userClient.Subscribe([]string{market.ConditionID})
```

### 测试流程

1. 通过 BaseSlug 定位当前 Bitcoin Up or Down 15m 市场
2. 下 Maker 买单（保守价格：Best Bid * 0.98）
3. REST API 验证订单状态为 LIVE（确认是 Maker 单）
4. 等待成交（WS 推送 + REST 轮询双重验证）
5. 下 Taker 卖单（激进价格：Best Bid * 0.98，确保立即成交）
6. 验证 Taker 成交消息
7. 对比 WS 与 REST API 结果，验证订阅有效性

### Maker vs Taker 策略

| 角色 | 价格策略 | 预期行为 |
|------|----------|----------|
| Maker 买单 | Best Bid * 0.98 | 低于最优买价，挂单等待成交 |
| Taker 卖单 | Best Bid * 0.98 | 低于最优买价，穿透盘口立即成交 |

### 测试结果

| 验证项 | 状态 | 说明 |
|--------|------|------|
| Maker 订单挂单 | ✅ 成功 | REST 确认 Status=LIVE |
| Maker 成交消息 | ✅ 成功 | WS 收到 MATCHED + MINED 两条消息 |
| Taker 立即成交 | ✅ 成功 | REST 确认 Status=MATCHED |
| Taker 成交消息 | ✅ 成功 | WS 收到 MATCHED 消息 |
| WS + REST 双重验证 | ✅ 成功 | 两者都检测到成交 |

### 成交详情

**Maker 买单** (Bitcoin Up or Down 15m):
- 下单价格: 0.74 (Best Bid=0.76 * 0.98)
- 成交价格: 0.26 (**价格改善**)
- 成交数量: 5
- 状态流转: PLACEMENT → MATCHED → MINED

**Taker 卖单**:
- 下单价格: 0.72 (Best Bid=0.74 * 0.98)
- 成交价格: 0.73 (**价格改善**)
- 成交数量: 5
- 状态流转: MATCHED

### 重要发现

**1. Maker 单消息流**:
```
Order PLACEMENT → Order UPDATE + Trade MATCHED (几乎同时) → Trade MINED
```
- Order UPDATE 和 Trade MATCHED 是等价的，几乎同时收到
- Trade MINED 消息可忽略（极少上链失败）

**2. Taker 单消息流**:
```
Trade MATCHED (立即成交，无挂单阶段)
```

**3. Trade Message 价格字段问题**:

| 角色 | 下单价格 | Trade.Price | 实际成交价 | 说明 |
|------|----------|-------------|------------|------|
| Maker | 0.74 | 0.26 | 0.74 | ❌ Price 是互补价格 (1-0.74) |
| Taker | 0.72 | 0.73 | 0.73 | ✅ Price 正确 |

> **结论**: Maker 单的 `Trade.Price` 是对手方视角价格，统计成交价格应使用 **Order UPDATE** 消息

### 验证机制

测试采用 **WS + REST 双重验证**：
- WS 推送: 监听 `TradeUpdates()` channel
- REST 轮询: 每 3 秒调用 `GetOrder()` 检查 `SizeMatched`

```
如果 REST 检测到成交但 WS 未收到 → 订阅可能有问题
如果 WS 和 REST 都检测到成交 → 订阅正常工作
```

---

## 技术要点

### 1. Channel 区别

| Channel | 订阅参数 | 认证要求 | 用途 |
|---------|----------|----------|------|
| Market Channel | Token ID | 无 | 公开订单簿数据 |
| User Channel | Condition ID | API Key | 用户订单/成交消息 |

### 2. BaseSlug 市场定位

Bitcoin Up or Down 15m 市场使用滚动 slug 命名：
```
btc-updown-15m-{epoch}
```

通过 `findCurrentMarketBySlug()` 函数自动定位当前活跃市场。

### 3. 订单状态说明

| 状态 | 含义 | 是否在订单簿 |
|------|------|--------------|
| LIVE | 挂单中 | ✅ 是 (Maker) |
| MATCHED | 已匹配 | ❌ 否 (已成交) |
| DELAYED | 延迟处理中 | ⏳ 等待 |
| CANCELED | 已取消 | ❌ 否 |

### 4. User Channel 消息处理建议

**统一从 WS 获取成交信息的推荐方案**:

| 订单类型 | 消息来源 | 获取字段 |
|----------|----------|----------|
| Maker | Order UPDATE | price, size_matched, side |
| Taker | Trade MATCHED | price, size, side |

**Maker 单处理** (推荐使用 Order UPDATE):
```go
case order := <-orderChan:
    if order.Type == "UPDATE" {
        // Order UPDATE 包含准确的成交信息
        price := order.Price           // 真实下单/成交价格
        sizeMatched := order.SizeMatched // 已成交数量
        side := order.Side             // BUY/SELL

        // associate_trades 包含关联的 trade id
        tradeIDs := order.AssociateTrades
    }
```

**Taker 单处理** (使用 Trade MATCHED):
```go
case trade := <-tradeChan:
    if trade.Status == "MATCHED" {
        // Taker 的 Trade 消息包含准确的成交信息
        price := trade.Price  // 真实成交价格
        size := trade.Size    // 成交数量
        side := trade.Side    // BUY/SELL
    }
    // MINED 消息可忽略（极少上链失败）
```

> **注意**: Trade 消息对 Maker 单报的 `price` 是对手方视角（互补价格），不要直接使用

---

## 套利策略设计参考

### 基于测试结果的策略建议

1. **Market Making (做市)**
   - 利用 Market Channel 的高频更新（~295条/秒）
   - 实时监控 BBO 和 spread 变化
   - 在 Up/Down 两侧同时挂单

2. **Arbitrage (套利)**
   - 监控 Up + Down 价格，理论上 P(Up) + P(Down) ≈ 1
   - 当偏离时进行套利交易
   - User Channel 确保成交消息及时通知

3. **Scalping (快速交易)**
   - 利用订单簿深度分析流动性
   - 识别大单进入时的价格波动
   - 快速下单并通过 WS 确认成交

### 延迟考量

**实测数据** (本地 CN + Japan VPN → EU-West):

| 环节 | 实测延迟 | EU-West 部署预估 |
|------|----------|------------------|
| Market Channel 更新 | ~3ms/条 | < 5ms |
| 下单 → PLACEMENT | 817ms | < 100ms |
| 撤单 → CANCELLATION | 370ms | < 50ms |
| 成交 → MATCHED 推送 | ~秒级 | < 500ms |
| MATCHED → MINED | ~16s | ~15s (链上确认) |

> 正式服务部署在 EU-West 后，网络延迟将从 ~400-800ms 降至 < 100ms

---

## 运行示例

```bash
# Market Channel 测试
go run ./apps/examples/websocket/market/

# Order 消息测试
go run ./apps/examples/websocket/order/

# Trade 成交测试
go run ./apps/examples/websocket/trade/
```

**注意**: `order/` 和 `trade/` 测试需要配置有效的 API 凭证和 Proxy Wallet。
