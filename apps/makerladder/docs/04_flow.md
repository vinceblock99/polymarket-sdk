# Maker Ladder 策略 - 执行流程详解

## 1. 启动流程

### 1.1 初始化序列

```
┌─────────────────────────────────────────────────────────────────┐
│                        Startup Sequence                          │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  1. Load Config                                                  │
│     ├─ account.yaml                                              │
│     └─ strategy.yaml                                             │
│              │                                                   │
│              ▼                                                   │
│  2. Validate Config                                              │
│     ├─ Check required fields                                     │
│     ├─ Validate ranges                                           │
│     └─ Check logical consistency                                 │
│              │                                                   │
│              ▼                                                   │
│  3. Initialize SDK                                               │
│     ├─ Create L1 Signer (private key)                           │
│     ├─ Derive/Load API Credentials                              │
│     ├─ Initialize Market Client                                  │
│     ├─ Initialize OrderBook Client                               │
│     ├─ Initialize Trading Client                                 │
│     └─ Initialize Polygon Client (if gasless enabled)           │
│              │                                                   │
│              ▼                                                   │
│  4. Verify Market                                                │
│     ├─ Check market exists                                       │
│     ├─ Check market is active                                    │
│     ├─ Check accepting orders                                    │
│     └─ Get tick size & fee rate                                  │
│              │                                                   │
│              ▼                                                   │
│  5. Check Balance                                                │
│     ├─ USDC balance                                              │
│     ├─ Existing positions                                        │
│     └─ Verify sufficient funds for grid                          │
│              │                                                   │
│              ▼                                                   │
│  6. Subscribe OrderBook                                          │
│     └─ WebSocket connect (up_token_id, down_token_id)           │
│              │                                                   │
│              ▼                                                   │
│  7. Start Strategy Engine                                        │
│     └─ Enter INIT state                                          │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 1.2 启动代码示例

```go
func main() {
    ctx, cancel := signal.NotifyContext(context.Background(),
        syscall.SIGINT, syscall.SIGTERM)
    defer cancel()

    // 1. Load Config
    cfg, err := config.LoadConfig("etc/account.yaml", "etc/strategy.yaml")
    if err != nil {
        slog.Error("failed to load config", "error", err)
        os.Exit(1)
    }

    // 2. Validate Config
    if err := cfg.Validate(); err != nil {
        slog.Error("invalid config", "error", err)
        os.Exit(1)
    }

    // 3-7. Create and Start Engine
    engine, err := strategy.NewEngine(cfg)
    if err != nil {
        slog.Error("failed to create engine", "error", err)
        os.Exit(1)
    }

    if err := engine.Start(ctx); err != nil {
        slog.Error("engine error", "error", err)
        os.Exit(1)
    }

    // Wait for shutdown
    <-ctx.Done()
    engine.Stop()
}
```

---

## 2. 主循环流程

### 2.1 状态机驱动

```
┌─────────────────────────────────────────────────────────────────┐
│                        Main Loop                                 │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│    ┌────────────────────────────────────────────────────────┐   │
│    │                  for { select { ... } }                 │   │
│    ├────────────────────────────────────────────────────────┤   │
│    │                                                         │   │
│    │  case update := <-orderbook.Updates():                 │   │
│    │      │                                                  │   │
│    │      ▼                                                  │   │
│    │    processUpdate(update)                               │   │
│    │      │                                                  │   │
│    │      ├── Update local orderbook cache                  │   │
│    │      ├── Check for order fills                         │   │
│    │      └── Trigger state transitions                     │   │
│    │                                                         │   │
│    │  case <-positionSyncTicker.C:                          │   │
│    │      │                                                  │   │
│    │      ▼                                                  │   │
│    │    syncPositions()                                     │   │
│    │      │                                                  │   │
│    │      └── Sync positions from chain/API                 │   │
│    │                                                         │   │
│    │  case <-hedgeCheckTicker.C:                            │   │
│    │      │                                                  │   │
│    │      ▼                                                  │   │
│    │    checkAndHedge()                                     │   │
│    │      │                                                  │   │
│    │      ├── Check net position                            │   │
│    │      ├── Calculate hedge price                         │   │
│    │      └── Place/Reprice hedge orders                    │   │
│    │                                                         │   │
│    │  case <-endgameTicker.C:                               │   │
│    │      │                                                  │   │
│    │      ▼                                                  │   │
│    │    checkEndgame()                                      │   │
│    │      │                                                  │   │
│    │      ├── Check time to close                           │   │
│    │      └── Trigger endgame if needed                     │   │
│    │                                                         │   │
│    │  case <-ctx.Done():                                    │   │
│    │      │                                                  │   │
│    │      ▼                                                  │   │
│    │    gracefulShutdown()                                  │   │
│    │                                                         │   │
│    └────────────────────────────────────────────────────────┘   │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 2.2 状态转换逻辑

```go
func (e *Engine) checkStateTransition() {
    e.stateMu.Lock()
    defer e.stateMu.Unlock()

    switch e.state {
    case StateInit:
        // 初始化完成 -> 开盘铺单
        if e.isReady() {
            e.transitionTo(StateOpening)
            e.opening.PlaceGrid(e.ctx)
        }

    case StateOpening:
        // 铺单完成 -> 正常运行
        if e.opening.IsWindowExpired() || e.hasPosition() {
            e.transitionTo(StateRunning)
        }

    case StateRunning:
        // 检查是否需要进入对冲
        if e.position.GetNetPosition() != 0 {
            e.transitionTo(StateHedging)
        }
        // 检查是否需要进入收盘
        if e.isCloseWindow() {
            e.transitionTo(StateEndGame)
        }

    case StateHedging:
        // 对冲完成 -> 回到运行
        if e.position.IsBalanced() {
            // 触发 Merge
            e.triggerMerge()
            e.transitionTo(StateRunning)
        }
        // 检查是否需要进入收盘
        if e.isCloseWindow() {
            e.transitionTo(StateEndGame)
        }

    case StateEndGame:
        // 收盘处理完成 -> 停止
        if e.endgame.Handle(e.ctx) == nil {
            e.transitionTo(StateStopped)
        }
    }
}
```

---

## 3. 阶段 1: 开盘铺单 (Opening Grid)

### 3.1 铺单流程

```
┌─────────────────────────────────────────────────────────────────┐
│                    Opening Grid Flow                             │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Input: ladder_levels = [[0.30, 10], [0.25, 20], [0.20, 30]]   │
│                                                                  │
│  Step 1: Generate Up Side Orders                                │
│          ┌─────────────────────────────────────┐                │
│          │ BUY UP @ $0.30 x 10  (PostOnly)    │                │
│          │ BUY UP @ $0.25 x 20  (PostOnly)    │                │
│          │ BUY UP @ $0.20 x 30  (PostOnly)    │                │
│          └─────────────────────────────────────┘                │
│                        │                                        │
│                        ▼                                        │
│  Step 2: Generate Down Side Orders                              │
│          ┌─────────────────────────────────────┐                │
│          │ BUY DOWN @ $0.30 x 10  (PostOnly)  │                │
│          │ BUY DOWN @ $0.25 x 20  (PostOnly)  │                │
│          │ BUY DOWN @ $0.20 x 30  (PostOnly)  │                │
│          └─────────────────────────────────────┘                │
│                        │                                        │
│                        ▼                                        │
│  Step 3: Spread Safety Check                                    │
│          For each pair (upPrice, downPrice):                    │
│            Assert: upPrice + downPrice <= 1 - initialSpread     │
│                        │                                        │
│                        ▼                                        │
│  Step 4: Batch Submit (up to 15 orders per request)             │
│          sdk.Trading.CreateOrders(ctx, orders)                  │
│                        │                                        │
│                        ▼                                        │
│  Step 5: Track Pending Orders                                   │
│          orderManager.Track(responses)                          │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 3.2 订单生成代码

```go
func (m *OpeningManager) PlaceGrid(ctx context.Context) error {
    // 生成 Up 侧订单
    upOrders := order.GenerateLadderOrders(
        m.cfg.LadderLevels,
        "BUY",
        m.marketCfg.UpTokenID,
        nil, // 无价格调整
    )

    // 生成 Down 侧订单
    downOrders := order.GenerateLadderOrders(
        m.cfg.LadderLevels,
        "BUY",
        m.marketCfg.DownTokenID,
        nil,
    )

    // 价差安全检查
    for i := 0; i < len(upOrders); i++ {
        if upOrders[i].Price.Add(downOrders[i].Price).
            GreaterThan(decimal.NewFromFloat(1.0 - m.cfg.InitialSpread)) {
            return fmt.Errorf("spread violation at level %d", i)
        }
    }

    // 批量提交
    allOrders := append(upOrders, downOrders...)
    responses, err := m.sdk.Trading.CreateOrders(ctx, allOrders)
    if err != nil {
        return err
    }

    // 跟踪订单
    m.orderMgr.TrackOrders(responses, order.PurposeGrid)
    m.startTime = time.Now()

    slog.Info("grid placed",
        "up_orders", len(upOrders),
        "down_orders", len(downOrders),
    )

    return nil
}
```

---

## 4. 阶段 2: 动态平衡 (Dynamic Balancing)

### 4.1 成交检测与触发

```
┌─────────────────────────────────────────────────────────────────┐
│                   Trade Detection Flow                           │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  WebSocket Event: price_change                                  │
│         │                                                        │
│         ▼                                                        │
│  Check Our Orders Status                                         │
│         │                                                        │
│         ├── Order Partially Filled?                              │
│         │         │                                              │
│         │         ▼                                              │
│         │   Update Position Tracker                              │
│         │   position.UpdateFromTrade(side, size, price)         │
│         │                                                        │
│         └── Order Fully Filled?                                  │
│                   │                                              │
│                   ▼                                              │
│           Remove from Active Orders                              │
│           Check Net Position                                     │
│                   │                                              │
│                   ▼                                              │
│           ┌───────────────────┐                                  │
│           │ Net Position != 0 │                                  │
│           └─────────┬─────────┘                                  │
│                     │ Yes                                        │
│                     ▼                                            │
│           Trigger Hedge Flow                                     │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 4.2 对冲流程 (Optimistic Hedge)

优化点：采用 **乐观对冲 (Optimistic Hedge)** 机制。优先利用备用资金 (Reserve) 下单，然后再撤销旧单回收资金。减少 RTT 延迟。

```
┌─────────────────────────────────────────────────────────────────┐
│                      Hedge Flow                                  │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Trigger: Up @ $0.30 filled (10 shares)                         │
│           Net Position = +10 (Long Up)                          │
│                                                                  │
│  Step 1: Check Reserve Capital                                   │
│          ┌──────────────────────────────────────────┐           │
│          │ Have enough reserve USDC for hedge?      │           │
│          │ Yes -> Proceed to Step 2                 │           │
│          │ No  -> Proceed to Step 1b (Cancel First) │           │
│          └──────────────────────────────────────────┘           │
│                        │                                        │
│                        ▼                                        │
│  Step 2: Place Hedge Orders (Optimistic)                         │
│          ┌──────────────────────────────────────────┐           │
│          │ Calculate hedge parameters               │           │
│          │ Place Hedge Orders immediately           │           │
│          │ sdk.Trading.CreateOrders(ctx, hedgeOrders)           │
│          └──────────────────────────────────────────┘           │
│                        │                                        │
│                        ▼                                        │
│  Step 3: Cancel Opposite Grid Orders                             │
│          ┌──────────────────────────────────────────┐           │
│          │ Cancel all Down side grid orders         │           │
│          │ (Recycle funds back to reserve)          │           │
│          └──────────────────────────────────────────┘           │
│                        │                                        │
│                        ▼                                        │
│  Step 4: Monitor & Reprice                                       │
│          ┌──────────────────────────────────────────┐           │
│          │ If not filled after hedge_retry_interval │           │
│          │   → Reprice orders (move up)             │           │
│          └──────────────────────────────────────────┘           │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 4.3 时间驱动的价格调整

```
┌─────────────────────────────────────────────────────────────────┐
│               Time-Based Repricing                               │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Timeline (15 min market, max hedge price = $0.65):             │
│                                                                  │
│  T+0 (entry)     T+3min       T+6min       T+9min      T+12min  │
│      │             │            │            │            │      │
│      ▼             ▼            ▼            ▼            ▼      │
│   ┌──────┐     ┌──────┐     ┌──────┐     ┌──────┐     ┌──────┐ │
│   │$0.50 │ --> │$0.55 │ --> │$0.58 │ --> │$0.62 │ --> │$0.65 │ │
│   │$0.55 │     │$0.58 │     │$0.60 │     │$0.64 │     │      │ │
│   │$0.60 │     │$0.60 │     │$0.62 │     │      │     │      │ │
│   └──────┘     └──────┘     └──────┘     └──────┘     └──────┘ │
│                                                                  │
│  逻辑:                                                           │
│  - 初期: 挂低价单追求高利润                                       │
│  - 中期: 逐步上移价格追求成交                                     │
│  - 后期: 逼近盈亏平衡点，只求配平                                 │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 4.4 对冲代码示例

```go
func (m *HedgeManager) CheckAndHedge(ctx context.Context) (bool, error) {
    net := m.position.GetNetPosition()
    if net == 0 {
        return false, nil // 已平衡
    }

    // 1. 计算对冲参数
    var hedgeSide, hedgeTokenID string
    var entryPrice decimal.Decimal

    if net > 0 {
        hedgeSide = "DOWN"
        hedgeTokenID = m.marketCfg.DownTokenID
        entryPrice = m.position.GetAvgPrice("UP")
    } else {
        hedgeSide = "UP"
        hedgeTokenID = m.marketCfg.UpTokenID
        entryPrice = m.position.GetAvgPrice("DOWN")
        net = -net
    }

    // 2. 生成对冲订单
    remainingTime, _ := m.getTimeToClose()
    hedgeOrders := order.GenerateHedgeLadder(
        entryPrice,
        decimal.NewFromFloat(m.cfg.MaxTotalCost),
        net,
        remainingTime,
        "BUY",
        hedgeTokenID,
    )

    // 3. 乐观对冲：先尝试直接下单
    if m.balanceMgr.HasSufficientReserve(hedgeOrders) {
        // 直接下单
        responses, err := m.sdk.Trading.CreateOrders(ctx, hedgeOrders)
        if err == nil {
            m.hedgeOrders = m.orderMgr.TrackOrders(responses, order.PurposeHedge)
            // 异步撤销旧单
            go m.cancelOppositeGridOrders(context.Background(), hedgeSide)
            return true, nil
        }
        // 如果失败（可能余额不足），回退到保守模式
    }

    // 4. 保守模式：先撤后下
    oppositeSide := "UP"
    if hedgeSide == "UP" { oppositeSide = "DOWN" }
    m.cancelOppositeGridOrders(ctx, oppositeSide)

    responses, err := m.sdk.Trading.CreateOrders(ctx, hedgeOrders)
    if err != nil {
        return false, err
    }
    m.hedgeOrders = m.orderMgr.TrackOrders(responses, order.PurposeHedge)

    return true, nil
}
```

---

## 5. 阶段 3: 循环做市 (Merge & Recycle)

### 5.1 Merge 触发流程 (Async/Batch)

优化点：引入 **异步 Merge Worker** 和 **批量合并** 机制。

```
┌─────────────────────────────────────────────────────────────────┐
│                    Merge & Recycle Flow                          │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Trigger: Hedge orders filled                                    │
│           Net Position = 0 (Balanced)                            │
│                                                                  │
│  Step 1: Calculate Mergeable Size                                │
│          mergeSize = min(upPosition, downPosition)              │
│                        │                                        │
│                        ▼                                        │
│  Step 2: Dispatch to Merge Worker (Non-blocking)                 │
│          ┌──────────────────────────────────────────┐           │
│          │ mergeChan <- MergeRequest{               │           │
│          │    Size: mergeSize,                      │           │
│          │    ConditionID: ...                      │           │
│          │ }                                        │           │
│          └──────────────────────────────────────────┘           │
│                        │                                        │
│                        ▼                                        │
│  Step 3: Update Local State Immediately                          │
│          position.MarkPendingMerge(mergeSize)                   │
│          // Up/Down positions logically reduced for strategy    │
│                        │                                        │
│                        ▼                                        │
│  Step 4: Recycle Logic (Immediate)                               │
│          ┌──────────────────────────────────────────┐           │
│          │ if isInOpenWindow():                     │           │
│          │     PlaceGrid()  // 重新铺单              │           │
│          └──────────────────────────────────────────┘           │
│                                                                  │
│  --- Async Worker Side ---                                       │
│  Step 5: Accumulate & Batch                                      │
│          Wait until size >= Threshold OR TimeTicker              │
│                        │                                        │
│                        ▼                                        │
│  Step 6: Execute Gasless Merge                                   │
│          sdk.Polygon.MergePositionGaslessWithTokens(...)        │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 5.2 Merge 代码示例

```go
func (e *Engine) triggerMerge() {
    mergeSize := e.position.GetMergeableSize()
    if mergeSize == 0 {
        return
    }

    // 发送到异步 Worker
    select {
    case e.mergeChan <- MergeRequest{Size: mergeSize}:
        slog.Info("merge request queued", "size", mergeSize)
    default:
        slog.Warn("merge channel full, retrying later")
    }

    // 逻辑上扣除持仓，允许策略继续
    e.position.MarkPendingMerge(mergeSize)

    // 检查是否可以重新铺单
    if !e.opening.IsWindowExpired() {
        e.opening.PlaceGrid(e.ctx)
    }
}
```

---

## 6. 阶段 4: 收盘决断 (EndGame)

### 6.1 收盘处理流程

```
┌─────────────────────────────────────────────────────────────────┐
│                     EndGame Flow                                 │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Trigger: Time to close <= close_window (1 min)                 │
│                                                                  │
│  Step 1: Cancel All Pending Orders                               │
│          sdk.Trading.CancelAllOrders(ctx)                       │
│                        │                                        │
│                        ▼                                        │
│  Step 2: Check Net Position                                      │
│                        │                                        │
│          ┌─────────────┴─────────────┐                          │
│          ▼                           ▼                          │
│     Net == 0                    Net != 0                        │
│     (Balanced)                  (Imbalanced)                    │
│          │                           │                          │
│          ▼                           ▼                          │
│    Do Nothing              Step 3: Evaluate Position            │
│    (All profit             ┌────────────────────────┐           │
│     captured)              │ Get current price of   │           │
│                            │ the side we're holding │           │
│                            └───────────┬────────────┘           │
│                                        │                        │
│                         ┌──────────────┴──────────────┐         │
│                         ▼                             ▼         │
│                   price <= 0.30              price > 0.30       │
│                   (Losing)                   (Winning)          │
│                         │                             │         │
│                         ▼                             ▼         │
│              Step 4a: Panic Sell          Step 4b: Sell or Hold │
│              ┌──────────────────┐        ┌──────────────────┐   │
│              │ Market sell to   │        │ If price > entry │   │
│              │ recover residual │        │   → Sell for     │   │
│              │ value            │        │     profit       │   │
│              └──────────────────┘        │ Else             │   │
│                                          │   → Hold to      │   │
│                                          │     expiry       │   │
│                                          └──────────────────┘   │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 6.2 收盘代码示例

```go
func (h *EndGameHandler) Handle(ctx context.Context) error {
    // 取消所有挂单
    if err := h.sdk.Trading.CancelAllOrders(ctx); err != nil {
        slog.Warn("failed to cancel orders", "error", err)
    }

    net := h.position.GetNetPosition()
    if net == 0 {
        slog.Info("endgame: position balanced, no action needed")
        return nil
    }

    // 确定持仓方向
    var side, tokenID string
    var size int64
    if net > 0 {
        side = "UP"
        tokenID = h.marketCfg.UpTokenID
        size = net
    } else {
        side = "DOWN"
        tokenID = h.marketCfg.DownTokenID
        size = -net
    }

    // 获取当前价格
    bbo, err := h.sdk.OrderBook.GetBBO(tokenID)
    if err != nil {
        return fmt.Errorf("failed to get price: %w", err)
    }

    currentPrice := bbo.BestBid.Price

    // 判断是否恐慌卖出
    if h.shouldPanicSell(currentPrice) {
        slog.Warn("endgame: panic sell triggered",
            "side", side,
            "size", size,
            "price", currentPrice,
        )
        return h.forceLiquidate(ctx, tokenID, size)
    }

    // 获取入场价
    entryPrice := h.position.GetAvgPrice(side)

    // 如果有利润，卖出
    if currentPrice.GreaterThan(entryPrice) {
        slog.Info("endgame: selling for profit",
            "side", side,
            "size", size,
            "entry", entryPrice,
            "current", currentPrice,
        )
        return h.sellPosition(ctx, tokenID, size, currentPrice)
    }

    // 否则持有到期
    slog.Info("endgame: holding to expiry",
        "side", side,
        "size", size,
        "entry", entryPrice,
        "current", currentPrice,
    )
    return nil
}

func (h *EndGameHandler) forceLiquidate(ctx context.Context, tokenID string, size int64) error {
    // 以市价卖出 (FAK: Fill And Kill)
    order := &trading.CreateOrderRequest{
        TokenID: tokenID,
        Side:    "SELL",
        Price:   decimal.NewFromFloat(0.01), // 最低价保证成交
        Size:    decimal.NewFromInt(size),
        Type:    "FAK",
    }

    _, err := h.sdk.Trading.CreateOrder(ctx, order)
    return err
}
```

---

## 7. 优雅关闭

```
┌─────────────────────────────────────────────────────────────────┐
│                   Graceful Shutdown                              │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Signal: SIGINT / SIGTERM                                        │
│                        │                                        │
│                        ▼                                        │
│  Step 1: Stop Accepting New Operations                           │
│          cancel() // context cancellation                        │
│                        │                                        │
│                        ▼                                        │
│  Step 2: Cancel All Pending Orders                               │
│          sdk.Trading.CancelAllOrders(ctx)                       │
│                        │                                        │
│                        ▼                                        │
│  Step 3: Wait for Goroutines                                     │
│          wg.Wait()                                               │
│                        │                                        │
│                        ▼                                        │
│  Step 4: Close SDK Connections                                   │
│          sdk.Close()                                             │
│                        │                                        │
│                        ▼                                        │
│  Step 5: Log Final State                                         │
│          ┌──────────────────────────────────────────┐           │
│          │ Position: Up=X, Down=Y, Net=Z           │           │
│          │ PnL: $X.XX                               │           │
│          │ Trades: N                                │           │
│          └──────────────────────────────────────────┘           │
│                        │                                        │
│                        ▼                                        │
│  Exit                                                            │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

---

## 8. 完整时序图

```
Time    Strategy         OrderBook        Trading API      Polygon
─────────────────────────────────────────────────────────────────────
T0      Start Engine
        │
T1      Subscribe ───────────────▶ Connect WS
        │                        │
T2      PlaceGrid ─────────────────────────▶ CreateOrders
        │                        │              │
        │                        │              ▼
        │                        │         Orders Placed
        │                        │
T3      │◀────────── book ───────┤
        │     (snapshot)         │
        │                        │
T4      │◀───── price_change ────┤
        │   (Up order filled)    │
        │                        │
T5      CheckAndHedge            │
        │                        │
T6      CancelOrders ─────────────────────▶ Cancel Down grid
        │                        │
T7      PlaceHedgeOrders ─────────────────▶ CreateOrders (hedge)
        │                        │
T8      │◀───── price_change ────┤
        │  (Hedge order filled)  │
        │                        │
T9      TriggerMerge ──────────────────────────────────▶ MergeGasless
        │                        │                           │
        │                        │                           ▼
T10     │◀──────────────────────────────────────────── TxHash
        │                        │
T11     PlaceGrid (recycle) ──────────────▶ CreateOrders
        │                        │
...     │    (repeat cycle)      │
        │                        │
Tn-1    │◀───── (close window) ──┤
        │                        │
Tn      HandleEndGame            │
        │                        │
Tn+1    CancelAllOrders ─────────────────▶ CancelAll
        │                        │
Tn+2    [Evaluate & Exit]        │
```

---

## 9. 下一步

- [05_risk.md](./05_risk.md) - 风控机制
