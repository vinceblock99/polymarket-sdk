# Maker Ladder 策略 - 缺陷分析与优化建议

> 对当前策略方案和代码设计的深度审视

---

## 一、策略逻辑层面的缺陷

### 1.1 阶梯定价缺乏市场感知

**当前设计**：阶梯价格是静态配置的 (e.g., 0.30, 0.25, 0.20...)

**缺陷**：
- 不考虑当前市场价格，可能挂在完全不合理的位置
- 市场开盘价可能是 0.50，而我们在 0.30 挂单，永远不会成交
- 或者市场价格已经是 0.20，我们在 0.30 挂单会立即作为 Taker 成交（失去 Maker 返佣）

**优化方案**：动态阶梯定价

```go
// 基于当前市场价格的动态阶梯
type DynamicLadder struct {
    // 相对于当前价格的偏移量
    Offsets []float64  // e.g., [-0.05, -0.10, -0.15, -0.20]
    Sizes   []int64    // e.g., [10, 20, 30, 50]
}

func (d *DynamicLadder) GeneratePrices(currentPrice decimal.Decimal) []decimal.Decimal {
    prices := make([]decimal.Decimal, len(d.Offsets))
    for i, offset := range d.Offsets {
        prices[i] = currentPrice.Add(decimal.NewFromFloat(offset))
        // 确保价格在 (0, 1) 范围内
        if prices[i].LessThan(decimal.NewFromFloat(0.01)) {
            prices[i] = decimal.NewFromFloat(0.01)
        }
    }
    return prices
}
```

```yaml
# 配置示例
grid:
  mode: "dynamic"  # static / dynamic
  dynamic_ladder:
    offsets: [-0.05, -0.10, -0.15, -0.20, -0.25]
    sizes: [10, 20, 30, 50, 100]
```

---

### 1.2 对冲时机过于被动

**当前设计**：只有在订单成交后才触发对冲

**缺陷**：
- 成交到对冲挂单之间有时间差，市场可能已经反向移动
- 没有"预判性"对冲能力

**优化方案**：引入预对冲机制

```go
// 当价格接近我们的挂单时，提前准备对冲单
func (m *HedgeManager) PreemptiveHedgePrepare(ctx context.Context) {
    // 获取当前 BBO
    upBid, _ := m.getPrice("UP")

    // 检查是否接近我们的挂单
    for _, order := range m.gridOrders {
        distance := order.Price.Sub(upBid).Abs()
        if distance.LessThan(decimal.NewFromFloat(0.02)) {
            // 价格接近，预先计算对冲参数
            m.prepareHedgeParams(order)
        }
    }
}
```

---

### 1.3 未考虑市场深度

**当前设计**：只看最优价格，不考虑深度

**缺陷**：
- 大单成交时，可能需要吃掉多个价位
- 对冲单的滑点估算不准确

**优化方案**：引入深度感知（后续优化，需要 WebSocket）

```go
type DepthAwareHedge struct {
    // 模拟吃单成本
    func SimulateFillCost(side string, size int64) (avgPrice decimal.Decimal, err error)
}
```

---

### 1.4 对冲价格衰减算法过于简单

**当前设计**：线性衰减 (每次 +0.01)

**缺陷**：
- 没有考虑剩余时间的非线性影响
- 前期应该更"贪婪"，后期应该更"激进"

**优化方案**：时间加权的非线性衰减

```go
// 基于剩余时间的指数衰减
func CalcHedgePriceWithTimeDecay(
    entryPrice decimal.Decimal,
    maxPrice decimal.Decimal,
    elapsedRatio float64,  // 0.0 ~ 1.0 (已过时间/总时间)
) decimal.Decimal {
    // 使用 sigmoid 函数，前期缓慢上涨，后期快速上涨
    // price = entry + (max - entry) * sigmoid((elapsed - 0.5) * k)

    priceRange := maxPrice.Sub(entryPrice)

    // sigmoid: 1 / (1 + e^(-k*(x-0.5)))
    k := 8.0  // 控制曲线陡峭程度
    x := elapsedRatio
    sigmoidValue := 1.0 / (1.0 + math.Exp(-k*(x-0.5)))

    adjustment := priceRange.Mul(decimal.NewFromFloat(sigmoidValue))
    return entryPrice.Add(adjustment)
}
```

```
价格
  ^
  |                    ****
  |                 ***
  |              ***
  |           ***
  |        **
  |     **
  |  **
  |**
  +----------------------------> 时间
  0%                         100%
     缓慢上涨    |    快速上涨
```

---

### 1.5 缺乏盈利目标和止盈机制

**当前设计**：只有止损 (panic_sell_threshold)，没有止盈

**缺陷**：
- 当市场剧烈波动时，可能错过高额利润
- 例如：买入 Up @ 0.30，价格瞬间涨到 0.80，此时卖出比等待对冲更划算

**优化方案**：引入动态止盈

```yaml
profit_taking:
  enabled: true
  # 当单腿利润 >= X% 时，考虑直接卖出而不是对冲
  single_leg_profit_threshold: 0.50  # 50% 利润
  # 最小绝对利润 (防止小额频繁卖出)
  min_profit_usdc: 5.0
```

```go
func (e *Engine) checkProfitTaking(side string) bool {
    entryPrice := e.position.GetAvgPrice(side)
    currentPrice, _ := e.getPrice(side)

    profit := currentPrice.Sub(entryPrice).Div(entryPrice)

    if profit.GreaterThan(decimal.NewFromFloat(e.cfg.ProfitTaking.Threshold)) {
        // 直接卖出获利，而不是等待对冲
        e.sellForProfit(side)
        return true
    }
    return false
}
```

---

## 二、技术实现层面的缺陷

### 2.1 订单状态同步的一致性问题

**当前设计**：本地维护订单状态，定时同步

**缺陷**：
- 订单可能在同步间隔内成交，本地状态滞后
- 可能导致重复下单或漏对冲

**优化方案**：事件溯源 + 乐观锁

```go
type OrderManager struct {
    orders     map[string]*Order
    version    int64  // 乐观锁版本号
    eventLog   []OrderEvent  // 事件日志
}

type OrderEvent struct {
    Type      string    // CREATED, FILLED, CANCELED
    OrderID   string
    Timestamp time.Time
    Data      interface{}
}

// 使用版本号防止并发冲突
func (m *OrderManager) UpdateOrder(orderID string, update func(*Order), expectedVersion int64) error {
    m.mu.Lock()
    defer m.mu.Unlock()

    if m.version != expectedVersion {
        return ErrVersionConflict
    }

    order := m.orders[orderID]
    update(order)
    m.version++
    m.eventLog = append(m.eventLog, OrderEvent{...})

    return nil
}
```

---

### 2.2 缺乏幂等性保证

**当前设计**：下单操作没有幂等性保护

**缺陷**：
- 网络超时后重试可能导致重复下单
- API 返回错误但实际已成功

**优化方案**：客户端生成唯一 Nonce

```go
func (m *OrderManager) CreateOrderIdempotent(ctx context.Context, req *CreateOrderRequest) (*Order, error) {
    // 生成唯一 nonce
    nonce := fmt.Sprintf("%s-%d-%s", req.TokenID, time.Now().UnixNano(), uuid.New().String()[:8])
    req.Nonce = nonce

    // 检查是否已有相同 nonce 的订单
    if existing, ok := m.nonceToOrder[nonce]; ok {
        return existing, nil  // 幂等返回
    }

    // 执行下单
    resp, err := m.sdk.Trading.CreateOrder(ctx, req)
    if err != nil {
        // 检查是否是 "duplicate nonce" 错误
        if isDuplicateNonceError(err) {
            // 查询已存在的订单
            return m.sdk.Trading.GetOrderByNonce(ctx, nonce)
        }
        return nil, err
    }

    m.nonceToOrder[nonce] = resp
    return resp, nil
}
```

---

### 2.3 错误处理过于简单

**当前设计**：遇到错误直接返回或记录日志

**缺陷**：
- 没有区分可重试错误和不可重试错误
- 没有指数退避重试机制
- 错误恢复策略不完善

**优化方案**：分级错误处理 + 重试策略

```go
type ErrorClassifier struct{}

func (c *ErrorClassifier) Classify(err error) ErrorType {
    switch {
    case isRateLimitError(err):
        return ErrorTypeRetryable
    case isNetworkError(err):
        return ErrorTypeRetryable
    case isInsufficientBalanceError(err):
        return ErrorTypeFatal  // 不可重试
    case isInvalidOrderError(err):
        return ErrorTypeBadRequest  // 检查参数
    default:
        return ErrorTypeUnknown
    }
}

// 带指数退避的重试
func RetryWithBackoff(ctx context.Context, fn func() error, maxRetries int) error {
    var lastErr error
    for i := 0; i < maxRetries; i++ {
        err := fn()
        if err == nil {
            return nil
        }

        lastErr = err
        errType := classifier.Classify(err)

        if errType == ErrorTypeFatal {
            return err  // 不重试
        }

        // 指数退避: 100ms, 200ms, 400ms, 800ms...
        backoff := time.Duration(100*(1<<i)) * time.Millisecond
        if backoff > 10*time.Second {
            backoff = 10 * time.Second
        }

        select {
        case <-time.After(backoff):
        case <-ctx.Done():
            return ctx.Err()
        }
    }
    return fmt.Errorf("max retries exceeded: %w", lastErr)
}
```

---

### 2.4 缺乏优雅降级机制

**当前设计**：API 不可用时策略直接停止

**缺陷**：
- 单点故障导致全面停摆
- 没有降级到"只读"或"只平仓"模式

**优化方案**：分级降级策略

```go
type DegradationLevel int

const (
    LevelNormal DegradationLevel = iota
    LevelReadOnly       // 只读模式：不开新仓，只监控
    LevelCloseOnly      // 只平仓模式：只允许平仓操作
    LevelEmergencyStop  // 紧急停止
)

type DegradationManager struct {
    level        DegradationLevel
    healthChecks map[string]bool  // API 健康状态
}

func (d *DegradationManager) UpdateHealth(api string, healthy bool) {
    d.healthChecks[api] = healthy

    // 根据健康状态决定降级级别
    tradingHealthy := d.healthChecks["trading"]
    marketHealthy := d.healthChecks["market"]

    switch {
    case !tradingHealthy && !marketHealthy:
        d.level = LevelEmergencyStop
    case !tradingHealthy:
        d.level = LevelReadOnly
    case !marketHealthy:
        d.level = LevelCloseOnly  // 无法获取价格，只能平仓
    default:
        d.level = LevelNormal
    }
}

func (d *DegradationManager) CanPlaceOrder() bool {
    return d.level == LevelNormal
}

func (d *DegradationManager) CanClosePosition() bool {
    return d.level <= LevelCloseOnly
}
```

---

### 2.5 内存泄漏风险

**当前设计**：订单和事件日志无限累积

**缺陷**：
- 长时间运行后内存占用持续增长
- 历史数据没有清理机制

**优化方案**：引入 TTL 和数据归档

```go
type OrderManager struct {
    activeOrders   map[string]*Order      // 活跃订单
    archivedOrders *lru.Cache             // LRU 缓存历史订单
    orderTTL       time.Duration          // 已完成订单保留时间
}

func (m *OrderManager) cleanup() {
    ticker := time.NewTicker(1 * time.Minute)
    for range ticker.C {
        m.mu.Lock()
        now := time.Now()
        for id, order := range m.activeOrders {
            if order.IsFinal() && now.Sub(order.UpdatedAt) > m.orderTTL {
                // 移到归档缓存
                m.archivedOrders.Add(id, order)
                delete(m.activeOrders, id)
            }
        }
        m.mu.Unlock()
    }
}
```

---

## 三、运维层面的缺陷

### 3.1 缺乏可观测性

**当前设计**：只有基本日志

**缺陷**：
- 无法实时监控策略状态
- 问题排查困难
- 无法做历史分析

**优化方案**：引入 Metrics + Tracing

```go
// internal/metrics/metrics.go

import "github.com/prometheus/client_golang/prometheus"

var (
    OrdersPlaced = prometheus.NewCounterVec(
        prometheus.CounterOpts{
            Name: "makerladder_orders_placed_total",
            Help: "Total number of orders placed",
        },
        []string{"side", "purpose", "status"},
    )

    PositionGauge = prometheus.NewGaugeVec(
        prometheus.GaugeOpts{
            Name: "makerladder_position",
            Help: "Current position size",
        },
        []string{"side"},
    )

    HedgeDuration = prometheus.NewHistogram(
        prometheus.HistogramOpts{
            Name:    "makerladder_hedge_duration_seconds",
            Help:    "Time taken to complete hedge",
            Buckets: []float64{1, 5, 10, 30, 60, 120, 300},
        },
    )

    PnL = prometheus.NewGauge(
        prometheus.GaugeOpts{
            Name: "makerladder_pnl_usdc",
            Help: "Current session PnL in USDC",
        },
    )

    APILatency = prometheus.NewHistogramVec(
        prometheus.HistogramOpts{
            Name:    "makerladder_api_latency_seconds",
            Help:    "API call latency",
            Buckets: []float64{0.01, 0.05, 0.1, 0.5, 1, 2, 5},
        },
        []string{"api", "method"},
    )
)
```

```yaml
# 配置
monitoring:
  metrics_enabled: true
  metrics_port: 9090

  # Grafana Dashboard ID（如果有）
  grafana_dashboard: "makerladder-v1"
```

---

### 3.2 缺乏健康检查端点

**当前设计**：无外部健康检查接口

**缺陷**：
- 无法被 Kubernetes 或监控系统探测
- 无法快速判断服务是否正常

**优化方案**：HTTP 健康检查端点

```go
// internal/health/server.go

type HealthServer struct {
    engine *strategy.Engine
}

func (h *HealthServer) Start(port int) {
    http.HandleFunc("/health", h.healthHandler)
    http.HandleFunc("/ready", h.readyHandler)
    http.HandleFunc("/status", h.statusHandler)

    go http.ListenAndServe(fmt.Sprintf(":%d", port), nil)
}

func (h *HealthServer) healthHandler(w http.ResponseWriter, r *http.Request) {
    // 基本存活检查
    w.WriteHeader(http.StatusOK)
    json.NewEncoder(w).Encode(map[string]string{"status": "alive"})
}

func (h *HealthServer) readyHandler(w http.ResponseWriter, r *http.Request) {
    // 就绪检查：SDK 连接正常，状态机运行中
    if h.engine.IsReady() {
        w.WriteHeader(http.StatusOK)
    } else {
        w.WriteHeader(http.StatusServiceUnavailable)
    }
}

func (h *HealthServer) statusHandler(w http.ResponseWriter, r *http.Request) {
    // 详细状态
    status := map[string]interface{}{
        "state":         h.engine.GetState().String(),
        "market_id":     h.engine.GetMarketID(),
        "position_up":   h.engine.GetPosition("UP"),
        "position_down": h.engine.GetPosition("DOWN"),
        "net_position":  h.engine.GetNetPosition(),
        "pending_merge": h.engine.GetPendingMerge(),
        "uptime":        time.Since(h.engine.StartTime).String(),
    }
    json.NewEncoder(w).Encode(status)
}
```

---

### 3.3 配置变更需要重启

**当前设计**：配置在启动时加载，运行时不可变

**缺陷**：
- 调整参数需要重启，可能错过交易机会
- 紧急情况下无法快速调整

**优化方案**：支持热更新的配置

```go
type HotConfig struct {
    mu     sync.RWMutex
    config *StrategyConfig

    // 可热更新的参数
    maxTotalCost       atomic.Value  // decimal.Decimal
    panicSellThreshold atomic.Value  // decimal.Decimal
    mergeThreshold     atomic.Int64
}

func (h *HotConfig) WatchFile(path string) {
    watcher, _ := fsnotify.NewWatcher()
    watcher.Add(path)

    for event := range watcher.Events {
        if event.Op&fsnotify.Write == fsnotify.Write {
            h.reload(path)
            slog.Info("config hot reloaded", "path", path)
        }
    }
}

// 也支持 SIGHUP 信号触发重载
func (h *HotConfig) HandleSignal() {
    sigChan := make(chan os.Signal, 1)
    signal.Notify(sigChan, syscall.SIGHUP)

    for range sigChan {
        h.reload(h.configPath)
    }
}
```

---

### 3.4 缺乏状态持久化

**当前设计**：所有状态在内存中，重启后丢失

**缺陷**：
- 程序崩溃后无法恢复到之前状态
- 无法做故障后的一致性检查

**优化方案**：关键状态持久化

```go
// internal/persistence/state.go

type StateSnapshot struct {
    Timestamp     time.Time              `json:"timestamp"`
    MarketID      string                 `json:"market_id"`
    State         string                 `json:"state"`
    PositionUp    int64                  `json:"position_up"`
    PositionDown  int64                  `json:"position_down"`
    PendingMerge  int64                  `json:"pending_merge"`
    ActiveOrders  []string               `json:"active_orders"`
    SessionPnL    string                 `json:"session_pnl"`
}

type StatePersistence struct {
    filePath string
}

func (p *StatePersistence) Save(snapshot *StateSnapshot) error {
    data, _ := json.MarshalIndent(snapshot, "", "  ")
    return os.WriteFile(p.filePath, data, 0644)
}

func (p *StatePersistence) Load() (*StateSnapshot, error) {
    data, err := os.ReadFile(p.filePath)
    if err != nil {
        return nil, err
    }
    var snapshot StateSnapshot
    json.Unmarshal(data, &snapshot)
    return &snapshot, nil
}

// 启动时恢复
func (e *Engine) recoverFromSnapshot() error {
    snapshot, err := e.persistence.Load()
    if err != nil {
        return nil  // 无快照，正常启动
    }

    // 检查是否是同一个市场
    if snapshot.MarketID != e.marketCfg.MarketID {
        slog.Warn("snapshot market mismatch, starting fresh")
        return nil
    }

    // 恢复状态
    e.position.Restore(snapshot.PositionUp, snapshot.PositionDown)
    e.mergeManager.RestorePending(snapshot.PendingMerge)

    slog.Info("state recovered from snapshot",
        "timestamp", snapshot.Timestamp,
        "position_up", snapshot.PositionUp,
        "position_down", snapshot.PositionDown,
    )

    return nil
}
```

---

## 四、业务风险层面的缺陷

### 4.1 未考虑 API Rate Limit

**当前设计**：没有显式的限流处理

**缺陷**：
- 高频操作可能触发 API 限流
- 被限流后策略行为不可预测

**优化方案**：客户端限流器

```go
import "golang.org/x/time/rate"

type RateLimitedClient struct {
    trading  trading.Client
    limiters map[string]*rate.Limiter
}

func NewRateLimitedClient(trading trading.Client) *RateLimitedClient {
    return &RateLimitedClient{
        trading: trading,
        limiters: map[string]*rate.Limiter{
            "create_order":  rate.NewLimiter(rate.Every(100*time.Millisecond), 10),  // 10 req/s
            "cancel_order":  rate.NewLimiter(rate.Every(100*time.Millisecond), 10),
            "get_orders":    rate.NewLimiter(rate.Every(200*time.Millisecond), 5),
        },
    }
}

func (c *RateLimitedClient) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*Order, error) {
    if err := c.limiters["create_order"].Wait(ctx); err != nil {
        return nil, err
    }
    return c.trading.CreateOrder(ctx, req)
}
```

---

### 4.2 私钥安全风险

**当前设计**：私钥明文存储在 YAML 文件中

**缺陷**：
- 私钥可能被泄露
- 无法实现密钥轮换

**优化方案**：支持多种密钥管理方式

```yaml
# 方案 A: 环境变量 (推荐)
account:
  private_key: "${POLYMARKET_PRIVATE_KEY}"

# 方案 B: 加密文件
account:
  private_key_file: "/etc/secrets/private_key.enc"
  encryption_key: "${ENCRYPTION_KEY}"

# 方案 C: HashiCorp Vault
account:
  vault:
    address: "https://vault.example.com"
    path: "secret/polymarket/private_key"
    token: "${VAULT_TOKEN}"

# 方案 D: AWS Secrets Manager
account:
  aws_secret:
    secret_id: "polymarket/private_key"
    region: "us-east-1"
```

```go
func LoadPrivateKey(cfg *AccountConfig) (string, error) {
    switch {
    case cfg.PrivateKey != "":
        return expandEnvVars(cfg.PrivateKey), nil
    case cfg.PrivateKeyFile != "":
        return loadEncryptedFile(cfg.PrivateKeyFile, cfg.EncryptionKey)
    case cfg.Vault != nil:
        return loadFromVault(cfg.Vault)
    case cfg.AWSSecret != nil:
        return loadFromAWSSecrets(cfg.AWSSecret)
    default:
        return "", errors.New("no private key source configured")
    }
}
```

---

### 4.3 缺乏交易审计日志

**当前设计**：只有运行时日志

**缺陷**：
- 无法追溯历史交易
- 对账困难
- 合规风险

**优化方案**：独立的审计日志

```go
// internal/audit/logger.go

type AuditLogger struct {
    writer io.Writer  // 文件或远程存储
}

type AuditEvent struct {
    Timestamp   time.Time              `json:"timestamp"`
    EventType   string                 `json:"event_type"`
    MarketID    string                 `json:"market_id"`
    OrderID     string                 `json:"order_id,omitempty"`
    Side        string                 `json:"side,omitempty"`
    Price       string                 `json:"price,omitempty"`
    Size        int64                  `json:"size,omitempty"`
    TxHash      string                 `json:"tx_hash,omitempty"`
    PnL         string                 `json:"pnl,omitempty"`
    Details     map[string]interface{} `json:"details,omitempty"`
}

func (l *AuditLogger) LogOrderCreated(order *Order) {
    l.log(AuditEvent{
        Timestamp: time.Now(),
        EventType: "ORDER_CREATED",
        MarketID:  order.MarketID,
        OrderID:   order.ID,
        Side:      order.Side,
        Price:     order.Price.String(),
        Size:      order.Size,
    })
}

func (l *AuditLogger) LogMerge(conditionID string, size int64, txHash string, profit decimal.Decimal) {
    l.log(AuditEvent{
        Timestamp: time.Now(),
        EventType: "MERGE_EXECUTED",
        TxHash:    txHash,
        Size:      size,
        PnL:       profit.String(),
        Details: map[string]interface{}{
            "condition_id": conditionID,
        },
    })
}
```

---

### 4.4 未考虑滑点和成交概率

**当前设计**：假设所有 Maker 单都能成交

**缺陷**：
- 实际上 PostOnly 单可能因价格移动而被拒绝
- 对冲时间估算不准确

**优化方案**：引入成交概率模型（高级优化）

```go
// 简单的成交概率估算
func EstimateFillProbability(orderPrice, marketPrice decimal.Decimal, side string, timeWindow time.Duration) float64 {
    // 基于历史波动率和价格距离估算
    distance := marketPrice.Sub(orderPrice).Abs()
    volatility := getHistoricalVolatility(timeWindow)

    // 简化模型：假设价格服从正态分布
    // P(fill) = P(price reaches orderPrice within timeWindow)
    zscore := distance.Div(volatility).InexactFloat64()

    return 1 - normalCDF(zscore)
}
```

---

## 五、优化优先级建议

### P0 (必须实现)

| 优化项 | 原因 |
|--------|------|
| 错误重试机制 | 网络不稳定时策略会崩溃 |
| API Rate Limit | 避免被封禁 |
| 幂等性保证 | 防止重复下单 |
| 状态持久化 | 崩溃恢复 |
| 审计日志 | 对账和合规 |

### P1 (强烈建议)

| 优化项 | 原因 |
|--------|------|
| 动态阶梯定价 | 提高成交率 |
| Metrics 监控 | 问题排查和优化 |
| 健康检查端点 | 运维必需 |
| 配置热更新 | 运营灵活性 |
| 降级机制 | 提高可用性 |

### P2 (锦上添花)

| 优化项 | 原因 |
|--------|------|
| 非线性对冲价格衰减 | 提高利润 |
| 止盈机制 | 捕捉大行情 |
| 预对冲机制 | 减少滑点 |
| 密钥安全管理 | 安全合规 |

---

## 六、建议的实现顺序

```
Phase 1 (MVP):
├── 基础策略逻辑 (已设计)
├── 错误重试机制
├── API Rate Limit
└── 基本审计日志

Phase 2 (稳定性):
├── 幂等性保证
├── 状态持久化
├── 降级机制
└── 健康检查

Phase 3 (可观测性):
├── Prometheus Metrics
├── 详细审计日志
└── 配置热更新

Phase 4 (优化):
├── 动态阶梯定价
├── 非线性价格衰减
├── 止盈机制
└── 预对冲机制
```

---

## 七、总结

当前设计方案的核心逻辑是正确的，但在**健壮性、可观测性、运维友好性**方面还有较大提升空间。建议：

1. **第一阶段**先实现 MVP，验证策略有效性
2. **第二阶段**补齐稳定性相关功能
3. **第三阶段**增强可观测性
4. **第四阶段**做策略优化

这样可以在保证进度的同时，逐步提升系统质量。
