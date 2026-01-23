# Makerladder WebSocket 重构方案

## 一、背景

### 当前问题
1. **数据错误**：REST API 返回的交易数据有严重错误
2. **数据延迟**：每 1 秒轮询一次，最坏情况延迟可达 1 秒
3. **对冲延迟**：成交后到触发对冲有明显延迟

### 目标
将所有数据同步从 REST API 轮询改为 WebSocket 推送，实现：
- 实时成交通知，立即触发对冲
- 准确的成交数据
- 实时的订单状态更新

## 二、WebSocket 数据源分析

### User Channel 消息类型

#### Order 事件
| 事件类型 | 触发时机 | 关键字段 |
|---------|---------|---------|
| PLACEMENT | 订单创建 | order_id, token_id, side, price, original_size |
| UPDATE | 订单成交/部分成交 | original_size, size_matched, associate_trades |
| CANCELLATION | 订单取消 | order_id |

**字段说明：**
- `original_size`: 订单的**原始下单数量**，创建后不变
- `size_matched`: 订单的**累计成交数量**，每次成交后累加
- 剩余挂单数量 = `original_size - size_matched`
- 本次成交增量 = 新 `size_matched` - 旧 `size_matched`

#### Trade 事件
| 状态 | 含义 | 处理方式 |
|------|------|---------|
| MATCHED | 交易匹配 | ✅ 更新 MATCHED 仓位 (用于 hedge 计算) |
| MINED | 交易上链 | ✅ 更新 MINED 仓位 (用于 merge 计算) |
| CONFIRMED | 最终确认 | ⚠️ 可忽略 |
| FAILED | 执行失败 | ✅ 需要处理异常 |

### 💡 关键：MATCHED vs MINED 仓位区分

| 仓位类型 | 更新时机 | 用途 | 延迟 |
|---------|---------|------|------|
| **MATCHED 仓位** | Trade MATCHED 事件 | Hedge 计算 (GetNetPosition) | 实时 |
| **MINED 仓位** | Trade MINED 事件 | Merge 计算 (MergeableSize) | ~15 秒 |

**原因**：
- MATCHED 表示订单撮合成功，但 token 尚未上链
- MINED 表示交易已上链确认，token 可用于 merge 操作
- Merge 需要链上 token，所以必须使用 MINED 仓位计算

**Position Tracker 结构**：
```go
type Tracker struct {
    // MATCHED 仓位 (用于 hedge)
    upSize   int64
    downSize int64

    // MINED 仓位 (用于 merge)
    minedUpSize   int64
    minedDownSize int64
}

// 可合并数量 = min(minedUpSize, minedDownSize)
func (t *Tracker) MergeableSize() int64
```

### ⚠️ 关键：Maker vs Taker 数据准确性

| 交易类型 | Trade 消息数据 | 正确数据来源 |
|---------|---------------|-------------|
| **Taker** | ✅ Price/Size 准确 | 直接使用 Trade MATCHED |
| **Maker** | ❌ Price/Size 是对手方视角 | 使用 Order UPDATE 的 `price` 和 `size_matched` |

**原因**：Maker 成交时，Trade 消息的 price = 1 - 实际成交价，size = 对手方数量

### Maker/Taker 判断逻辑 (已验证 2026-01-23)

**通过 Trade 消息字段判断**：
```go
type TradeMessage struct {
    TakerOrderID string           // Taker 的订单 ID
    MakerOrders  []MakerOrderInfo // Maker 订单列表
}
```

| 条件 | 结论 | 处理方式 |
|------|------|---------|
| `TakerOrderID` 是我们的订单 | 我们是 **Taker** | 使用 Trade 数据 |
| `MakerOrders` 中有我们的订单 | 我们是 **Maker** | 忽略，等 Order UPDATE |

**实测验证**：
```
下单 OrderID:     0xf7e103bfa7482764cb4c8712ced38e6cbc2041614ac1fd81c2d76dd44dcb25b3
Trade TakerOrderID: 0xf7e103bfa7482764cb4c8712ced38e6cbc2041614ac1fd81c2d76dd44dcb25b3
结果: PASS - TakerOrderID == 下单 OrderID
```

**策略中的典型场景**：
- 网格单 (PostOnly) → 一定是 **Maker**
- 对冲单 → 可能是 Maker 或 Taker，取决于价格和市场状态

## 三、重构架构

### 数据流设计

```
┌─────────────────────────────────────────────────────────────────────┐
│                         WebSocket User Channel                       │
└───────────────────────────────┬─────────────────────────────────────┘
                                │
        ┌───────────────────────┼───────────────────────┐
        │                       │                       │
        ▼                       ▼                       ▼
┌───────────────┐       ┌───────────────┐       ┌───────────────┐
│ Order Event   │       │ Trade MATCHED │       │ Trade MINED   │
│ PLACEMENT     │       │               │       │               │
│ UPDATE        │       │               │       │               │
│ CANCELLATION  │       │               │       │               │
└───────┬───────┘       └───────┬───────┘       └───────┬───────┘
        │                       │                       │
        ▼                       ▼                       ▼
┌───────────────┐       ┌───────────────┐       ┌───────────────┐
│ OrderManager  │       │ FillTracker   │       │ FillTracker   │
│ - 更新订单状态 │       │ - Maker/Taker │       │ - onMined回调 │
│ - 追踪成交    │       │   数据合并    │       │               │
└───────┬───────┘       └───────┬───────┘       └───────┬───────┘
        │                       │                       │
        │                       ▼                       ▼
        │               ┌───────────────┐       ┌───────────────┐
        │               │ Position      │       │ Position      │
        │               │ ApplyTrade()  │       │ ApplyMined()  │
        │               │ (MATCHED仓位) │       │ (MINED仓位)   │
        │               └───────┬───────┘       └───────┬───────┘
        │                       │                       │
        │                       ▼                       ▼
        │               ┌───────────────┐       ┌───────────────┐
        │               │ Engine        │       │ MergeManager  │
        │               │ - 状态转换    │       │ - QueueMerge  │
        │               │ - 触发对冲    │       │ (用MINED计算) │
        └───────────────┤ (用MATCHED)   │       │               │
                        └───────────────┘       └───────────────┘
```

### 组件职责

#### 1. TradeWatcher (新增)
**文件**: `internal/trade/watcher.go`

职责：
- 管理 WebSocket 连接
- 订阅 User Channel
- 分发消息到对应处理器
- 处理断连重连

#### 2. FillTracker (新增)
**文件**: `internal/trade/tracker.go`

职责：
- 合并 Maker/Taker 成交数据
- 提供统一的 Fill 结构
- 防止重复处理

#### 3. OrderManager (修改)
**文件**: `internal/order/manager.go`

修改：
- 新增 `HandleOrderEvent()` 处理 WS 推送
- 移除 REST API 轮询逻辑
- 保留下单时的 Purpose 记录

#### 4. PositionTracker (修改)
**文件**: `internal/position/tracker.go`

修改：
- 新增 `minedUpSize`/`minedDownSize` 字段 (MINED 仓位)
- 新增 `ApplyMinedTrade()` 方法处理 MINED 事件
- 新增 `MergeableSize()` 方法计算可合并数量 (基于 MINED 仓位)
- `ApplyTrade()` 更新 MATCHED 仓位 (用于 hedge)
- 保留 `SyncFromBalances()` 用于关键节点校验 (同步 MINED 仓位)

#### 5. Engine (修改)
**文件**: `internal/strategy/engine.go`

修改：
- 初始化 TradeWatcher
- 移除 `syncTrades()` 和 `syncOrders()` 轮询
- 修改 `syncPositions()` 为仅在关键节点触发
- 新增 WS 断连处理

## 四、详细设计

### 4.1 统一成交结构

```go
// internal/trade/types.go

type Fill struct {
    ID        string          // trade_id 或 order_id
    OrderID   string          // 关联的订单 ID
    TradeID   string          // 关联的交易 ID (可能为空)
    Outcome   string          // "UP" 或 "DOWN"
    Side      string          // "BUY" 或 "SELL"
    Price     decimal.Decimal // 成交价格
    Size      int64           // 成交数量
    IsMaker   bool            // 是否为 Maker
    Timestamp time.Time
}
```

### 4.2 Maker/Taker 成交处理逻辑

```go
// internal/trade/tracker.go

type FillTracker struct {
    mu sync.Mutex

    // 订单的已处理成交量，用于计算增量
    // size_matched 是累计值，需要记录上次值来计算本次增量
    orderFilled map[string]int64  // orderID -> 上次处理时的 size_matched

    // 已处理的 trade ID，防止重复
    processedTrades map[string]bool

    // 成交回调
    onFill func(Fill)
}

// 处理 Order UPDATE 事件 (Maker 成交)
// 注意：size_matched 是累计成交量，不是本次成交量
func (t *FillTracker) HandleOrderUpdate(msg *OrderMessage) {
    t.mu.Lock()
    defer t.mu.Unlock()

    // size_matched: 累计成交量 (例如: 0 -> 5 -> 10 -> 15)
    newMatched := parseSize(msg.SizeMatched)
    prevMatched := t.orderFilled[msg.ID]  // 上次处理时的累计值

    if newMatched > prevMatched {
        // 计算本次成交增量
        // 例如: 累计从 5 变成 10，则本次成交 = 10 - 5 = 5
        delta := newMatched - prevMatched
        t.orderFilled[msg.ID] = newMatched  // 更新为新的累计值

        fill := Fill{
            ID:        msg.ID,
            OrderID:   msg.ID,
            Outcome:   normalizeOutcome(msg.AssetID),
            Side:      msg.Side,
            Price:     parsePrice(msg.Price),  // Order 价格是准确的
            Size:      delta,                   // 使用增量，不是累计值
            IsMaker:   true,
            Timestamp: parseTimestamp(msg.Timestamp),
        }

        // 标记关联的 trades 为已处理，防止 Taker 逻辑重复处理
        for _, tradeID := range msg.AssociateTrades {
            t.processedTrades[tradeID] = true
        }

        t.onFill(fill)
    }
}

// 处理 Trade MATCHED 事件 (可能是 Taker)
func (t *FillTracker) HandleTradeMatched(msg *TradeMessage) {
    t.mu.Lock()
    defer t.mu.Unlock()

    // 如果已通过 Order UPDATE 处理，跳过
    if t.processedTrades[msg.ID] {
        return
    }
    t.processedTrades[msg.ID] = true

    // Taker 成交，直接使用 Trade 数据
    fill := Fill{
        ID:        msg.ID,
        TradeID:   msg.ID,
        Outcome:   normalizeOutcome(msg.AssetID),
        Side:      msg.Side,
        Price:     parsePrice(msg.Price),
        Size:      parseSize(msg.Size),
        IsMaker:   false,
        Timestamp: parseTimestamp(msg.Timestamp),
    }

    t.onFill(fill)
}
```

### 4.3 OrderManager WS 事件处理

```go
// internal/order/manager.go

// 处理 Order PLACEMENT 事件
// original_size: 订单的原始下单数量
func (m *Manager) HandleOrderPlacement(msg *OrderMessage) {
    m.mu.Lock()
    defer m.mu.Unlock()

    // 查找本地 pending order 以获取 Purpose
    purpose := m.getPendingPurpose(msg.ID)

    // 使用 original_size 作为初始挂单数量
    m.active[msg.ID] = &ActiveOrder{
        OrderID:      msg.ID,
        TokenID:      msg.AssetID,
        Side:         msg.Side,
        Price:        parsePrice(msg.Price),
        OriginalSize: parseSize(msg.OriginalSize),  // 原始下单量
        Size:         parseSize(msg.OriginalSize),  // 当前挂单量 = 原始量
        Status:       "LIVE",
        Purpose:      purpose,
        CreatedAt:    time.Now(),
    }
}

// 处理 Order UPDATE 事件
// original_size: 订单的原始下单数量 (不变)
// size_matched: 累计成交数量
// 剩余挂单量 = original_size - size_matched
func (m *Manager) HandleOrderUpdate(msg *OrderMessage) {
    m.mu.Lock()
    defer m.mu.Unlock()

    if order, ok := m.active[msg.ID]; ok {
        matched := parseSize(msg.SizeMatched)    // 累计成交量
        original := parseSize(msg.OriginalSize)  // 原始下单量

        if matched >= original {
            // 完全成交 (累计成交 >= 原始下单)，移除订单
            delete(m.active, msg.ID)
        } else {
            // 部分成交，更新剩余挂单数量
            // 剩余 = 原始下单量 - 累计成交量
            order.Size = decimal.NewFromInt(original - matched)
        }
    }
}

// 处理 Order CANCELLATION 事件
func (m *Manager) HandleOrderCancellation(msg *OrderMessage) {
    m.mu.Lock()
    defer m.mu.Unlock()

    delete(m.active, msg.ID)
}
```

### 4.4 断连处理策略

```go
// internal/trade/watcher.go

type Watcher struct {
    userClient *websocket.UserClient

    // 重连配置
    maxRetries    int           // 最大重试次数，默认 5
    retryInterval time.Duration // 重试间隔，默认 5s，指数退避

    // 回调
    onFill       func(Fill)
    onOrder      func(*OrderMessage)
    onDisconnect func()  // 断连且重连失败时调用
}

func (w *Watcher) handleDisconnect() {
    for i := 0; i < w.maxRetries; i++ {
        delay := w.retryInterval * time.Duration(1<<i) // 指数退避
        time.Sleep(delay)

        if err := w.reconnect(); err == nil {
            logger.Info("[watcher] reconnected successfully")
            return
        }

        logger.Warn("[watcher] reconnect failed", "attempt", i+1, "max", w.maxRetries)
    }

    // 重连失败，通知 Engine
    logger.Error("[watcher] all reconnect attempts failed, notifying engine")
    w.onDisconnect()
}
```

```go
// internal/strategy/engine.go

func (e *Engine) handleWSDisconnect() {
    logger.Error("[engine] WebSocket disconnected, entering STOP state")

    // 1. 撤销所有订单
    e.cancelAllOrders()

    // 2. 切换到 STOP 状态
    e.transitionTo(StateStopped)

    // 3. 发送告警 (可选)
    e.alertManager.Send("WebSocket 断连，策略已停止，请人工介入")
}
```

### 4.5 关键节点的仓位校验

移除定时轮询，改为在以下时机触发链上余额校验：

1. **状态切换前**：进入 ENDGAME、MARKET_SWITCH 前
2. **对冲完成后**：净仓位归零时
3. **市场切换后**：新市场订阅成功后

```go
// internal/strategy/engine.go

func (e *Engine) transitionTo(newState State) {
    // 关键状态切换前校验仓位
    if newState == StateEndGame || newState == StateMarketSwitch {
        if err := e.verifyPositions(); err != nil {
            logger.Error("[engine] position verification failed", "error", err)
            // 可选：进入 STOP 状态
        }
    }

    e.state = newState
    e.onStateEnter(newState)
}

func (e *Engine) verifyPositions() error {
    // 查询链上余额
    balances, err := e.sdk.Trading.GetBalances(e.market.ConditionID)
    if err != nil {
        return err
    }

    // 与本地仓位对比
    localUp := e.position.UpSize()
    localDown := e.position.DownSize()

    if abs(balances.Up - localUp) > 1 || abs(balances.Down - localDown) > 1 {
        logger.Warn("[engine] position mismatch detected",
            "local_up", localUp, "chain_up", balances.Up,
            "local_down", localDown, "chain_down", balances.Down)

        // 以链上数据为准进行校正
        e.position.SyncFromBalances(balances.Up, balances.Down)
    }

    return nil
}
```

## 五、文件变更清单

### 新增文件
```
internal/trade/
├── types.go      # Fill 结构、WatcherConfig
├── tracker.go    # FillTracker - Maker/Taker 成交合并
└── watcher.go    # Watcher - WebSocket 订阅管理
```

### 修改文件
```
internal/strategy/engine.go
├── 新增 tradeWatcher 初始化
├── 新增 handleWSDisconnect()
├── 移除 syncTrades() 轮询逻辑
├── 移除 syncOrders() 轮询逻辑
├── 修改 syncPositions() 为按需触发
└── 移除 tradeTicker, orderTicker

internal/order/manager.go
├── 新增 HandleOrderPlacement()
├── 新增 HandleOrderUpdate()
├── 新增 HandleOrderCancellation()
└── 新增 pendingPurpose 映射

internal/position/tracker.go
├── 新增 minedUpSize/minedDownSize 字段
├── 新增 ApplyMinedTrade() 方法
├── 新增 MergeableSize() 方法
├── 新增 ReduceMinedBoth() 方法
├── 修改 SyncFromBalances() 同步 MINED 仓位
├── 修改 ReduceBoth() 同时减少 MINED 仓位
└── 修改 Reset() 清空 MINED 仓位

internal/config/types.go
├── 新增 WebSocket 配置项
└── 移除/标记废弃轮询间隔配置
```

### 配置变更
```yaml
# etc/strategy.yaml

system:
  # 新增
  websocket:
    enabled: true
    max_reconnect_retries: 5
    reconnect_interval: "5s"

  # 废弃 (保留但不再使用)
  # poll_interval: "1s"
```

## 六、实现步骤

### Phase 1: 基础设施 (internal/trade/)
1. 创建 `types.go` - 定义 Fill、WatcherConfig
2. 创建 `tracker.go` - 实现 FillTracker
3. 创建 `watcher.go` - 实现 Watcher

### Phase 2: OrderManager 改造
1. 新增 WS 事件处理方法
2. 新增 pendingPurpose 映射
3. 保留现有下单逻辑

### Phase 3: Engine 集成
1. 初始化 TradeWatcher
2. 实现 Fill 回调
3. 实现断连处理
4. 移除轮询逻辑

### Phase 4: 测试与验证
1. 单元测试 FillTracker
2. 集成测试 Watcher
3. 端到端测试完整流程

## 七、风险与缓解

| 风险 | 影响 | 缓解措施 |
|------|------|---------|
| WS 消息丢失 | 仓位不一致 | 关键节点链上校验 |
| 重连期间遗漏消息 | 状态不同步 | 重连后触发一次全量同步 |
| Order UPDATE 晚于 Trade MATCHED | 重复处理 | FillTracker 去重机制 |
| 网络不稳定频繁断连 | 策略频繁停止 | 合理的重连策略 + 告警 |

## 八、回滚方案

如需回滚，可通过配置切换：
```yaml
system:
  websocket:
    enabled: false  # 禁用 WS，回退到轮询
```

**注意**：回滚仅用于紧急情况，REST API 数据不可信问题仍然存在。