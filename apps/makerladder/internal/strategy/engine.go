package strategy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	appconfig "github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/lifecycle"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/marketinfo"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/merge"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	sdkconfig "github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

const (
	defaultStateCheckInterval   = 1 * time.Second
	defaultTradeSyncInterval    = 1 * time.Second
	defaultOrderSyncInterval    = 1 * time.Second
	defaultPositionSyncInterval = 15 * time.Second
	defaultFailureThreshold     = 3
)

// Engine runs the makerladder strategy core loop.
type Engine struct {
	cfg       *appconfig.Config
	sdk       *polymarket.SDK
	proxyAddr common.Address

	marketWatcher *MarketWatcher
	opening       *OpeningManager
	hedge         *HedgeManager
	endgame       *EndGameHandler
	mergeMgr      *merge.Manager
	lifecycleMgr  *lifecycle.Manager
	orderMgr      *order.Manager
	position      *position.Tracker

	openWindow   time.Duration
	closeWindow  time.Duration
	pollInterval time.Duration
	hedgeRetry   time.Duration

	state   State
	stateMu sync.RWMutex

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	tradeMu     sync.Mutex
	lastTradeID string

	failMu        sync.Mutex
	failures      int
	paused        bool
	lastFailureAt time.Time

	statsMu sync.Mutex
	stats   EngineStats

	marketMu   sync.RWMutex
	marketInfo *marketinfo.MarketInfo
}

func NewEngine(cfg *appconfig.Config) (*Engine, error) {
	if cfg == nil {
		return nil, errors.New("config is required")
	}

	openWindow, closeWindow, pollInterval := cfg.Strategy.ParsedDurations()
	hedgeRetry := cfg.Strategy.HedgeRetryDuration()

	return &Engine{
		cfg:          cfg,
		proxyAddr:    common.HexToAddress(cfg.Account.Builder.Address),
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
		slog.Info("[engine] merge manager started", "threshold", e.cfg.Strategy.Merge.MergeThreshold)
	}

	// Initialize lifecycle manager for market rotation
	e.lifecycleMgr = lifecycle.NewManager(&e.cfg.Strategy.Lifecycle, &e.cfg.Strategy.Market, e.sdk, e.position)

	// If auto-rotate is enabled and base_slug is set, find current market
	if e.lifecycleMgr.IsAutoRotateEnabled() && e.cfg.Strategy.Market.BaseSlug != "" {
		if info, err := e.lifecycleMgr.FindCurrentMarket(e.ctx); err != nil {
			slog.Warn("[engine] failed to find current market, using config values", "error", err)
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

	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.run()
	}()

	slog.Info("[engine] started", "market_id", e.getMarketInfo().MarketID)
	e.logProxyWalletBalance()
	return nil
}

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

	e.cancel()
	e.wg.Wait()

	if e.sdk != nil {
		e.sdk.Close()
	}
	e.setState(StateStopped)
	slog.Info("[engine] stopped", "reason", reason)
	e.writeStats(reason)
	return nil
}

func (e *Engine) run() {
	ticker := time.NewTicker(defaultStateCheckInterval)
	tradeTicker := time.NewTicker(defaultTradeSyncInterval)
	hedgeTicker := time.NewTicker(e.hedgeRetry)
	orderTicker := time.NewTicker(defaultOrderSyncInterval)
	positionTicker := time.NewTicker(defaultPositionSyncInterval)
	defer ticker.Stop()
	defer tradeTicker.Stop()
	defer hedgeTicker.Stop()
	defer orderTicker.Stop()
	defer positionTicker.Stop()

	for {
		select {
		case <-ticker.C:
			e.checkStateTransition()
		case <-tradeTicker.C:
			e.syncTrades()
		case <-hedgeTicker.C:
			e.checkAndHedge()
		case <-orderTicker.C:
			e.syncOrders()
		case <-positionTicker.C:
			e.syncPositions()
		case <-e.ctx.Done():
			return
		}
	}
}

func (e *Engine) checkStateTransition() {
	snapshot := e.marketWatcher.GetSnapshot()
	if snapshot.Err != nil {
		slog.Warn("[engine] market snapshot error", "market_id", snapshot.MarketID, "error", snapshot.Err)
		return
	}

	if snapshot.Start.IsZero() || snapshot.End.IsZero() {
		return
	}

	// Verify snapshot belongs to current market
	info := e.getMarketInfo()
	if info != nil && snapshot.MarketID != info.MarketID {
		slog.Debug("[engine] ignoring stale snapshot", "got", snapshot.MarketID, "expected", info.MarketID)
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
				slog.Info("[engine] within opening window, proceeding to open",
					"time_since_start", timeSinceStart,
					"open_window", e.openWindow,
				)
			} else {
				// Too late for opening - skip this market and wait for next one
				next = StateWaitingNextMarket
				shouldTransition = true
				slog.Warn("[engine] started too late for current market opening, waiting for next market",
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
			slog.Info("[engine] current market ended, transitioning from waiting state",
				"next_state", next,
			)
		}
	case StateMarketSwitch:
		// Market switch is handled in onStateEnter, which transitions to StateInit
		// This case handles any stuck situations
	}

	if shouldTransition && next != current {
		e.transitionTo(next)
	}
}

func (e *Engine) transitionTo(next State) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()

	if !e.state.CanTransitionTo(next) {
		slog.Warn("[engine] invalid state transition", "from", e.state, "to", next)
		return
	}

	prev := e.state
	e.state = next
	slog.Info("[engine] state transition", "from", prev, "to", next)

	go e.onStateEnter(next)
}

func (e *Engine) onStateEnter(state State) {
	switch state {
	case StateOpening:
		ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
		defer cancel()

		// Redeem any remaining tokens from the previous market first
		if e.lifecycleMgr != nil {
			if err := e.lifecycleMgr.RedeemPreviousMarket(ctx); err != nil {
				slog.Warn("[engine] previous market redeem failed", "error", err)
				// Continue with opening even if redeem fails
			}
		}

		placed, err := e.opening.PlaceGrid(ctx)
		if err != nil {
			slog.Error("[engine] opening grid failed", "error", err)
			e.recordFailure("opening", err)
			return
		}
		e.recordSuccess()
		e.addOrdersPlaced(placed)
	case StateEndGame:
		ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
		defer cancel()
		if err := e.endgame.Handle(ctx); err != nil {
			slog.Error("[engine] endgame failed", "error", err)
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
		e.stop("market_end")
	}
}

func (e *Engine) handleMarketSwitch() {
	slog.Info("[engine] handling market switch")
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
		slog.Error("[engine] market end handling failed", "error", err)
		e.recordFailure("market_switch", err)
	}

	// Prepare next market
	if _, err := e.lifecycleMgr.PrepareNextMarket(ctx); err != nil {
		slog.Error("[engine] failed to prepare next market", "error", err)
		e.transitionTo(StateStopped)
		return
	}

	// Switch to next market
	nextInfo, err := e.lifecycleMgr.SwitchToNextMarket()
	if err != nil {
		slog.Error("[engine] failed to switch to next market", "error", err)
		e.transitionTo(StateStopped)
		return
	}

	// Update dependent components
	funder := ""
	if e.cfg.Account.Builder != nil {
		funder = e.cfg.Account.Builder.Address
	}
	e.setMarketInfo(nextInfo, funder)
	e.marketWatcher.UpdateMarketID(e.getMarketInfo().MarketID)
	e.orderMgr.Reset()

	slog.Info("[engine] switched to next market",
		"market_id", e.getMarketInfo().MarketID,
		"slug", e.getMarketInfo().Slug,
	)

	// Transition back to Init state to wait for new market to start
	e.transitionTo(StateInit)
}

func (e *Engine) checkAndHedge() {
	state := e.getState()
	if state != StateRunning && state != StateHedging {
		return
	}
	snapshot := e.marketWatcher.GetSnapshot()
	if snapshot.End.IsZero() || snapshot.Start.IsZero() {
		return
	}
	remaining := snapshot.End.Sub(time.Now())
	total := snapshot.End.Sub(snapshot.Start)

	ctx, cancel := context.WithTimeout(e.ctx, 20*time.Second)
	defer cancel()
	placed, err := e.hedge.CheckAndHedge(ctx, remaining, total)
	if err != nil {
		slog.Warn("[engine] hedge check failed", "error", err)
		e.recordFailure("hedge", err)
		return
	}
	if placed > 0 {
		e.recordSuccess()
		e.addHedgeOrdersPlaced(placed)
	}
}

// syncTrades 同步成交记录并更新仓位
//
// 流程:
//  1. 拉取最近50条成交记录
//  2. 从旧到新遍历，跳过已处理的成交
//  3. 更新仓位 (position.ApplyTrade)
//  4. 计算可合并数量 (min(upSize, downSize))
//  5. 触发 merge 队列
//  6. 有新成交时立即触发对冲检查
func (e *Engine) syncTrades() {
	if e.sdk == nil {
		return
	}

	// 1. 拉取成交记录
	reqCtx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()

	conditionId := e.getMarketInfo().ConditionID
	trades, err := e.sdk.Trading.GetTradesByMarket(reqCtx, conditionId, 50)
	if err != nil {
		slog.Warn("[engine] sync trades failed", "error", err)
		return
	}
	if len(trades) == 0 {
		return
	}

	var newTradesCount int
	var mergeableSize int64

	// 2-4. 处理成交记录 (加锁保护)
	func() {
		e.tradeMu.Lock()
		defer e.tradeMu.Unlock()

		// trades[0] 是最新的，记录为 newestID
		newestID := trades[0].ID
		seenLatest := e.lastTradeID

		// 首次同步，仅记录位置，不处理历史成交
		if seenLatest == "" {
			e.lastTradeID = newestID
			return
		}

		// 从旧到新遍历 (trades 按时间倒序，所以从末尾开始)
		for i := len(trades) - 1; i >= 0; i-- {
			trade := trades[i]

			// 跳过已处理的成交
			if trade.ID == seenLatest {
				continue
			}

			// 检查成交状态：只有 MATCHED/MINED/CONFIRMED 才认为是有效成交
			if !trading.IsTradeStatusValid(trade.Status) {
				continue
			}

			// 解析成交数据
			size, price, ok := parseTradeNumbers(trade.Size, trade.Price)
			if !ok {
				continue
			}
			outcome := normalizeOutcome(trade.Outcome) // UP 或 DOWN
			if outcome == "" {
				continue
			}

			// 记录新成交日志
			slog.Info("[engine] new trade",
				"conditionId", conditionId,
				"outcome", outcome,
				"side", strings.ToUpper(trade.Side),
				"price", price.String(),
				"size", size,
				"status", trade.Status)

			// 更新仓位: BUY 增加持仓，SELL 减少持仓
			e.position.ApplyTrade(outcome, strings.ToUpper(trade.Side), size, price)
			e.addTradesProcessed(1)
			newTradesCount++

			// 计算可合并数量 = min(upSize, downSize)
			upSize := e.position.UpSize()
			downSize := e.position.DownSize()
			if upSize > 0 && downSize > 0 {
				if upSize < downSize {
					mergeableSize = upSize
				} else {
					mergeableSize = downSize
				}
			}
		}

		// 更新已处理位置
		e.lastTradeID = newestID
	}()

	// 5. 有配平仓位时加入 merge 队列
	if mergeableSize > 0 && e.mergeMgr != nil {
		e.mergeMgr.QueueMerge(mergeableSize, false)
	}

	// 6. 有新成交时立即触发状态检查（Opening -> Hedging 会自动触发对冲）
	if newTradesCount > 0 {
		slog.Debug("[engine] new trades detected, triggering state check", "count", newTradesCount)
		e.checkStateTransition()
	}
}

func (e *Engine) syncOrders() {
	if e.sdk == nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()

	orders, err := e.sdk.Trading.GetOpenOrders(reqCtx)
	if err != nil {
		slog.Warn("[engine] sync orders failed", "error", err)
		return
	}
	e.orderMgr.SyncFromOpenOrders(orders)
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
		slog.Warn("[engine] sync up position failed", "error", err)
		return
	}
	downBal, err := e.sdk.Polygon.GetTokenBalance(downTokenID, e.proxyAddr)
	if err != nil {
		slog.Warn("[engine] sync down position failed", "error", err)
		return
	}

	// Token decimal=6，需要除以 10^6
	upSize := decimal.NewFromBigInt(upBal, -6).IntPart()
	downSize := decimal.NewFromBigInt(downBal, -6).IntPart()
	e.position.SyncFromBalances(upSize, downSize)
}

func (e *Engine) resolveMarketInfo(ctx context.Context) (*marketinfo.MarketInfo, error) {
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
	return marketinfo.MarketInfoFromMarket(mk)
}

func (e *Engine) setMarketInfo(info *marketinfo.MarketInfo, funder string) {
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

	e.opening = NewOpeningManager(&e.cfg.Strategy.Grid, info, e.orderMgr, e.sdk, e.openWindow, funder)
	e.hedge = NewHedgeManager(&e.cfg.Strategy.Hedge, &e.cfg.Strategy.Grid, info, e.orderMgr, e.position, e.sdk, e.hedgeRetry, funder)
	e.endgame = NewEndGameHandler(&e.cfg.Strategy.EndGame, info, e.position, e.sdk, funder)

	if e.mergeMgr != nil {
		e.mergeMgr.UpdateMarketInfo(info)
	}
}

func (e *Engine) getMarketInfo() *marketinfo.MarketInfo {
	e.marketMu.RLock()
	defer e.marketMu.RUnlock()
	return e.marketInfo
}

func (e *Engine) recordFailure(stage string, err error) {
	e.failMu.Lock()
	defer e.failMu.Unlock()

	e.failures++
	e.lastFailureAt = time.Now().UTC()
	slog.Warn("[engine] failure recorded", "stage", stage, "count", e.failures, "error", err)
	if e.failures >= defaultFailureThreshold && !e.paused {
		e.paused = true
		slog.Error("[engine] circuit breaker triggered", "failures", e.failures)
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

	sdk, err := polymarket.NewSDK(sdkCfg, e.cfg.Account.PrivateKey, int(sigType), builder)
	if err != nil {
		return nil, fmt.Errorf("init sdk: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if _, err := sdk.Trading.CreateOrDeriveAPICredentials(reqCtx); err != nil {
		return nil, fmt.Errorf("create trading credentials: %w", err)
	}

	return sdk, nil
}

func (e *Engine) logProxyWalletBalance() {
	if e.sdk == nil || e.sdk.Polygon == nil {
		return
	}
	if e.cfg.Account.Builder == nil || e.cfg.Account.Builder.Address == "" {
		slog.Warn("[engine] proxy wallet address not configured")
		return
	}

	balanceWei, err := e.sdk.Polygon.GetUSDCBalance(e.proxyAddr)
	if err != nil {
		slog.Warn("[engine] proxy wallet balance check failed", "error", err)
		return
	}
	// USDC has 6 decimals
	balance := decimal.NewFromBigInt(balanceWei, -6)
	slog.Info("[engine] proxy wallet balance", "address", e.proxyAddr.Hex(), "usdc", balance.String())
}

func parseTradeNumbers(sizeStr, priceStr string) (int64, decimal.Decimal, bool) {
	sizeDec, err := decimal.NewFromString(sizeStr)
	if err != nil {
		return 0, decimal.Zero, false
	}
	priceDec, err := decimal.NewFromString(priceStr)
	if err != nil {
		return 0, decimal.Zero, false
	}
	sizeInt := sizeDec.IntPart()
	if sizeInt <= 0 {
		return 0, decimal.Zero, false
	}
	return sizeInt, priceDec, true
}

func normalizeOutcome(outcome string) string {
	switch strings.ToLower(strings.TrimSpace(outcome)) {
	case "up", "yes":
		return "UP"
	case "down", "no":
		return "DOWN"
	default:
		return ""
	}
}
