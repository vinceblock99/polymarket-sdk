# Maker Ladder 策略 - 核心模块详解

> **注意**: 此文档为设计阶段的接口规范，部分内容已在实现过程中调整。
> 当前实际项目结构请参考 [README.md](./README.md) 和源代码。
>
> 主要变化:
> - `risk/` 和 `market/` 模块未单独实现，相关功能整合到 `engine/` 和 `lifecycle/`
> - `strategy/` 模块拆分：状态机逻辑移到 `engine/`，策略组件保留在 `strategy/`
> - 新增 `tracker/` 模块处理 WebSocket 成交监听

## 1. Config 模块 (`internal/config/`)

### 1.1 配置加载

```go
// config/config.go

type Config struct {
    Account  AccountConfig  `yaml:"account"`
    Strategy StrategyConfig `yaml:"strategy"`
    SDK      SDKConfig      `yaml:"sdk"`
}

// LoadConfig 从文件加载配置
func LoadConfig(accountPath, strategyPath string) (*Config, error)

// Validate 验证配置完整性
func (c *Config) Validate() error
```

### 1.2 类型定义

```go
// config/types.go

// AccountConfig 账户配置
type AccountConfig struct {
    PrivateKey     string           `yaml:"private_key"`      // 钱包私钥
    SignatureType  string           `yaml:"signature_type"`   // EOA/PolyProxy/Safe
    Builder        *BuilderConfig   `yaml:"builder"`          // Gasless Builder 配置
}

type BuilderConfig struct {
    Address    string `yaml:"address"`   // Proxy Wallet Address
    APIKey     string `yaml:"api_key"`
    Secret     string `yaml:"secret"`
    Passphrase string `yaml:"passphrase"`
}

// StrategyConfig 策略配置
type StrategyConfig struct {
    Market   MarketConfig   `yaml:"market"`
    Grid     GridConfig     `yaml:"grid"`
    Hedge    HedgeConfig    `yaml:"hedge"`
    EndGame  EndGameConfig  `yaml:"endgame"`
    System   SystemConfig   `yaml:"system"`
}

// MarketConfig 市场配置
type MarketConfig struct {
    BaseSlug   string `yaml:"base_slug"`    // 市场 slug (Gamma API)
    StepSeconds int64 `yaml:"step_seconds"` // 固定 15m 市场 (900s)
}

// GridConfig 开盘铺单配置
type GridConfig struct {
    LadderLevels       []LadderLevel `yaml:"ladder_levels"`        // 阶梯配置
    OpenWindowDuration string        `yaml:"open_window_duration"` // 开盘窗口时长 "5m"
    InitialSpread      float64       `yaml:"initial_spread"`       // 双边成本风控 (默认 0.05)
}

type LadderLevel struct {
    Price float64 `yaml:"price"` // 挂单价格
    Size  int64   `yaml:"size"`  // 挂单数量
}

// HedgeConfig 对冲配置
type HedgeConfig struct {
    MaxTotalCost       float64 `yaml:"max_total_cost"`       // 最大总成本 (默认 0.95)
    HedgePriceDecay    string  `yaml:"hedge_price_decay"`    // 价格衰减算法 "linear"
    HedgeRetryInterval string  `yaml:"hedge_retry_interval"` // 重试间隔 "60s"
    MaxPositionSize    int64   `yaml:"max_position_size"`    // 最大持仓
}

// EndGameConfig 收盘配置
type EndGameConfig struct {
    CloseWindow        string  `yaml:"close_window"`         // 收盘前窗口 "1m"
    PanicSellThreshold float64 `yaml:"panic_sell_threshold"` // 止损阈值 (默认 0.30)
}

// SystemConfig 系统配置
type SystemConfig struct {
    PollInterval string `yaml:"poll_interval"` // 轮询间隔 "100ms"
    GaslessMerge bool   `yaml:"gasless_merge"` // 是否使用 Gasless Merge
    LogLevel     string `yaml:"log_level"`     // 日志级别 "info"
}
```

---

## 2. Strategy 模块 (`internal/strategy/`)

### 2.1 Engine (策略引擎)

```go
// strategy/engine.go

type Engine struct {
    cfg        *config.Config
    sdk        *polymarket.SDK
    position   *position.Tracker
    orderMgr   *order.Manager
    riskCtrl   *risk.Controller

    state      State
    stateMu    sync.RWMutex

    ctx        context.Context
    cancel     context.CancelFunc
    wg         sync.WaitGroup
}

// NewEngine 创建策略引擎
func NewEngine(cfg *config.Config) (*Engine, error)

// Start 启动策略
func (e *Engine) Start(ctx context.Context) error

// Stop 停止策略
func (e *Engine) Stop() error

// run 主循环
func (e *Engine) run()

// processUpdate 处理订单簿更新
func (e *Engine) processUpdate(update *orderbook.Update)

// checkStateTransition 检查状态转换
func (e *Engine) checkStateTransition()
```

### 2.2 Opening (开盘铺单)

```go
// strategy/opening.go

type OpeningManager struct {
    cfg       *config.GridConfig
    orderMgr  *order.Manager
    sdk       *polymarket.SDK

    upOrders   []*order.PendingOrder  // Up 侧挂单
    downOrders []*order.PendingOrder  // Down 侧挂单
    startTime  time.Time              // 开始时间
}

// NewOpeningManager 创建开盘管理器
func NewOpeningManager(cfg *config.GridConfig, orderMgr *order.Manager, sdk *polymarket.SDK) *OpeningManager

// PlaceGrid 布设双边阶梯单
func (m *OpeningManager) PlaceGrid(ctx context.Context) error

// placeSideOrders 布设单侧订单
func (m *OpeningManager) placeSideOrders(ctx context.Context, side string, tokenID string) ([]*order.PendingOrder, error)

// IsWindowExpired 检查窗口是否过期
func (m *OpeningManager) IsWindowExpired() bool

// CancelGridOrders 撤销铺单（用于状态转换）
func (m *OpeningManager) CancelGridOrders(ctx context.Context, side string) error
```

### 2.3 Hedge (对冲逻辑)

```go
// strategy/hedge.go

type HedgeManager struct {
    cfg        *config.HedgeConfig
    position   *position.Tracker
    orderMgr   *order.Manager
    sdk        *polymarket.SDK

    hedgeOrders []*order.PendingOrder  // 当前对冲挂单
    lastReprice time.Time              // 上次重新定价时间
}

// NewHedgeManager 创建对冲管理器
func NewHedgeManager(cfg *config.HedgeConfig, position *position.Tracker, orderMgr *order.Manager, sdk *polymarket.SDK) *HedgeManager

// CheckAndHedge 检查并执行对冲
// 返回值: needHedge bool, err error
func (m *HedgeManager) CheckAndHedge(ctx context.Context) (bool, error)

// calcHedgePrice 计算对冲价格（基于时间和目标成本）
// entryPrice: 已成交的一腿价格
// targetCost: 目标总成本 (e.g., 0.95)
// remainingTime: 距离收盘的剩余时间
func (m *HedgeManager) calcHedgePrice(entryPrice decimal.Decimal, targetCost decimal.Decimal, remainingTime time.Duration) decimal.Decimal

// placeHedgeLadder 布设对冲阶梯单
func (m *HedgeManager) placeHedgeLadder(ctx context.Context, side string, tokenID string, targetSize int64) error

// reprice 重新定价（时间驱动）
func (m *HedgeManager) reprice(ctx context.Context) error

// cancelOppositeGridOrders 取消另一侧的铺单（释放资金）
func (m *HedgeManager) cancelOppositeGridOrders(ctx context.Context, hedgeSide string) error
```

### 2.4 EndGame (收盘处理)

```go
// strategy/endgame.go

type EndGameHandler struct {
    cfg       *config.EndGameConfig
    position  *position.Tracker
    orderMgr  *order.Manager
    sdk       *polymarket.SDK
}

// NewEndGameHandler 创建收盘处理器
func NewEndGameHandler(cfg *config.EndGameConfig, position *position.Tracker, orderMgr *order.Manager, sdk *polymarket.SDK) *EndGameHandler

// Handle 处理收盘逻辑
func (h *EndGameHandler) Handle(ctx context.Context) error

// forceLiquidate 强制平仓
// 用于单腿持仓且价格不利的情况
func (h *EndGameHandler) forceLiquidate(ctx context.Context) error

// shouldPanicSell 判断是否需要恐慌卖出
func (h *EndGameHandler) shouldPanicSell(price decimal.Decimal) bool
```

### 2.5 State (状态管理)

```go
// strategy/state.go

type State int

const (
    StateInit State = iota
    StateOpening    // 开盘铺单阶段
    StateRunning    // 正常运行（监控）
    StateHedging    // 对冲中
    StateEndGame    // 收盘处理
    StateStopped    // 已停止
)

func (s State) String() string

// 状态转换条件
func (s State) CanTransitionTo(next State) bool
```

---

## 3. Position 模块 (`internal/position/`)

### 3.1 Tracker (持仓跟踪器)

```go
// position/tracker.go

type Tracker struct {
    upPosition   int64            // Up 持仓数量
    downPosition int64            // Down 持仓数量
    upAvgPrice   decimal.Decimal  // Up 平均成本
    downAvgPrice decimal.Decimal  // Down 平均成本

    mu           sync.RWMutex

    sdk          *polymarket.SDK
    marketCfg    *config.MarketConfig
}

// NewTracker 创建持仓跟踪器
func NewTracker(sdk *polymarket.SDK, marketCfg *config.MarketConfig) *Tracker

// GetNetPosition 获取净持仓
// Net = Up - Down
// 正值: Long Up (需要买 Down 对冲)
// 负值: Long Down (需要买 Up 对冲)
func (t *Tracker) GetNetPosition() int64

// GetPosition 获取指定方向的持仓
func (t *Tracker) GetPosition(side string) int64

// GetAvgPrice 获取指定方向的平均成本
func (t *Tracker) GetAvgPrice(side string) decimal.Decimal

// UpdateFromTrade 根据成交更新持仓
func (t *Tracker) UpdateFromTrade(side string, size int64, price decimal.Decimal)

// SyncFromChain 从链上同步持仓（定时任务）
func (t *Tracker) SyncFromChain(ctx context.Context) error

// AfterMerge 合并后更新持仓
func (t *Tracker) AfterMerge(size int64)

// IsBalanced 检查是否平衡
func (t *Tracker) IsBalanced() bool

// GetMergeableSize 获取可合并数量
// 返回 min(upPosition, downPosition)
func (t *Tracker) GetMergeableSize() int64
```

### 3.2 Types (数据结构)

```go
// position/types.go

type Position struct {
    Side     string          `json:"side"`      // "UP" / "DOWN"
    Size     int64           `json:"size"`      // 持仓数量
    AvgPrice decimal.Decimal `json:"avg_price"` // 平均成本
    PnL      decimal.Decimal `json:"pnl"`       // 未实现盈亏
}

type PositionSnapshot struct {
    Up        Position        `json:"up"`
    Down      Position        `json:"down"`
    Net       int64           `json:"net"`       // 净持仓
    Timestamp time.Time       `json:"timestamp"`
}
```

---

## 4. Order 模块 (`internal/order/`)

### 4.1 Manager (订单管理器)

```go
// order/manager.go

type Manager struct {
    sdk         *polymarket.SDK
    marketCfg   *config.MarketConfig

    activeOrders map[string]*ActiveOrder  // orderID -> order
    mu           sync.RWMutex
}

// NewManager 创建订单管理器
func NewManager(sdk *polymarket.SDK, marketCfg *config.MarketConfig) *Manager

// CreateOrder 创建订单
func (m *Manager) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*ActiveOrder, error)

// CreateOrders 批量创建订单
func (m *Manager) CreateOrders(ctx context.Context, reqs []*CreateOrderRequest) ([]*ActiveOrder, error)

// CancelOrder 取消订单
func (m *Manager) CancelOrder(ctx context.Context, orderID string) error

// CancelOrders 批量取消订单
func (m *Manager) CancelOrders(ctx context.Context, orderIDs []string) error

// CancelAllBySide 取消某一侧的所有订单
func (m *Manager) CancelAllBySide(ctx context.Context, side string) error

// GetActiveOrders 获取活跃订单
func (m *Manager) GetActiveOrders() []*ActiveOrder

// GetActiveOrdersBySide 获取某一侧的活跃订单
func (m *Manager) GetActiveOrdersBySide(side string) []*ActiveOrder

// SyncOrders 同步订单状态（从 API）
func (m *Manager) SyncOrders(ctx context.Context) error

// OnOrderFilled 订单成交回调
func (m *Manager) OnOrderFilled(orderID string, filledSize int64, filledPrice decimal.Decimal)
```

### 4.2 Ladder (阶梯单生成)

```go
// order/ladder.go

// GenerateLadderOrders 生成阶梯订单请求
// levels: 阶梯配置
// side: BUY / SELL
// tokenID: CLOB Token ID
// priceAdjust: 价格调整函数（用于对冲时的动态定价）
func GenerateLadderOrders(
    levels []config.LadderLevel,
    side string,
    tokenID string,
    priceAdjust func(basePrice decimal.Decimal) decimal.Decimal,
) []*CreateOrderRequest

// GenerateHedgeLadder 生成对冲阶梯订单
// entryPrice: 已成交价格
// targetCost: 目标总成本
// targetSize: 对冲数量
// remainingTime: 剩余时间
func GenerateHedgeLadder(
    entryPrice decimal.Decimal,
    targetCost decimal.Decimal,
    targetSize int64,
    remainingTime time.Duration,
    side string,
    tokenID string,
) []*CreateOrderRequest
```

### 4.3 Types (数据结构)

```go
// order/types.go

type CreateOrderRequest struct {
    TokenID  string          `json:"token_id"`
    Side     string          `json:"side"`      // BUY / SELL
    Price    decimal.Decimal `json:"price"`
    Size     int64           `json:"size"`
    Type     string          `json:"type"`      // GTC / GTD
    PostOnly bool            `json:"post_only"` // Maker 模式
}

type ActiveOrder struct {
    OrderID     string          `json:"order_id"`
    TokenID     string          `json:"token_id"`
    Side        string          `json:"side"`
    Price       decimal.Decimal `json:"price"`
    OrigSize    int64           `json:"orig_size"`
    FilledSize  int64           `json:"filled_size"`
    Status      string          `json:"status"`  // LIVE / MATCHED / CANCELED
    CreatedAt   time.Time       `json:"created_at"`

    Purpose     OrderPurpose    `json:"purpose"` // 订单用途（铺单/对冲）
}

type OrderPurpose string

const (
    PurposeGrid  OrderPurpose = "grid"   // 开盘铺单
    PurposeHedge OrderPurpose = "hedge"  // 对冲单
)

type PendingOrder struct {
    Request   *CreateOrderRequest
    Response  *ActiveOrder
    Submitted bool
    Error     error
}
```

---

## 5. Risk 模块 (`internal/risk/`)

### 5.1 Controller (风控器)

```go
// risk/control.go

type Controller struct {
    cfg      *config.StrategyConfig
    position *position.Tracker

    dailyPnL     decimal.Decimal  // 当日盈亏
    tradesToday  int              // 当日交易次数
}

// NewController 创建风控器
func NewController(cfg *config.StrategyConfig, position *position.Tracker) *Controller

// CheckOrderAllowed 检查是否允许下单
func (c *Controller) CheckOrderAllowed(req *order.CreateOrderRequest) (bool, string)

// CheckPositionLimit 检查持仓限制
func (c *Controller) CheckPositionLimit(side string, addSize int64) bool

// CheckSpreadSafe 检查价差安全
// 确保 bidUp + bidDown <= 1.0 - initialSpread
func (c *Controller) CheckSpreadSafe(bidUp, bidDown decimal.Decimal) bool

// CheckPanicCondition 检查恐慌条件
func (c *Controller) CheckPanicCondition(currentPrice decimal.Decimal) bool

// RecordTrade 记录交易（用于统计）
func (c *Controller) RecordTrade(pnl decimal.Decimal)

// GetDailyPnL 获取当日盈亏
func (c *Controller) GetDailyPnL() decimal.Decimal
```

### 5.2 Limits (限制参数)

```go
// risk/limits.go

type Limits struct {
    MaxPositionPerSide  int64           // 单侧最大持仓
    MaxNetExposure      int64           // 最大净敞口
    MaxDailyLoss        decimal.Decimal // 当日最大亏损
    MaxOrdersPerMinute  int             // 每分钟最大订单数
    MinOrderSize        int64           // 最小订单数量
    MaxOrderSize        int64           // 最大订单数量
}

// DefaultLimits 默认限制
func DefaultLimits() *Limits

// Validate 验证订单是否符合限制
func (l *Limits) Validate(req *order.CreateOrderRequest) error
```

---

## 6. Market 模块 (`internal/market/`)

### 6.1 Detector (市场检测)

```go
// market/detector.go

type Detector struct {
    sdk       *polymarket.SDK
    marketCfg *config.MarketConfig
}

// NewDetector 创建市场检测器
func NewDetector(sdk *polymarket.SDK, marketCfg *config.MarketConfig) *Detector

// GetMarketStatus 获取市场状态
func (d *Detector) GetMarketStatus(ctx context.Context) (*MarketStatus, error)

// IsMarketActive 检查市场是否活跃
func (d *Detector) IsMarketActive(ctx context.Context) (bool, error)

// GetTimeToClose 获取距离收盘时间
func (d *Detector) GetTimeToClose(ctx context.Context) (time.Duration, error)

// IsAcceptingOrders 检查市场是否接受订单
func (d *Detector) IsAcceptingOrders(ctx context.Context) (bool, error)
```

### 6.2 Lifecycle (生命周期)

```go
// market/lifecycle.go

type MarketStatus struct {
    MarketID        string        `json:"market_id"`
    Active          bool          `json:"active"`
    AcceptingOrders bool          `json:"accepting_orders"`
    EndDate         time.Time     `json:"end_date"`
    TimeToClose     time.Duration `json:"time_to_close"`
    Phase           MarketPhase   `json:"phase"`
}

type MarketPhase string

const (
    PhaseOpening   MarketPhase = "opening"   // 开盘阶段
    PhaseTrading   MarketPhase = "trading"   // 交易阶段
    PhaseClosing   MarketPhase = "closing"   // 收盘阶段
    PhaseClosed    MarketPhase = "closed"    // 已关闭
    PhaseResolved  MarketPhase = "resolved"  // 已结算
)

// GetPhase 根据时间计算当前阶段
func GetPhase(endDate time.Time, closeWindow time.Duration) MarketPhase
```

---

## 7. 模块依赖关系

```
                    ┌──────────────────┐
                    │      config      │
                    └────────┬─────────┘
                             │
              ┌──────────────┼──────────────┐
              ▼              ▼              ▼
       ┌──────────┐   ┌──────────┐   ┌──────────┐
       │ position │   │   order  │   │   risk   │
       └────┬─────┘   └────┬─────┘   └────┬─────┘
            │              │              │
            └──────────────┼──────────────┘
                           ▼
                    ┌──────────────┐
                    │   strategy   │
                    │   (engine)   │
                    └──────┬───────┘
                           │
              ┌────────────┼────────────┐
              ▼            ▼            ▼
       ┌──────────┐ ┌──────────┐ ┌──────────┐
       │ opening  │ │  hedge   │ │ endgame  │
       └──────────┘ └──────────┘ └──────────┘
                           │
                           ▼
                    ┌──────────────┐
                    │    market    │
                    └──────────────┘
```

---

## 8. 下一步

- [03_config.md](./03_config.md) - 配置文件说明
- [04_flow.md](./04_flow.md) - 执行流程详解
- [05_risk.md](./05_risk.md) - 风控机制
