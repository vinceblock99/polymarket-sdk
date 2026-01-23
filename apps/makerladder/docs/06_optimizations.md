# Maker Ladder 策略 - 设计优化

> 根据评审反馈的调整说明

---

## 1. Merge 策略优化 (批量 Merge)

### 1.1 问题背景

Gasless Merge 操作有次数限制（rate limit），频繁调用可能触发限流。原设计中每次配平就立即 Merge，在高频交易场景下不可行。

### 1.2 优化方案

新增 `merge_threshold` 参数，当持有的 Up/Down token pair 数量 >= N 时，才统一触发 Merge。

```yaml
# strategy.yaml
merge:
  # 合并阈值：当配平的 token 数量 >= 此值时才触发 Merge
  merge_threshold: 50

  # 强制合并时间：收盘前 X 秒，无论数量都执行 Merge
  force_merge_before_close: "30s"
```

### 1.3 Merge 管理器设计

```go
// internal/merge/manager.go

type MergeManager struct {
    cfg         *config.MergeConfig
    sdk         *polymarket.SDK
    position    *position.Tracker

    pendingMerge int64  // 待合并数量（已配平但未 Merge）
    lastMergeAt  time.Time
}

// CheckAndMerge 检查是否需要执行 Merge
func (m *MergeManager) CheckAndMerge(ctx context.Context, forceAll bool) error {
    mergeableSize := m.position.GetMergeableSize()

    if mergeableSize == 0 {
        return nil
    }

    // 累加待合并数量
    m.pendingMerge += mergeableSize

    // 判断是否触发 Merge
    shouldMerge := false
    reason := ""

    if forceAll {
        shouldMerge = true
        reason = "force_all (endgame)"
    } else if m.pendingMerge >= m.cfg.MergeThreshold {
        shouldMerge = true
        reason = fmt.Sprintf("threshold reached (%d >= %d)", m.pendingMerge, m.cfg.MergeThreshold)
    }

    if !shouldMerge {
        slog.Debug("merge deferred",
            "pending", m.pendingMerge,
            "threshold", m.cfg.MergeThreshold,
        )
        return nil
    }

    // 执行 Merge
    return m.executeMerge(ctx, m.pendingMerge, reason)
}

func (m *MergeManager) executeMerge(ctx context.Context, size int64, reason string) error {
    slog.Info("executing merge",
        "size", size,
        "reason", reason,
    )

    resp, err := m.sdk.Polygon.MergePositionGaslessWithTokens(
        m.marketCfg.ConditionID,
        big.NewInt(size),
        m.marketCfg.UpTokenID,
        m.marketCfg.DownTokenID,
    )
    if err != nil {
        return fmt.Errorf("merge failed: %w", err)
    }

    // 清零待合并计数
    m.pendingMerge = 0
    m.lastMergeAt = time.Now()

    // 更新持仓
    m.position.AfterMerge(size)

    slog.Info("merge completed",
        "tx_hash", resp.TxHash.Hex(),
        "size", size,
    )

    return nil
}
```

### 1.4 Merge 触发时机

```
┌─────────────────────────────────────────────────────────────────┐
│                    Merge Trigger Conditions                      │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  条件 1: 阈值触发                                                │
│          pendingMerge >= merge_threshold (e.g., 50)             │
│          → 批量 Merge                                            │
│                                                                  │
│  条件 2: 时间触发 (EndGame)                                      │
│          收盘前 force_merge_before_close 秒内                    │
│          → 强制 Merge 所有待配平的 token                         │
│                                                                  │
│  条件 3: 市场轮换触发                                            │
│          当前市场 PhaseExpired，准备切换下一个市场前             │
│          → 强制 Merge + Redeem 残余 token                        │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

---

## 2. 状态机触发机制详解

### 2.1 双驱动模式：时间 + 事件

状态转移采用 **时间驱动 + 事件驱动** 的混合模式：

```
┌─────────────────────────────────────────────────────────────────┐
│                   State Transition Triggers                      │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  时间驱动 (Time-Based):                                          │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │ INIT → OPENING                                            │   │
│  │   触发: 市场开始时间到达 (startDate)                      │   │
│  │                                                           │   │
│  │ OPENING → RUNNING                                         │   │
│  │   触发: 开盘窗口结束 (startDate + 5min)                   │   │
│  │                                                           │   │
│  │ RUNNING/HEDGING → ENDGAME                                 │   │
│  │   触发: 收盘窗口开始 (endDate - 1min)                     │   │
│  │                                                           │   │
│  │ ENDGAME → MARKET_SWITCH                                   │   │
│  │   触发: 市场结束时间到达 (endDate)                        │   │
│  └──────────────────────────────────────────────────────────┘   │
│                                                                  │
│  事件驱动 (Event-Based):                                         │
│  ┌──────────────────────────────────────────────────────────┐   │
│  │ RUNNING → HEDGING                                         │   │
│  │   触发: 订单成交，净敞口 != 0                             │   │
│  │                                                           │   │
│  │ HEDGING → RUNNING                                         │   │
│  │   触发: 对冲完成，净敞口 == 0                             │   │
│  │                                                           │   │
│  │ ANY → EMERGENCY_STOP                                      │   │
│  │   触发: 熔断条件满足                                      │   │
│  └──────────────────────────────────────────────────────────┘   │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 2.2 状态机实现

```go
// internal/strategy/state.go

type State int

const (
    StateInit State = iota
    StateOpening      // 开盘铺单 (前 5 分钟)
    StateRunning      // 正常运行 (监控，无敞口)
    StateHedging      // 对冲中 (有净敞口)
    StateEndGame      // 收盘处理 (最后 1 分钟)
    StateMarketSwitch // 市场切换
    StateStopped      // 已停止
)

// StateManager 状态管理器
type StateManager struct {
    current     State
    mu          sync.RWMutex

    // 市场时间
    startDate   time.Time
    endDate     time.Time

    // 窗口配置
    openWindow  time.Duration  // 5m
    closeWindow time.Duration  // 1m

    // 事件通道
    tradeChan   <-chan TradeEvent
}

// checkTimeBasedTransition 时间驱动的状态检查 (定时器触发)
func (sm *StateManager) checkTimeBasedTransition() State {
    now := time.Now()
    sm.mu.Lock()
    defer sm.mu.Unlock()

    switch sm.current {
    case StateInit:
        // 等待市场开始
        if !now.Before(sm.startDate) {
            sm.current = StateOpening
            slog.Info("state transition", "from", StateInit, "to", StateOpening, "trigger", "market_start")
        }

    case StateOpening:
        // 开盘窗口结束
        if now.Sub(sm.startDate) > sm.openWindow {
            sm.current = StateRunning
            slog.Info("state transition", "from", StateOpening, "to", StateRunning, "trigger", "open_window_expired")
        }

    case StateRunning, StateHedging:
        // 进入收盘窗口
        if sm.endDate.Sub(now) <= sm.closeWindow {
            sm.current = StateEndGame
            slog.Info("state transition", "to", StateEndGame, "trigger", "close_window_start")
        }

    case StateEndGame:
        // 市场结束
        if now.After(sm.endDate) {
            sm.current = StateMarketSwitch
            slog.Info("state transition", "to", StateMarketSwitch, "trigger", "market_expired")
        }
    }

    return sm.current
}

// onTradeEvent 事件驱动的状态检查 (成交事件触发)
func (sm *StateManager) onTradeEvent(event TradeEvent, netPosition int64) {
    sm.mu.Lock()
    defer sm.mu.Unlock()

    // 只在 RUNNING 或 HEDGING 状态处理
    if sm.current != StateRunning && sm.current != StateHedging {
        return
    }

    if netPosition != 0 && sm.current == StateRunning {
        sm.current = StateHedging
        slog.Info("state transition", "from", StateRunning, "to", StateHedging,
            "trigger", "trade_fill", "net_position", netPosition)
    } else if netPosition == 0 && sm.current == StateHedging {
        sm.current = StateRunning
        slog.Info("state transition", "from", StateHedging, "to", StateRunning,
            "trigger", "hedge_complete")
    }
}
```

### 2.3 主循环中的状态检查

```go
func (e *Engine) run() {
    // 时间驱动: 定时器检查
    stateTicker := time.NewTicker(1 * time.Second)
    defer stateTicker.Stop()

    for {
        select {
        case <-stateTicker.C:
            // 时间驱动的状态转换
            newState := e.stateManager.checkTimeBasedTransition()
            e.handleStateChange(newState)

        case trade := <-e.tradeChan:
            // 事件驱动的状态转换
            e.position.UpdateFromTrade(trade)
            e.stateManager.onTradeEvent(trade, e.position.GetNetPosition())

        case <-e.ctx.Done():
            return
        }
    }
}
```

---

## 3. WebSocket 订单簿的必要性分析

### 3.1 分析结论

**WebSocket 实时订单簿对本策略 不是核心依赖**，可以简化为轮询模式。

### 3.2 原因分析

| 使用场景 | WebSocket 实时数据 | 轮询 API | 结论 |
|----------|-------------------|----------|------|
| 检测订单成交 | 不需要（用 Trading API 查询） | ✓ | 轮询足够 |
| 对冲定价参考 | 可选 | ✓ (GetPrice API) | 轮询足够 |
| 市场深度分析 | 可选（高级优化） | ✓ | 初版不需要 |
| 订单状态同步 | 不需要 | ✓ (GetOrders API) | 轮询足够 |

### 3.3 简化方案

```go
// 方案 A: 纯轮询模式 (推荐初版使用)

type PricePoller struct {
    sdk         *polymarket.SDK
    pollInterval time.Duration  // e.g., 1s
}

func (p *PricePoller) Start(ctx context.Context) {
    ticker := time.NewTicker(p.pollInterval)
    defer ticker.Stop()

    for {
        select {
        case <-ticker.C:
            // 获取最新价格
            upPrice, _ := p.sdk.Trading.GetPrice(ctx, p.upTokenID, "BUY")
            downPrice, _ := p.sdk.Trading.GetPrice(ctx, p.downTokenID, "BUY")

            // 获取订单状态
            orders, _ := p.sdk.Trading.GetOpenOrders(ctx)
            p.checkOrderFills(orders)

        case <-ctx.Done():
            return
        }
    }
}
```

```go
// 方案 B: 混合模式 (后续优化时可引入)

type HybridDataSource struct {
    orderbook   *orderbook.Client  // WebSocket (可选)
    trading     *trading.Client    // HTTP API (必须)
    useWebSocket bool
}

func (h *HybridDataSource) GetBestBid(tokenID string) (decimal.Decimal, error) {
    if h.useWebSocket && h.orderbook.IsInitialized(tokenID) {
        bid, err := h.orderbook.GetBestBid(tokenID)
        if err == nil {
            return bid.Price, nil
        }
    }
    // 降级到 HTTP API
    return h.trading.GetPrice(ctx, tokenID, "BUY")
}
```

### 3.4 配置选项

```yaml
# strategy.yaml
system:
  # 数据源模式
  # - "polling": 纯轮询 (推荐初版)
  # - "websocket": WebSocket 实时数据
  # - "hybrid": 混合模式 (WebSocket + 轮询降级)
  data_source: "polling"

  # 轮询间隔 (仅 polling 模式)
  poll_interval: "1s"

  # 订单状态同步间隔
  order_sync_interval: "2s"
```

---

## 4. 市场轮次切换 (Market Rotation)

### 4.1 参考 market_rotator 实现

基于 `examples/markets/market_rotator` 的设计，实现完整的市场生命周期管理。

### 4.2 市场阶段定义

```go
// internal/market/phase.go

type MarketPhase string

const (
    PhaseWaiting  MarketPhase = "waiting"   // 未开始
    PhaseOpening  MarketPhase = "opening"   // 前 5 分钟
    PhaseTrading  MarketPhase = "trading"   // 中间阶段
    PhaseClosing  MarketPhase = "closing"   // 最后 1 分钟
    PhaseExpired  MarketPhase = "expired"   // 已结束
    PhaseResolved MarketPhase = "resolved"  // 已结算
)

func DeterminePhase(startDate, endDate time.Time, openWindow, closeWindow time.Duration) MarketPhase {
    now := time.Now()

    if now.Before(startDate) {
        return PhaseWaiting
    }
    if now.After(endDate) {
        // 需要检查是否已结算
        return PhaseExpired
    }
    if endDate.Sub(now) <= closeWindow {
        return PhaseClosing
    }
    if now.Sub(startDate) <= openWindow {
        return PhaseOpening
    }
    return PhaseTrading
}
```

### 4.3 市场轮换器

```go
// internal/market/rotator.go

type MarketRotator struct {
    sdk           *polymarket.SDK
    baseSlug      string       // e.g., "btc-updown-15m-1768747500"
    stepSeconds   int64        // 900 (15 minutes)

    currentMarket *market.Market
    nextMarket    *market.Market
}

// FindCurrentMarket 查找当前活跃市场
func (r *MarketRotator) FindCurrentMarket(ctx context.Context) (*market.Market, error) {
    // 解析 base slug
    baseEpoch, prefix, err := r.parseSlugEpoch(r.baseSlug)
    if err != nil {
        return nil, err
    }

    // 获取基础市场的结束时间
    baseMarket, err := r.sdk.Markets.GetMarketBySlug(ctx, r.baseSlug)
    if err != nil {
        return nil, fmt.Errorf("base market not found: %w", err)
    }
    baseEnd, _ := baseMarket.GetEndDate()

    // 估算当前市场偏移
    now := time.Now()
    estimate := int64(0)
    if r.stepSeconds > 0 {
        estimate = (now.Unix() - baseEnd.Unix()) / r.stepSeconds
    }

    // 在估算附近探测 (±2 偏移容错)
    offsets := []int64{estimate - 1, estimate, estimate + 1, estimate + 2}
    for _, off := range offsets {
        slug := fmt.Sprintf("%s%d", prefix, baseEpoch+(off*r.stepSeconds))

        m, err := r.sdk.Markets.GetMarketBySlug(ctx, slug)
        if err != nil {
            continue
        }

        start, end := r.getMarketWindow(m)
        if !start.IsZero() && !end.IsZero() && !now.Before(start) && now.Before(end) {
            return m, nil
        }
    }

    return nil, fmt.Errorf("current market not found")
}

// PrepareNextMarket 准备下一个市场
func (r *MarketRotator) PrepareNextMarket(ctx context.Context, currentMarket *market.Market) (*market.Market, error) {
    baseEpoch, prefix, err := r.parseSlugEpoch(currentMarket.Slug)
    if err != nil {
        return nil, err
    }

    // 下一个市场 = 当前市场 epoch + step
    nextSlug := fmt.Sprintf("%s%d", prefix, baseEpoch+r.stepSeconds)

    return r.sdk.Markets.GetMarketBySlug(ctx, nextSlug)
}

// parseSlugEpoch 解析 slug 中的时间戳
func (r *MarketRotator) parseSlugEpoch(slug string) (int64, string, error) {
    idx := strings.LastIndex(slug, "-")
    if idx <= 0 {
        return 0, "", fmt.Errorf("invalid slug: %s", slug)
    }

    prefix := slug[:idx+1]  // "btc-updown-15m-"
    suffix := slug[idx+1:]  // "1768747500"

    epoch, err := strconv.ParseInt(suffix, 10, 64)
    if err != nil {
        return 0, "", fmt.Errorf("invalid epoch in slug: %s", slug)
    }

    return epoch, prefix, nil
}
```

### 4.4 市场切换流程 (含 Redeem)

```
┌─────────────────────────────────────────────────────────────────┐
│                  Market Switch Flow                              │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  触发: 当前市场进入 PhaseExpired                                 │
│                                                                  │
│  Step 1: 清理当前市场                                            │
│  ┌────────────────────────────────────────────────────────────┐ │
│  │ 1a. 取消所有挂单                                           │ │
│  │     sdk.Trading.CancelAllOrders(ctx)                       │ │
│  │                                                            │ │
│  │ 1b. 强制 Merge 所有已配平的 token                          │ │
│  │     mergeManager.CheckAndMerge(ctx, forceAll=true)         │ │
│  │                                                            │ │
│  │ 1c. 等待市场结算 (通常几分钟后)                            │ │
│  │     wait for market.Resolved == true                        │ │
│  │                                                            │ │
│  │ 1d. Redeem 残余 token (未配平的单腿持仓)                   │ │
│  │     sdk.Polygon.RedeemPositionGasless(conditionID)         │ │
│  └────────────────────────────────────────────────────────────┘ │
│                        │                                        │
│                        ▼                                        │
│  Step 2: 切换到下一个市场                                        │
│  ┌────────────────────────────────────────────────────────────┐ │
│  │ 2a. 查找下一个市场                                         │ │
│  │     nextMarket = rotator.PrepareNextMarket(ctx, current)   │ │
│  │                                                            │ │
│  │ 2b. 更新配置                                               │ │
│  │     - market_id                                            │ │
│  │     - up_token_id                                          │ │
│  │     - down_token_id                                        │ │
│  │     - condition_id                                         │ │
│  │                                                            │ │
│  │ 2c. 重置状态                                               │ │
│  │     - 清空持仓记录                                         │ │
│  │     - 重置订单管理器                                       │ │
│  │     - 重置 Merge 计数                                      │ │
│  │                                                            │ │
│  │ 2d. 等待新市场开始                                         │ │
│  │     state = StateInit (等待 startDate)                      │ │
│  └────────────────────────────────────────────────────────────┘ │
│                        │                                        │
│                        ▼                                        │
│  Step 3: 新市场开始，进入 StateOpening                          │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 4.5 Redeem 操作

```go
// internal/market/lifecycle.go

type LifecycleManager struct {
    sdk       *polymarket.SDK
    position  *position.Tracker
    rotator   *MarketRotator
}

// HandleMarketEnd 处理市场结束
func (m *LifecycleManager) HandleMarketEnd(ctx context.Context) error {
    // 1. 取消所有挂单
    if err := m.sdk.Trading.CancelAllOrders(ctx); err != nil {
        slog.Warn("failed to cancel orders", "error", err)
    }

    // 2. 强制 Merge
    if err := m.mergeManager.CheckAndMerge(ctx, true); err != nil {
        slog.Warn("force merge failed", "error", err)
    }

    // 3. 等待市场结算
    if err := m.waitForResolution(ctx); err != nil {
        slog.Warn("wait for resolution failed", "error", err)
    }

    // 4. Redeem 残余 token
    if m.position.GetNetPosition() != 0 {
        slog.Info("redeeming residual position",
            "up", m.position.GetPosition("UP"),
            "down", m.position.GetPosition("DOWN"),
        )

        if m.marketCfg.NegRisk {
            // NegRisk 市场使用不同的 Redeem API
            amounts := []string{
                m.position.GetPosition("UP").String(),
                m.position.GetPosition("DOWN").String(),
            }
            _, err := m.sdk.Polygon.RedeemPositionGaslessNegRisk(
                m.marketCfg.ConditionID,
                amounts,
            )
            if err != nil {
                return fmt.Errorf("redeem neg risk failed: %w", err)
            }
        } else {
            // 标准市场
            _, err := m.sdk.Polygon.RedeemPositionGasless(m.marketCfg.ConditionID)
            if err != nil {
                return fmt.Errorf("redeem failed: %w", err)
            }
        }
    }

    // 5. 清理本地状态
    m.position.Reset()

    return nil
}

// waitForResolution 等待市场结算
func (m *LifecycleManager) waitForResolution(ctx context.Context) error {
    ticker := time.NewTicker(10 * time.Second)
    defer ticker.Stop()

    timeout := time.After(10 * time.Minute) // 最长等待 10 分钟

    for {
        select {
        case <-ticker.C:
            market, err := m.sdk.Markets.GetMarket(ctx, m.marketCfg.MarketID)
            if err != nil {
                continue
            }

            // 检查市场是否已结算 (Closed = true 且有 winning outcome)
            if market.Closed {
                slog.Info("market resolved", "market_id", market.ID)
                return nil
            }

        case <-timeout:
            slog.Warn("resolution timeout, proceeding anyway")
            return nil

        case <-ctx.Done():
            return ctx.Err()
        }
    }
}
```

### 4.6 配置更新

```yaml
# strategy.yaml
market:
  # 基础市场 slug (用于计算后续市场)
  base_slug: "btc-updown-15m-1768747500"

  # 市场间隔 (秒)
  step_seconds: 900  # 15 minutes

  # 当前市场配置 (启动时自动填充)
  market_id: ""
  up_token_id: ""
  down_token_id: ""
  condition_id: ""
  neg_risk: false

lifecycle:
  # 是否自动轮换到下一个市场
  auto_rotate: true

  # 市场结算等待超时
  resolution_timeout: "10m"

  # Redeem 重试次数
  redeem_retry: 3
```

---

## 5. 更新后的完整状态图

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                        Complete State Machine                                │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                              │
│                              ┌───────────┐                                   │
│                              │   INIT    │                                   │
│                              └─────┬─────┘                                   │
│                                    │ (startDate 到达)                        │
│                                    ▼                                         │
│                              ┌───────────┐                                   │
│                              │  OPENING  │ ◀──────────────────────────────┐ │
│                              └─────┬─────┘                                │ │
│                                    │ (5min 窗口结束 OR 有成交)            │ │
│                                    ▼                                      │ │
│                       ┌────────────────────────┐                          │ │
│                       │                        │                          │ │
│                       ▼                        │                          │ │
│                 ┌───────────┐           ┌───────────┐                     │ │
│  (净敞口==0) ◀──│  RUNNING  │◀──────────│  HEDGING  │◀── (净敞口!=0)      │ │
│                 └─────┬─────┘   (对冲   └───────────┘                     │ │
│                       │         完成)          │                          │ │
│                       │                        │                          │ │
│                       └────────────┬───────────┘                          │ │
│                                    │ (endDate - 1min)                     │ │
│                                    ▼                                      │ │
│                              ┌───────────┐                                │ │
│                              │  ENDGAME  │                                │ │
│                              └─────┬─────┘                                │ │
│                                    │ (endDate 到达)                       │ │
│                                    ▼                                      │ │
│                           ┌───────────────┐                               │ │
│                           │ MARKET_SWITCH │                               │ │
│                           │ (清理/Redeem) │                               │ │
│                           └───────┬───────┘                               │ │
│                                   │                                       │ │
│                                   │ (下一市场准备就绪)                    │ │
│                                   └───────────────────────────────────────┘ │
│                                                                              │
└─────────────────────────────────────────────────────────────────────────────┘
```

---

## 6. 更新后的配置文件完整示例

```yaml
# strategy.yaml (完整版)

market:
  base_slug: "btc-updown-15m-1768747500"
  step_seconds: 900
  neg_risk: false

grid:
  ladder_levels:
    - price: 0.30
      size: 10
    - price: 0.25
      size: 20
    - price: 0.20
      size: 30
    - price: 0.15
      size: 50
    - price: 0.10
      size: 100
  open_window_duration: "5m"
  initial_spread: 0.05

hedge:
  max_total_cost: 0.95
  hedge_price_decay: "linear"
  hedge_retry_interval: "60s"
  max_position_size: 1000

merge:
  merge_threshold: 50           # 批量 Merge 阈值
  force_merge_before_close: "30s"

endgame:
  close_window: "1m"
  panic_sell_threshold: 0.30

lifecycle:
  auto_rotate: true
  resolution_timeout: "10m"
  redeem_retry: 3

system:
  data_source: "polling"        # 初版使用轮询
  poll_interval: "1s"
  order_sync_interval: "2s"
  gasless_merge: true
  log_level: "info"
```

---

## 7. 总结

| 优化项 | 原设计 | 新设计 |
|--------|--------|--------|
| **Merge 策略** | 每次配平立即 Merge | 批量 Merge (threshold=50) |
| **状态触发** | 未明确 | 时间+事件双驱动 |
| **数据源** | WebSocket | 轮询模式 (简化初版) |
| **市场轮换** | 未设计 | 完整生命周期管理 + Redeem |

这些优化使策略更加健壮、可维护，并且避免了 Gasless Merge 的限流问题。

---

## 8. 未来优化计划 (Future Roadmap)

### 8.1 智能重定价 (Smart Repricing)

*   **当前痛点**: 仅基于时间衰减的价格调整，未考虑市场实时盘口深度。
*   **优化方案**:
    *   **深度感知 (Depth-Aware)**: 如果对方挂单墙 (Sell Wall) 很薄，策略可以适当激进（提高 Bid 价格）吃掉对方挂单；如果挂单墙很厚，维持 Maker 等待。
    *   **OB Imbalance**: 引入订单簿不平衡指标 `(BidQty - AskQty) / (BidQty + AskQty)`，作为价格调整的权重因子。

### 8.2 全局熔断 (Global Kill Switch)

*   **当前痛点**: 极端行情下（如单边黑天鹅），策略可能会持续对冲并不断止损，导致累积亏损过大。
*   **优化方案**:
    *   **连续亏损熔断**: 如果连续 N 次对冲操作均为亏损，暂停交易 M 分钟。
    *   **最大回撤熔断**: 单日亏损达到账户总资金 X% 时，强制平仓所有头寸并停止运行。
    *   **价格异常熔断**: 检测到市场价格在短时间内（如 1s）波动超过 20%，暂停铺单，进入 "观察模式"。

### 8.3 备用金高级管理 (Advanced Reserve Management)

*   **当前痛点**: 备用金目前仅为静态比例。
*   **优化方案**:
    *   **动态 Reserve**: 根据市场波动率动态调整备用金比例。波动率高时保留更多备用金以应对快速对冲需求；波动率低时减少备用金以提高资金利用率。
