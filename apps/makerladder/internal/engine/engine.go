package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	appconfig "github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/lifecycle"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/merge"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/strategy"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/tracker"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/pkg/logger"
)

// ============================================================================
// 常量
// ============================================================================

const (
	defaultStateCheckInterval   = 1 * time.Second
	defaultPositionSyncInterval = 15 * time.Second // 仓位校验间隔（兜底机制）
	defaultFailureThreshold     = 3
)

// ============================================================================
// Engine 核心引擎
// ============================================================================

// Engine Makerladder 核心引擎
//
// 职责:
//  1. 状态机管理: Init → Opening → Running → EndGame → MarketSwitch
//  2. 协调子管理器: opening, hedge, endgame, merge, lifecycle
//  3. WebSocket 成交事件处理
//  4. 仓位追踪
//
// 状态流转:
//   - Init: 等待市场开始
//   - Opening: 下网格订单
//   - Running: 正常运行，监控成交，Grid 成交触发对冲
//   - EndGame: 市场即将结束，清理仓位
//   - MarketSwitch: 切换到下一个市场
//   - Stopped: 引擎停止
//
// 文件结构:
//   - engine.go: 核心定义、构造器、生命周期 (Start/Stop)
//   - engine_state.go: 状态机逻辑 (状态转换、状态处理)
//   - engine_trade.go: WebSocket 成交处理
//   - engine_internal.go: 内部辅助方法 (SDK初始化、统计、市场信息)
type Engine struct {
	cfg       *appconfig.Config
	sdk       *polymarket.SDK
	proxyAddr common.Address

	// 子管理器
	marketWatcher *MarketWatcher
	opening       *strategy.OpeningManager
	hedge         *strategy.HedgeManager
	endgame       *strategy.EndGameHandler
	mergeMgr      *merge.Manager
	lifecycleMgr  *lifecycle.Manager
	orderMgr      *order.Manager
	position      *position.Tracker
	tradeWatcher  *tracker.Watcher // WebSocket 成交和订单簿监听

	// 时间窗口配置
	gridWindow   time.Duration
	closeWindow  time.Duration
	pollInterval time.Duration
	hedgeRetry   time.Duration

	// 状态机
	state          State
	stateMu        sync.RWMutex
	transitionOnce sync.Mutex // 防止并发状态转换检查

	// 生命周期控制
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// 熔断机制
	failMu        sync.Mutex
	failures      int
	paused        bool
	lastFailureAt time.Time

	// 统计信息
	statsMu        sync.Mutex
	stats          EngineStats
	maxNetExposure int64 // 最大净敞口 (期间峰值)

	// 市场信息
	marketMu   sync.RWMutex
	marketInfo *types.MarketInfo

	// 铺单控制
	gridPlaceMu      sync.Mutex // 防止并发重复铺单
	gridPlaceCount   int        // 当前市场的铺单次数（市场切换时重置）
	lastGridPlacedAt time.Time  // 上次铺单时间
	gridCanceled     bool       // 标记Grid订单是否已因超时被撤销（市场切换时重置）

	// 日志去重
	lastSnapshotErrMsg string // 上次快照错误消息，用于去重
}

// NewEngine 创建引擎实例
//
// 参数:
//   - cfg: 配置对象 (必须非 nil)
//
// 注意: 必须配置 Account.Builder 才能使用 Proxy Wallet 下单
func NewEngine(cfg *appconfig.Config) (*Engine, error) {
	if cfg == nil {
		return nil, errors.New("config is required")
	}

	gridWindow, closeWindow, pollInterval := cfg.Strategy.ParsedDurations()
	hedgeRetry := cfg.Strategy.HedgeRetryDuration()

	// 解析 Proxy Wallet 地址 (Builder 配置可能为空)
	var proxyAddr common.Address
	if cfg.Account.Builder != nil && cfg.Account.Builder.Address != "" {
		proxyAddr = common.HexToAddress(cfg.Account.Builder.Address)
	}

	return &Engine{
		cfg:          cfg,
		proxyAddr:    proxyAddr,
		gridWindow:   gridWindow,
		closeWindow:  closeWindow,
		pollInterval: pollInterval,
		hedgeRetry:   hedgeRetry,
		state:        StateInit,
		stats: EngineStats{
			StartedAt: time.Now().UTC(),
		},
	}, nil
}

// SetLogDir 设置日志目录 (用于统计文件输出)
// 应在 Start 之前调用
func (e *Engine) SetLogDir(dir string) {
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	e.stats.SetLogDir(dir)
}

// Start 启动引擎
func (e *Engine) Start(ctx context.Context) error {
	if e.ctx != nil {
		return errors.New("engine already started")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	e.ctx, e.cancel = context.WithCancel(ctx)

	// 初始化 SDK
	sdk, err := e.initSDK(e.ctx)
	if err != nil {
		return err
	}
	e.sdk = sdk
	e.orderMgr = order.NewManager(e.sdk)
	e.position = position.NewTracker()

	// 解析市场信息
	info, err := e.resolveMarketInfo(e.ctx)
	if err != nil {
		return err
	}

	// 缓存订单参数 (tickSize, feeRate)，避免每次下单都 HTTP 请求
	if err := e.cacheOrderParams(e.ctx, info); err != nil {
		logger.Warn("[engine] failed to cache order params, will fallback to HTTP", "error", err)
	}

	funder := ""
	if e.cfg.Account.Builder != nil {
		funder = e.cfg.Account.Builder.Address
	}
	e.setMarketInfo(info, funder)

	// 初始化 merge 管理器 (如果启用)
	if e.cfg.Strategy.System.GaslessMerge && e.sdk.Polygon != nil {
		e.mergeMgr = merge.NewManager(&e.cfg.Strategy.Merge, e.getMarketInfo(), e.sdk, e.position, e.proxyAddr)
		e.mergeMgr.Start(e.ctx)
		logger.Info("[engine] merge manager started", "threshold", e.cfg.Strategy.Merge.MergeThreshold)
	}

	// 初始化生命周期管理器
	e.lifecycleMgr = lifecycle.NewManager(&e.cfg.Strategy.Lifecycle, &e.cfg.Strategy.Market, e.sdk, e.position)

	// 如果启用自动轮转且设置了 base_slug，查找当前市场
	if e.lifecycleMgr.IsAutoRotateEnabled() && e.cfg.Strategy.Market.BaseSlug != "" {
		if info, err := e.lifecycleMgr.FindCurrentMarket(e.ctx); err != nil {
			logger.Warn("[engine] failed to find current market, using config values", "error", err)
		} else {
			e.setMarketInfo(info, funder)
		}
	}

	// 启动市场监控
	e.marketWatcher = NewMarketWatcher(e.sdk, e.getMarketInfo().MarketID, e.pollInterval)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.marketWatcher.Start(e.ctx)
	}()

	// 初始化 WebSocket 监听 (成交和订单簿)
	if err := e.initTradeWatcher(); err != nil {
		return fmt.Errorf("init trade watcher: %w", err)
	}

	// 启动主循环
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.run()
	}()

	logger.Info("[engine] started", "market_id", e.getMarketInfo().MarketID)
	e.logProxyWalletBalance()
	return nil
}

// Stop 停止引擎 (外部调用)
func (e *Engine) Stop() error {
	return e.stop("manual_stop")
}

// stop 内部停止方法
func (e *Engine) stop(reason string) error {
	if e.cancel == nil {
		return nil
	}

	// 强制执行待处理的 merge
	if e.mergeMgr != nil {
		e.mergeMgr.ForceFlush()
		e.mergeMgr.Stop()
	}

	// 关闭 WebSocket 连接
	if e.tradeWatcher != nil {
		e.tradeWatcher.Close()
	}

	e.cancel()
	e.wg.Wait()

	if e.sdk != nil {
		e.sdk.Close()
	}
	e.setState(StateStopped)
	logger.Info("[engine] stopped", "reason", reason)
	e.writeStats(reason)
	return nil
}

// run 主循环
func (e *Engine) run() {
	ticker := time.NewTicker(defaultStateCheckInterval)
	hedgeTicker := time.NewTicker(e.hedgeRetry)
	// 注意：移除了 tradeTicker 和 orderTicker，改用 WebSocket 推送
	// positionTicker 保留但降低频率，仅作为兜底校验
	positionTicker := time.NewTicker(defaultPositionSyncInterval)
	defer ticker.Stop()
	defer hedgeTicker.Stop()
	defer positionTicker.Stop()

	for {
		select {
		case <-ticker.C:
			e.checkStateTransition()
			e.checkAndReplaceGrid() // Running 状态下检查是否需要重新铺单
		case <-hedgeTicker.C:
			e.checkAndHedge()
		case <-positionTicker.C:
			// 定期校验仓位（兜底机制，防止 WS 消息丢失）
			e.syncPositions()
		case <-e.ctx.Done():
			return
		}
	}
}
