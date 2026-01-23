# Maker Ladder 策略 - 风控机制

> **注意**: 此文档为风控设计规范，部分代码示例为概念演示。
> 实际风控逻辑分布在 `engine/`、`strategy/hedge.go` 和 `strategy/endgame.go` 中。

## 1. 风控概述

### 1.1 风险类型

| 风险类型 | 说明 | 影响程度 |
|----------|------|----------|
| **单腿风险** | 一边成交，另一边无法配平 | 高 |
| **价差风险** | 双边挂单价格总和 > 1.0 | 高 |
| **持仓风险** | 单边敞口过大 | 中 |
| **流动性风险** | 对冲单无法成交 | 中 |
| **系统风险** | 网络故障、API 异常 | 中 |
| **时间风险** | 收盘前无法平仓 | 高 |

### 1.2 风控层级

```
┌─────────────────────────────────────────────────────────────────┐
│                     Risk Control Layers                          │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Layer 1: Pre-Trade (下单前)                                     │
│           ├─ Spread safety check                                 │
│           ├─ Position limit check                                │
│           └─ Balance check                                       │
│                                                                  │
│  Layer 2: In-Trade (交易中)                                      │
│           ├─ Net exposure monitoring                             │
│           ├─ Time-based repricing                                │
│           └─ Order status tracking                               │
│                                                                  │
│  Layer 3: Emergency (紧急情况)                                   │
│           ├─ Panic sell trigger                                  │
│           ├─ Circuit breaker                                     │
│           └─ Force liquidation                                   │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

---

## 2. 价差风控 (Spread Control)

### 2.1 双边成本约束

**核心规则**：确保 `Bid(Up) + Bid(Down) <= 1.0 - InitialSpread`

```go
// 价差检查
func (c *Controller) CheckSpreadSafe(bidUp, bidDown decimal.Decimal) bool {
    totalBid := bidUp.Add(bidDown)
    maxAllowed := decimal.NewFromFloat(1.0 - c.cfg.Grid.InitialSpread)
    return totalBid.LessThanOrEqual(maxAllowed)
}
```

### 2.2 场景分析

**场景 1: 正常情况**
```
InitialSpread = 0.05
Up Bid = $0.30
Down Bid = $0.30
Total = $0.60 <= $0.95 ✓
```

**场景 2: 违规情况**
```
InitialSpread = 0.05
Up Bid = $0.50
Down Bid = $0.50
Total = $1.00 > $0.95 ✗

处理: 拒绝下单，记录警告
```

### 2.3 动态价差调整

当市场波动剧烈时，动态收紧价差约束：

```go
func (c *Controller) GetDynamicSpread() decimal.Decimal {
    baseSpread := decimal.NewFromFloat(c.cfg.Grid.InitialSpread)

    // 如果市场波动大，增加安全边际
    volatility := c.getMarketVolatility()
    if volatility > 0.3 { // 30% 波动率
        return baseSpread.Mul(decimal.NewFromFloat(1.5)) // 放大 50%
    }

    return baseSpread
}
```

---

## 3. 持仓风控 (Position Control)

### 3.1 最大持仓限制

```go
type PositionLimits struct {
    MaxPositionPerSide  int64  // 单侧最大持仓 (e.g., 1000)
    MaxNetExposure      int64  // 最大净敞口 (e.g., 500)
}

func (c *Controller) CheckPositionLimit(side string, addSize int64) bool {
    current := c.position.GetPosition(side)
    newPosition := current + addSize

    // 单侧限制
    if newPosition > c.limits.MaxPositionPerSide {
        return false
    }

    // 净敞口限制
    newNet := c.position.GetNetPosition()
    if side == "UP" {
        newNet += addSize
    } else {
        newNet -= addSize
    }

    if abs(newNet) > c.limits.MaxNetExposure {
        return false
    }

    return true
}
```

### 3.2 持仓监控

```
┌─────────────────────────────────────────────────────────────────┐
│                  Position Monitoring                             │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Metrics:                                                        │
│  ┌────────────────────────────────────────────────────────────┐ │
│  │ Up Position:    150 / 1000  (15%)  [████░░░░░░░░░░░░░░░░] │ │
│  │ Down Position:  200 / 1000  (20%)  [█████░░░░░░░░░░░░░░░] │ │
│  │ Net Exposure:   -50 / 500   (10%)  [██░░░░░░░░░░░░░░░░░░] │ │
│  │ USDC Locked:    $350                                       │ │
│  └────────────────────────────────────────────────────────────┘ │
│                                                                  │
│  Alerts:                                                         │
│  - WARN: Position > 70% of limit                                │
│  - CRIT: Position > 90% of limit                                │
│  - HALT: Position = 100% of limit                               │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

---

## 4. 对冲风控 (Hedge Control)

### 4.1 对冲超时处理

```go
type HedgeTimeout struct {
    MaxHedgeTime    time.Duration  // 最大对冲时间 (e.g., 5m)
    RepriceInterval time.Duration  // 重新定价间隔 (e.g., 60s)
    PanicThreshold  time.Duration  // 恐慌阈值 (e.g., 1m before close)
}

func (m *HedgeManager) checkHedgeTimeout() {
    hedgeDuration := time.Since(m.hedgeStartTime)

    if hedgeDuration > m.timeout.MaxHedgeTime {
        // 超时，强制以最高价对冲
        m.forceHedgeAtMaxPrice()
    } else if hedgeDuration > m.timeout.PanicThreshold {
        // 接近超时，提高价格
        m.aggressiveReprice()
    }
}
```

### 4.2 对冲价格上限

```
┌─────────────────────────────────────────────────────────────────┐
│                 Hedge Price Ceiling                              │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Entry: Up @ $0.30                                               │
│  Target Cost: $0.95                                              │
│  Max Hedge Price: $0.95 - $0.30 = $0.65                         │
│                                                                  │
│  Price Ladder Evolution:                                         │
│                                                                  │
│  Time    Prices                                                  │
│  ────────────────────────────────────────────────────────        │
│  T+0     $0.50, $0.55, $0.60                                    │
│  T+1m    $0.55, $0.58, $0.62                                    │
│  T+2m    $0.58, $0.62, $0.65                                    │
│  T+3m    $0.62, $0.65        (approaching ceiling)              │
│  T+4m    $0.65               (at ceiling, all-in)               │
│                                                                  │
│  WARNING: Never exceed $0.65 to maintain profitability          │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 4.3 对冲失败处理

```go
func (m *HedgeManager) handleHedgeFailed() error {
    // 1. 记录失败原因
    slog.Error("hedge failed",
        "net_position", m.position.GetNetPosition(),
        "hedge_attempts", m.hedgeAttempts,
        "last_price", m.lastHedgePrice,
    )

    // 2. 如果距离收盘还有时间，继续尝试
    timeToClose, _ := m.getTimeToClose()
    if timeToClose > m.timeout.PanicThreshold {
        m.scheduleRetry()
        return nil
    }

    // 3. 接近收盘，进入紧急处理
    return m.triggerEmergencyClose()
}
```

---

## 5. 时间风控 (Time Control)

### 5.1 市场阶段管理

```
┌─────────────────────────────────────────────────────────────────┐
│                 Market Phase Timeline                            │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  |◀───── OpenWindow ─────▶|◀─── Trading ───▶|◀─ CloseWindow ─▶| │
│  |         (5m)            |     (~9m)       |      (1m)       | │
│  |                         |                 |                  │
│  |  铺单阶段               |  正常交易       |  收盘处理        │
│  |  - PlaceGrid            |  - Monitor      |  - CancelAll     │
│  |  - PostOnly orders      |  - Hedge        |  - Evaluate      │
│  |                         |  - Merge        |  - Liquidate     │
│  |                         |                 |                  │
│  0min                     5min              14min             15min
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 5.2 时间检查点

```go
func (e *Engine) checkTimepoints() {
    timeToClose, _ := e.market.GetTimeToClose()

    switch {
    case timeToClose <= 0:
        // 市场已关闭
        e.handleMarketClosed()

    case timeToClose <= e.cfg.EndGame.CloseWindow:
        // 进入收盘阶段
        e.transitionTo(StateEndGame)

    case timeToClose <= 2*e.cfg.EndGame.CloseWindow:
        // 收盘预警
        slog.Warn("approaching close window",
            "time_to_close", timeToClose,
        )

    case timeToClose > e.cfg.Grid.OpenWindowDuration:
        // 还在开盘窗口
        // 可以继续铺单
    }
}
```

---

## 6. 紧急风控 (Emergency Control)

### 6.1 恐慌卖出机制

**触发条件**：
- 持仓方向的价格 <= `PanicSellThreshold` (e.g., $0.30)
- 收盘前无法完成对冲
- API 连续失败超过阈值

```go
func (h *EndGameHandler) shouldPanicSell(currentPrice decimal.Decimal) bool {
    threshold := decimal.NewFromFloat(h.cfg.PanicSellThreshold)
    return currentPrice.LessThanOrEqual(threshold)
}

func (h *EndGameHandler) executePanicSell(ctx context.Context) error {
    net := h.position.GetNetPosition()
    if net == 0 {
        return nil
    }

    var tokenID string
    var size int64
    if net > 0 {
        tokenID = h.marketCfg.UpTokenID
        size = net
    } else {
        tokenID = h.marketCfg.DownTokenID
        size = -net
    }

    // FAK (Fill And Kill) 订单，尽快成交
    order := &trading.CreateOrderRequest{
        TokenID: tokenID,
        Side:    "SELL",
        Price:   decimal.NewFromFloat(0.01), // 最低价
        Size:    decimal.NewFromInt(size),
        Type:    "FAK",
    }

    resp, err := h.sdk.Trading.CreateOrder(ctx, order)
    if err != nil {
        return fmt.Errorf("panic sell failed: %w", err)
    }

    slog.Warn("panic sell executed",
        "order_id", resp.OrderID,
        "size", size,
    )

    return nil
}
```

### 6.2 熔断机制 (Circuit Breaker)

```go
type CircuitBreaker struct {
    failureCount    int
    failureThreshold int           // 失败阈值 (e.g., 5)
    resetInterval   time.Duration  // 重置间隔 (e.g., 5m)
    lastFailure     time.Time
    state           CircuitState   // CLOSED, OPEN, HALF_OPEN
}

type CircuitState int

const (
    CircuitClosed CircuitState = iota
    CircuitOpen
    CircuitHalfOpen
)

func (cb *CircuitBreaker) RecordFailure() {
    cb.failureCount++
    cb.lastFailure = time.Now()

    if cb.failureCount >= cb.failureThreshold {
        cb.state = CircuitOpen
        slog.Error("circuit breaker triggered",
            "failures", cb.failureCount,
        )
    }
}

func (cb *CircuitBreaker) CanProceed() bool {
    if cb.state == CircuitClosed {
        return true
    }

    if cb.state == CircuitOpen {
        if time.Since(cb.lastFailure) > cb.resetInterval {
            cb.state = CircuitHalfOpen
            return true // 允许一次尝试
        }
        return false
    }

    // HalfOpen: 等待结果
    return false
}

func (cb *CircuitBreaker) RecordSuccess() {
    cb.failureCount = 0
    cb.state = CircuitClosed
}
```

### 6.3 紧急停止

```go
func (e *Engine) emergencyStop(reason string) {
    slog.Error("emergency stop triggered", "reason", reason)

    // 1. 取消所有挂单
    ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
    defer cancel()

    if err := e.sdk.Trading.CancelAllOrders(ctx); err != nil {
        slog.Error("failed to cancel orders during emergency stop", "error", err)
    }

    // 2. 尝试平仓
    if e.position.GetNetPosition() != 0 {
        e.endgame.forceLiquidate(ctx)
    }

    // 3. 停止引擎
    e.transitionTo(StateStopped)
    e.cancel()
}
```

---

## 7. 资金风控 (Balance Control)

### 7.1 资金分配

```
┌─────────────────────────────────────────────────────────────────┐
│                   Balance Allocation                             │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  Total USDC: $1000                                               │
│                                                                  │
│  ┌─────────────────────────────────────────────────────────┐    │
│  │  Grid Orders (Up + Down)                                │    │
│  │  └─ Reserved: $400 (40%)                                │    │
│  │     ├─ Up Grid: $200                                    │    │
│  │     └─ Down Grid: $200                                  │    │
│  │                                                         │    │
│  │  Hedge Reserve                                          │    │
│  │  └─ Reserved: $300 (30%)                                │    │
│  │     (Available for emergency hedge)                     │    │
│  │                                                         │    │
│  │  Safety Buffer                                          │    │
│  │  └─ Reserved: $300 (30%)                                │    │
│  │     (Never used in normal operations)                   │    │
│  └─────────────────────────────────────────────────────────┘    │
│                                                                  │
└─────────────────────────────────────────────────────────────────┘
```

### 7.2 余额检查

```go
func (c *Controller) CheckBalanceSufficient(requiredAmount decimal.Decimal) bool {
    balance, err := c.sdk.Trading.GetCollateralBalance(context.Background())
    if err != nil {
        slog.Error("failed to get balance", "error", err)
        return false
    }

    // 保留安全缓冲
    safetyBuffer := balance.Balance.Mul(decimal.NewFromFloat(0.3))
    available := balance.Balance.Sub(safetyBuffer)

    return available.GreaterThanOrEqual(requiredAmount)
}
```

---

## 8. 监控与告警

### 8.1 关键指标

| 指标 | 计算方式 | 告警阈值 |
|------|----------|----------|
| Net Position | `Up - Down` | > 50% of max |
| Position Utilization | `Position / MaxPosition` | > 70% |
| Hedge Duration | `time.Since(hedgeStart)` | > 3 min |
| Daily PnL | Sum of trade PnL | Loss > $50 |
| Order Success Rate | `success / total` | < 80% |
| API Latency | Response time | > 1s |

### 8.2 告警级别

```go
type AlertLevel int

const (
    AlertInfo AlertLevel = iota
    AlertWarn
    AlertError
    AlertCritical
)

type Alert struct {
    Level     AlertLevel
    Message   string
    Metric    string
    Value     interface{}
    Threshold interface{}
    Timestamp time.Time
}

func (c *Controller) checkAlerts() []Alert {
    var alerts []Alert

    // 检查净敞口
    net := abs(c.position.GetNetPosition())
    if net > c.limits.MaxNetExposure*70/100 {
        alerts = append(alerts, Alert{
            Level:     AlertWarn,
            Message:   "High net exposure",
            Metric:    "net_position",
            Value:     net,
            Threshold: c.limits.MaxNetExposure * 70 / 100,
        })
    }

    // 检查对冲时长
    if c.hedgeManager.isHedging() {
        duration := time.Since(c.hedgeManager.hedgeStartTime)
        if duration > 3*time.Minute {
            alerts = append(alerts, Alert{
                Level:     AlertError,
                Message:   "Hedge taking too long",
                Metric:    "hedge_duration",
                Value:     duration,
                Threshold: 3 * time.Minute,
            })
        }
    }

    return alerts
}
```

### 8.3 日志结构

```go
// 结构化日志示例
slog.Info("order placed",
    "order_id", resp.OrderID,
    "side", req.Side,
    "token_id", req.TokenID,
    "price", req.Price.String(),
    "size", req.Size,
    "type", req.Type,
    "purpose", string(purpose),
)

slog.Warn("hedge reprice",
    "old_price", oldPrice.String(),
    "new_price", newPrice.String(),
    "remaining_time", remainingTime.String(),
    "reason", "timeout",
)

slog.Error("order failed",
    "error", err,
    "request", req,
    "retry_count", retryCount,
)
```

---

## 9. 风控参数配置

### 9.1 默认风控参数

```yaml
# strategy.yaml
risk:
  # 持仓限制
  max_position_per_side: 1000    # 单侧最大持仓
  max_net_exposure: 500          # 最大净敞口

  # 价差控制
  initial_spread: 0.05           # 初始价差 5%
  dynamic_spread_enabled: true   # 启用动态价差

  # 对冲控制
  max_hedge_time: "5m"           # 最大对冲时间
  hedge_retry_interval: "60s"    # 重试间隔

  # 紧急控制
  panic_sell_threshold: 0.30     # 恐慌卖出阈值
  circuit_breaker_threshold: 5   # 熔断失败次数
  circuit_breaker_reset: "5m"    # 熔断重置时间

  # 资金控制
  grid_allocation: 0.40          # 铺单资金占比
  hedge_reserve: 0.30            # 对冲资金占比
  safety_buffer: 0.30            # 安全缓冲占比
```

### 9.2 保守模式 vs 激进模式

| 参数 | 保守模式 | 激进模式 |
|------|----------|----------|
| `max_position_per_side` | 500 | 2000 |
| `max_net_exposure` | 200 | 1000 |
| `initial_spread` | 0.08 | 0.03 |
| `panic_sell_threshold` | 0.35 | 0.25 |
| `grid_allocation` | 0.30 | 0.50 |
| `safety_buffer` | 0.40 | 0.20 |

---

## 10. 风控检查清单

### 10.1 启动前检查

- [ ] 私钥安全存储
- [ ] API 凭证有效
- [ ] USDC 余额充足
- [ ] 市场状态活跃
- [ ] 网络连接正常
- [ ] 配置参数合理

### 10.2 运行中检查

- [ ] 净敞口在限制内
- [ ] 对冲及时进行
- [ ] 订单成功率正常
- [ ] API 延迟正常
- [ ] 无熔断触发

### 10.3 收盘前检查

- [ ] 所有挂单已取消
- [ ] 净敞口已处理
- [ ] 资金已回收
- [ ] 日志已保存

---

## 11. 总结

Maker Ladder 策略的风控体系围绕以下核心原则：

1. **预防为主**：下单前严格检查价差和持仓
2. **及时响应**：实时监控净敞口，快速对冲
3. **兜底保护**：熔断、恐慌卖出作为最后防线
4. **透明可追溯**：结构化日志记录所有关键操作

通过多层风控机制，确保策略在各种市场条件下都能安全运行。
