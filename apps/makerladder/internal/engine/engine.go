package engine

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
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
	sdkconfig "github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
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
//  1. 状态机管理: Init → Opening → Running ↔ Hedging → EndGame → MarketSwitch
//  2. 协调子管理器: opening, hedge, endgame, merge, lifecycle
//  3. WebSocket 成交事件处理
//  4. 仓位追踪
//
// 状态流转:
//   - Init: 等待市场开始
//   - Opening: 下网格订单
//   - Running: 正常运行，监控成交
//   - Hedging: 有净仓位，执行对冲
//   - EndGame: 市场即将结束，清理仓位
//   - MarketSwitch: 切换到下一个市场
//   - Stopped: 引擎停止
type Engine struct {
	cfg       *appconfig.Config
	sdk       *polymarket.SDK
	proxyAddr common.Address

	marketWatcher *MarketWatcher
	opening       *strategy.OpeningManager
	hedge         *strategy.HedgeManager
	endgame       *strategy.EndGameHandler
	mergeMgr      *merge.Manager
	lifecycleMgr  *lifecycle.Manager
	orderMgr      *order.Manager
	position      *position.Tracker
	tradeWatcher  *tracker.Watcher // WebSocket 成交监听

	openWindow   time.Duration
	closeWindow  time.Duration
	pollInterval time.Duration
	hedgeRetry   time.Duration

	state          State
	stateMu        sync.RWMutex
	transitionOnce sync.Mutex // 防止并发状态转换检查

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	failMu        sync.Mutex
	failures      int
	paused        bool
	lastFailureAt time.Time

	statsMu sync.Mutex
	stats   EngineStats

	marketMu   sync.RWMutex
	marketInfo *types.MarketInfo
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

	openWindow, closeWindow, pollInterval := cfg.Strategy.ParsedDurations()
	hedgeRetry := cfg.Strategy.HedgeRetryDuration()

	// 解析 Proxy Wallet 地址 (Builder 配置可能为空)
	var proxyAddr common.Address
	if cfg.Account.Builder != nil && cfg.Account.Builder.Address != "" {
		proxyAddr = common.HexToAddress(cfg.Account.Builder.Address)
	}

	return &Engine{
		cfg:          cfg,
		proxyAddr:    proxyAddr,
		openWindow:   openWindow,
		closeWindow:  closeWindow,
		pollInterval: pollInterval,
		hedgeRetry:   hedgeRetry,
		state:        StateInit,
		stats: EngineStats{
			StartedAt: time.Now().UTC(),
		},
	}, nil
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

	sdk, err := e.initSDK(e.ctx)
	if err != nil {
		return err
	}
	e.sdk = sdk
	e.orderMgr = order.NewManager(e.sdk)
	e.position = position.NewTracker()

	info, err := e.resolveMarketInfo(e.ctx)
	if err != nil {
		return err
	}

	funder := ""
	if e.cfg.Account.Builder != nil {
		funder = e.cfg.Account.Builder.Address
	}
	e.setMarketInfo(info, funder)

	// Initialize merge manager if gasless merge is enabled and Polygon client is available
	if e.cfg.Strategy.System.GaslessMerge && e.sdk.Polygon != nil {
		e.mergeMgr = merge.NewManager(&e.cfg.Strategy.Merge, e.getMarketInfo(), e.sdk, e.position, e.proxyAddr)
		e.mergeMgr.Start(e.ctx)
		logger.Info("[engine] merge manager started", "threshold", e.cfg.Strategy.Merge.MergeThreshold)
	}

	// Initialize lifecycle manager for market rotation
	e.lifecycleMgr = lifecycle.NewManager(&e.cfg.Strategy.Lifecycle, &e.cfg.Strategy.Market, e.sdk, e.position)

	// If auto-rotate is enabled and base_slug is set, find current market
	if e.lifecycleMgr.IsAutoRotateEnabled() && e.cfg.Strategy.Market.BaseSlug != "" {
		if info, err := e.lifecycleMgr.FindCurrentMarket(e.ctx); err != nil {
			logger.Warn("[engine] failed to find current market, using config values", "error", err)
		} else {
			e.setMarketInfo(info, funder)
		}
	}

	e.marketWatcher = NewMarketWatcher(e.sdk, e.getMarketInfo().MarketID, e.pollInterval)
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.marketWatcher.Start(e.ctx)
	}()

	// 初始化 WebSocket 成交监听
	if err := e.initTradeWatcher(); err != nil {
		return fmt.Errorf("init trade watcher: %w", err)
	}

	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.run()
	}()

	logger.Info("[engine] started", "market_id", e.getMarketInfo().MarketID)
	e.logProxyWalletBalance()
	return nil
}

// Stop 停止引擎
func (e *Engine) Stop() error {
	return e.stop("manual_stop")
}

func (e *Engine) stop(reason string) error {
	if e.cancel == nil {
		return nil
	}

	// Force flush pending merges before stopping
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

// checkStateTransition 检查并执行状态转换
// 使用 transitionOnce 互斥锁防止并发调用
func (e *Engine) checkStateTransition() {
	// 防止并发状态检查
	if !e.transitionOnce.TryLock() {
		return // 已有其他 goroutine 在检查，跳过
	}
	defer e.transitionOnce.Unlock()

	snapshot := e.marketWatcher.GetSnapshot()
	if snapshot.Err != nil {
		logger.Warn("[engine] market snapshot error", "market_id", snapshot.MarketID, "error", snapshot.Err)
		return
	}

	if snapshot.Start.IsZero() || snapshot.End.IsZero() {
		return
	}

	// Verify snapshot belongs to current market
	info := e.getMarketInfo()
	if info != nil && snapshot.MarketID != info.MarketID {
		logger.Debug("[engine] ignoring stale snapshot", "got", snapshot.MarketID, "expected", info.MarketID)
		return
	}

	now := time.Now()
	current := e.getState()
	var next State
	shouldTransition := false

	switch current {
	case StateInit:
		if !now.Before(snapshot.Start) {
			// Market has started, check if we're still within the opening window
			timeSinceStart := now.Sub(snapshot.Start)
			if timeSinceStart < e.openWindow {
				// Still within opening window - proceed to place orders
				next = StateOpening
				shouldTransition = true
				logger.Info("[engine] within opening window, proceeding to open",
					"time_since_start", timeSinceStart,
					"open_window", e.openWindow,
				)
			} else {
				// Too late for opening - skip this market and wait for next one
				next = StateWaitingNextMarket
				shouldTransition = true
				logger.Warn("[engine] started too late for current market opening, waiting for next market",
					"time_since_start", timeSinceStart,
					"open_window", e.openWindow,
					"market_end", snapshot.End,
				)
			}
		}
	case StateOpening:
		// 有净仓位时立即进入 Hedging 状态，确保铺单成交后立即对冲
		if e.position.GetNetPosition() != 0 {
			next = StateHedging
			shouldTransition = true
		} else if now.Sub(snapshot.Start) >= e.openWindow {
			next = StateRunning
			shouldTransition = true
		}
		if snapshot.End.Sub(now) <= e.closeWindow {
			next = StateEndGame
			shouldTransition = true
		}
	case StateRunning:
		// Check for net exposure -> transition to HEDGING
		if e.position.GetNetPosition() != 0 {
			next = StateHedging
			shouldTransition = true
		} else if snapshot.End.Sub(now) <= e.closeWindow {
			next = StateEndGame
			shouldTransition = true
		}
	case StateHedging:
		// Check if hedging complete -> transition back to RUNNING
		if e.position.GetNetPosition() == 0 {
			next = StateRunning
			shouldTransition = true
		} else if snapshot.End.Sub(now) <= e.closeWindow {
			next = StateEndGame
			shouldTransition = true
		}
	case StateEndGame:
		if now.After(snapshot.End) {
			// If auto-rotate is enabled, switch to MarketSwitch state
			if e.lifecycleMgr != nil && e.lifecycleMgr.IsAutoRotateEnabled() {
				next = StateMarketSwitch
			} else {
				next = StateStopped
			}
			shouldTransition = true
		}
	case StateWaitingNextMarket:
		// Waiting for current market to end before starting on next market
		if now.After(snapshot.End) {
			if e.lifecycleMgr != nil && e.lifecycleMgr.IsAutoRotateEnabled() {
				next = StateMarketSwitch
			} else {
				next = StateStopped
			}
			shouldTransition = true
			logger.Info("[engine] current market ended, transitioning from waiting state",
				"next_state", next,
			)
		}
	case StateMarketSwitch:
		// Market switch is handled in onStateEnter, which transitions to StateInit
		// This case handles any stuck situations
	case StateStopped:
		// 终止状态，不做任何转换
	}

	if shouldTransition && next != current {
		e.transitionTo(next)
	}
}

func (e *Engine) transitionTo(next State) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()

	if !e.state.CanTransitionTo(next) {
		logger.Warn("[engine] invalid state transition", "from", e.state, "to", next)
		return
	}

	prev := e.state
	e.state = next
	logger.Info("[engine] state transition", "from", prev, "to", next)

	go e.onStateEnter(next)
}

// onStateEnter 状态进入时的处理逻辑
func (e *Engine) onStateEnter(state State) {
	switch state {
	case StateInit, StateRunning, StateWaitingNextMarket:
		// 这些状态进入时不需要特殊处理
	case StateOpening:
		ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
		defer cancel()

		// Redeem any remaining tokens from the previous market first
		if e.lifecycleMgr != nil {
			if err := e.lifecycleMgr.RedeemPreviousMarket(ctx); err != nil {
				logger.Warn("[engine] previous market redeem failed", "error", err)
				// Continue with opening even if redeem fails
			}
		}

		placed, err := e.opening.PlaceGrid(ctx)
		if err != nil {
			logger.Error("[engine] opening grid failed", "error", err)
			e.recordFailure("opening", err)
			return
		}
		e.recordSuccess()
		e.addOrdersPlaced(placed)
	case StateEndGame:
		ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
		defer cancel()
		if err := e.endgame.Handle(ctx); err != nil {
			logger.Error("[engine] endgame failed", "error", err)
			e.recordFailure("endgame", err)
			return
		}
		e.recordSuccess()
	case StateHedging:
		// 进入 Hedging 状态时立即触发对冲，不等 ticker
		e.checkAndHedge()
	case StateMarketSwitch:
		e.handleMarketSwitch()
	case StateStopped:
		if err := e.stop("market_end"); err != nil {
			logger.Error("[engine] stop failed", "error", err)
		}
	}
}

// handleMarketSwitch 处理市场切换
//
// 流程:
//  1. 取消所有订单
//  2. 强制执行待处理的 merge
//  3. 等待市场结算、赎回 token
//  4. 准备下一个市场
//  5. 切换到下一个市场
//  6. 重置相关状态
//  7. 转换到 Init 状态
func (e *Engine) handleMarketSwitch() {
	logger.Info("[engine] handling market switch")
	e.writeStats("market_rotation")

	// 超时设置为 10 秒，因为 HandleMarketEnd 现在是快速返回的
	ctx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()

	// Cancel orders callback
	cancelOrders := func(ctx context.Context) (*trading.CancelResponse, error) {
		return e.orderMgr.CancelAllOrders(ctx)
	}

	// Force merge callback
	forceFlush := func() {
		if e.mergeMgr != nil {
			e.mergeMgr.ForceFlush()
		}
	}

	// Handle market end (cancel orders, merge, wait for resolution, redeem)
	if err := e.lifecycleMgr.HandleMarketEnd(ctx, cancelOrders, forceFlush); err != nil {
		logger.Error("[engine] market end handling failed", "error", err)
		e.recordFailure("market_switch", err)
	}

	// Prepare next market
	if _, err := e.lifecycleMgr.PrepareNextMarket(ctx); err != nil {
		logger.Error("[engine] failed to prepare next market", "error", err)
		e.transitionTo(StateStopped)
		return
	}

	// Switch to next market
	nextInfo, err := e.lifecycleMgr.SwitchToNextMarket()
	if err != nil {
		logger.Error("[engine] failed to switch to next market", "error", err)
		e.transitionTo(StateStopped)
		return
	}

	// Update dependent components
	funder := ""
	if e.cfg.Account.Builder != nil {
		funder = e.cfg.Account.Builder.Address
	}
	e.setMarketInfo(nextInfo, funder)
	e.marketWatcher.UpdateMarketID(ctx, e.getMarketInfo().MarketID)
	e.orderMgr.Reset()
	e.position.Reset() // 重置仓位追踪器，清除旧市场数据

	// 重新订阅 WebSocket 到新市场
	if e.tradeWatcher != nil {
		e.tradeWatcher.SetTokenOutcomes(nextInfo.UpTokenID, nextInfo.DownTokenID)
		if err := e.tradeWatcher.Resubscribe([]string{nextInfo.ConditionID}); err != nil {
			logger.Error("[engine] failed to resubscribe trade watcher", "error", err)
			e.transitionTo(StateStopped)
			return
		}
	}

	logger.Info("[engine] switched to next market",
		"market_id", e.getMarketInfo().MarketID,
		"slug", e.getMarketInfo().Slug,
	)

	// Transition back to Init state to wait for new market to start
	e.transitionTo(StateInit)
}

// checkAndHedge 检查并执行对冲
// 仅在 Running 或 Hedging 状态下执行
func (e *Engine) checkAndHedge() {
	state := e.getState()
	if state != StateRunning && state != StateHedging {
		return
	}
	snapshot := e.marketWatcher.GetSnapshot()
	if snapshot.End.IsZero() || snapshot.Start.IsZero() {
		return
	}
	remaining := time.Until(snapshot.End)
	total := snapshot.End.Sub(snapshot.Start)

	ctx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
	defer cancel()
	placed, err := e.hedge.CheckAndHedge(ctx, remaining, total)
	if err != nil {
		logger.Warn("[engine] hedge check failed", "error", err)
		e.recordFailure("hedge", err)
		return
	}
	if placed > 0 {
		e.recordSuccess()
		e.addHedgeOrdersPlaced(placed)
	}
}

// ============================================================================
// WebSocket 成交监听相关
// ============================================================================

// initTradeWatcher 初始化 WebSocket 成交监听
func (e *Engine) initTradeWatcher() error {
	creds := e.sdk.Trading.GetCredentials()
	if creds == nil {
		return errors.New("trading credentials not available")
	}

	watcherConfig := tracker.DefaultWatcherConfig()
	e.tradeWatcher = tracker.NewWatcher(watcherConfig, creds, nil) // 使用默认 slog.Logger

	info := e.getMarketInfo()
	e.tradeWatcher.SetTokenOutcomes(info.UpTokenID, info.DownTokenID)

	// 设置成交回调 (MATCHED 事件)
	e.tradeWatcher.SetOnFill(e.handleFill)

	// 设置上链回调 (MINED 事件，用于更新 mined 仓位)
	e.tradeWatcher.SetOnMined(e.handleMined)

	// 设置订单事件回调
	e.tradeWatcher.SetOnOrderEvent(e.handleOrderEvent)

	// 设置断连回调
	e.tradeWatcher.SetOnDisconnect(e.handleWSDisconnect)

	// 订阅当前市场
	markets := []string{info.ConditionID}
	if err := e.tradeWatcher.Subscribe(markets); err != nil {
		return fmt.Errorf("subscribe markets: %w", err)
	}

	// 等待连接建立
	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()
	if err := e.tradeWatcher.WaitForConnection(ctx, 30*time.Second); err != nil {
		logger.Warn("[engine] trade watcher connection timeout", "error", err)
		// 不返回错误，允许后台继续尝试连接
	}

	logger.Info("[engine] trade watcher initialized", "markets", markets)
	return nil
}

// handleFill 处理成交回调 (MATCHED 事件)
// 用于更新 MATCHED 仓位，用于 hedge 计算
// 注意：merge 队列在 handleMined 中处理，因为只有上链后的 token 才能 merge
func (e *Engine) handleFill(fill tracker.Fill) {
	// 校验 fill 数据
	if !e.validateFill(fill) {
		logger.Warn("[engine] invalid fill data, skipping",
			"outcome", fill.Outcome,
			"side", fill.Side,
			"size", fill.Size,
		)
		return
	}

	logger.Info("[engine] fill received",
		"outcome", fill.Outcome,
		"side", fill.Side,
		"price", fill.Price.String(),
		"size", fill.Size,
		"is_maker", fill.IsMaker,
	)

	// 更新 MATCHED 仓位 (用于 hedge 计算)
	e.position.ApplyTrade(fill.Outcome, fill.Side, fill.Size, fill.Price)
	e.addTradesProcessed(1)

	// 立即触发状态检查（可能需要进入 Hedging 状态）
	e.checkStateTransition()
}

// validateFill 校验 fill 数据有效性
func (e *Engine) validateFill(fill tracker.Fill) bool {
	// 校验 outcome
	if fill.Outcome != "UP" && fill.Outcome != "DOWN" {
		return false
	}
	// 校验 side
	if fill.Side != "BUY" && fill.Side != "SELL" {
		return false
	}
	// 校验 size
	if fill.Size <= 0 {
		return false
	}
	// 校验 price
	if fill.Price.LessThanOrEqual(decimal.Zero) {
		return false
	}
	return true
}

// handleMined 处理上链回调 (MINED 事件)
// 用于更新 MINED 仓位，用于 merge 计算
func (e *Engine) handleMined(outcome string, side string, size int64) {
	logger.Debug("[engine] trade mined",
		"outcome", outcome,
		"side", side,
		"size", size,
	)

	// 更新 MINED 仓位
	e.position.ApplyMinedTrade(outcome, side, size)

	// 计算可合并数量并推入 merge 队列
	// 使用 MergeableSize() 基于 MINED 仓位计算，确保只合并链上已确认的 token
	if e.mergeMgr != nil {
		mergeableSize := e.position.MergeableSize()
		if mergeableSize > 0 {
			e.mergeMgr.QueueMerge(mergeableSize, false)
		}
	}
}

// handleOrderEvent 处理订单事件回调
func (e *Engine) handleOrderEvent(orderID string, eventType string, originalSize, sizeMatched int64) {
	logger.Debug("[engine] order event",
		"order_id", orderID,
		"event_type", eventType,
		"original_size", originalSize,
		"size_matched", sizeMatched,
	)

	// 通知 OrderManager 更新订单状态
	e.orderMgr.HandleOrderEvent(orderID, eventType, originalSize, sizeMatched)
}

// handleWSDisconnect 处理 WebSocket 断连
func (e *Engine) handleWSDisconnect() {
	logger.Error("[engine] WebSocket disconnected and reconnect failed, entering STOP state")

	// 撤销所有订单
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if _, err := e.orderMgr.CancelAllOrders(ctx); err != nil {
		logger.Error("[engine] failed to cancel orders on disconnect", "error", err)
	}

	// 切换到 STOP 状态
	e.transitionTo(StateStopped)
}

func (e *Engine) syncPositions() {
	if e.sdk == nil || e.sdk.Polygon == nil {
		return
	}

	info := e.getMarketInfo()

	// 将 tokenID 字符串转换为 *big.Int
	upTokenID, _ := new(big.Int).SetString(info.UpTokenID, 10)
	downTokenID, _ := new(big.Int).SetString(info.DownTokenID, 10)

	upBal, err := e.sdk.Polygon.GetTokenBalance(upTokenID, e.proxyAddr)
	if err != nil {
		logger.Warn("[engine] sync up position failed", "error", err)
		return
	}
	downBal, err := e.sdk.Polygon.GetTokenBalance(downTokenID, e.proxyAddr)
	if err != nil {
		logger.Warn("[engine] sync down position failed", "error", err)
		return
	}

	// Token decimal=6，需要除以 10^6
	upSize := decimal.NewFromBigInt(upBal, -6).IntPart()
	downSize := decimal.NewFromBigInt(downBal, -6).IntPart()
	e.position.SyncFromBalances(upSize, downSize)
}

func (e *Engine) resolveMarketInfo(ctx context.Context) (*types.MarketInfo, error) {
	baseSlug := e.cfg.Strategy.Market.BaseSlug
	if strings.TrimSpace(baseSlug) == "" {
		return nil, fmt.Errorf("market.base_slug is required")
	}
	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	mk, err := e.sdk.Markets.GetMarketBySlug(reqCtx, baseSlug)
	if err != nil {
		return nil, err
	}
	return types.MarketInfoFromMarket(mk)
}

func (e *Engine) setMarketInfo(info *types.MarketInfo, funder string) {
	if info == nil {
		return
	}
	e.marketMu.Lock()
	e.marketInfo = info
	e.marketMu.Unlock()

	e.statsMu.Lock()
	e.stats.MarketID = info.MarketID
	e.stats.MarketSlug = info.Slug
	e.statsMu.Unlock()

	e.opening = strategy.NewOpeningManager(&e.cfg.Strategy.Grid, info, e.orderMgr, e.sdk, e.openWindow, funder)
	e.hedge = strategy.NewHedgeManager(&e.cfg.Strategy.Hedge, &e.cfg.Strategy.Grid, info, e.orderMgr, e.position, e.sdk, e.hedgeRetry, funder)
	e.endgame = strategy.NewEndGameHandler(&e.cfg.Strategy.EndGame, info, e.position, e.sdk, funder)

	if e.mergeMgr != nil {
		e.mergeMgr.UpdateMarketInfo(info)
	}
}

func (e *Engine) getMarketInfo() *types.MarketInfo {
	e.marketMu.RLock()
	defer e.marketMu.RUnlock()
	return e.marketInfo
}

func (e *Engine) recordFailure(stage string, err error) {
	e.failMu.Lock()
	defer e.failMu.Unlock()

	e.failures++
	e.lastFailureAt = time.Now().UTC()
	logger.Warn("[engine] failure recorded", "stage", stage, "count", e.failures, "error", err)
	if e.failures >= defaultFailureThreshold && !e.paused {
		e.paused = true
		logger.Error("[engine] circuit breaker triggered", "failures", e.failures)
		e.writeStats("circuit_breaker")
		e.cancel()
	}
}

func (e *Engine) recordSuccess() {
	e.failMu.Lock()
	defer e.failMu.Unlock()
	e.failures = 0
}

func (e *Engine) addOrdersPlaced(count int) {
	if count <= 0 {
		return
	}
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	e.stats.OrdersPlaced += count
}

func (e *Engine) addHedgeOrdersPlaced(count int) {
	if count <= 0 {
		return
	}
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	e.stats.HedgeOrdersPlaced += count
}

func (e *Engine) addTradesProcessed(count int) {
	if count <= 0 {
		return
	}
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	e.stats.TradesProcessed += count
}

func (e *Engine) getState() State {
	e.stateMu.RLock()
	defer e.stateMu.RUnlock()
	return e.state
}

func (e *Engine) setState(state State) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	e.state = state
}

func (e *Engine) initSDK(ctx context.Context) (*polymarket.SDK, error) {
	sigType, err := e.cfg.Account.SignatureTypeValue()
	if err != nil {
		return nil, err
	}

	builder := e.cfg.Account.ToBuilderConfig()
	sdkCfg := sdkconfig.DefaultConfig()
	if !e.cfg.Strategy.System.GaslessMerge || builder == nil {
		sdkCfg.DisablePolygon = true
	}

	// NewSDK 会自动获取 API 凭证
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	sdk, err := polymarket.NewSDK(reqCtx, sdkCfg, e.cfg.Account.PrivateKey, int(sigType), builder)
	if err != nil {
		return nil, fmt.Errorf("init sdk: %w", err)
	}

	return sdk, nil
}

func (e *Engine) logProxyWalletBalance() {
	if e.sdk == nil || e.sdk.Polygon == nil {
		return
	}
	if e.cfg.Account.Builder == nil || e.cfg.Account.Builder.Address == "" {
		logger.Warn("[engine] proxy wallet address not configured")
		return
	}

	balanceWei, err := e.sdk.Polygon.GetUSDCBalance(e.proxyAddr)
	if err != nil {
		logger.Warn("[engine] proxy wallet balance check failed", "error", err)
		return
	}
	// USDC has 6 decimals
	balance := decimal.NewFromBigInt(balanceWei, -6)
	logger.Info("[engine] proxy wallet balance", "address", e.proxyAddr.Hex(), "usdc", balance.String())
}

// writeStats 写入统计信息到文件
func (e *Engine) writeStats(reason string) {
	e.statsMu.Lock()
	stats := e.stats
	e.statsMu.Unlock()

	if stats.MarketID == "" {
		return
	}

	e.failMu.Lock()
	stats.FailureCount = e.failures
	e.failMu.Unlock()

	// Collect position statistics
	if e.position != nil {
		stats.UpSize = e.position.UpSize()
		stats.UpAvgPrice = e.position.UpAvg().Round(4).String()
		stats.DownSize = e.position.DownSize()
		stats.DownAvgPrice = e.position.DownAvg().Round(4).String()
	}

	// Collect market event times
	if info := e.getMarketInfo(); info != nil {
		stats.EventStartTime = info.Start.Format(time.DateTime)
		stats.EventEndTime = info.End.Format(time.DateTime)
	}

	// Collect merge statistics
	if e.mergeMgr != nil {
		totalMerged, totalProfit, mergeCount := e.mergeMgr.Stats()
		stats.TotalMerged = totalMerged
		stats.MergeProfit = totalProfit.String()
		stats.MergeCount = mergeCount
	}

	stats.EndedAt = time.Now().UTC()
	stats.EndReason = reason

	_ = stats.WriteToFile()
}
