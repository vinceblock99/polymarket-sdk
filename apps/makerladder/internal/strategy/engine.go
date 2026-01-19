package strategy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	appconfig "github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/shopspring/decimal"
)

const (
	defaultStateCheckInterval   = 1 * time.Second
	defaultTradeSyncInterval    = 2 * time.Second
	defaultOrderSyncInterval    = 3 * time.Second
	defaultPositionSyncInterval = 15 * time.Second
	defaultFailureThreshold     = 3
)

// Engine runs the makerladder strategy core loop.
type Engine struct {
	cfg *appconfig.Config
	sdk *polymarket.SDK

	marketWatcher *MarketWatcher
	opening       *OpeningManager
	hedge         *HedgeManager
	endgame       *EndGameHandler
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
}

func NewEngine(cfg *appconfig.Config) (*Engine, error) {
	if cfg == nil {
		return nil, errors.New("config is required")
	}

	openWindow, closeWindow, pollInterval := cfg.Strategy.ParsedDurations()
	hedgeRetry := cfg.Strategy.HedgeRetryDuration()

	return &Engine{
		cfg:          cfg,
		openWindow:   openWindow,
		closeWindow:  closeWindow,
		pollInterval: pollInterval,
		hedgeRetry:   hedgeRetry,
		state:        StateInit,
		stats: EngineStats{
			MarketID:  cfg.Strategy.Market.MarketID,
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
	funder := ""
	if e.cfg.Account.Builder != nil {
		funder = e.cfg.Account.Builder.Address
	}
	e.opening = NewOpeningManager(&e.cfg.Strategy.Grid, &e.cfg.Strategy.Market, e.orderMgr, e.sdk, e.openWindow, funder)
	e.hedge = NewHedgeManager(&e.cfg.Strategy.Hedge, &e.cfg.Strategy.Grid, &e.cfg.Strategy.Market, e.orderMgr, e.position, e.sdk, e.hedgeRetry, funder)
	e.endgame = NewEndGameHandler(&e.cfg.Strategy.EndGame, &e.cfg.Strategy.Market, e.position, e.sdk, funder)

	e.marketWatcher = NewMarketWatcher(e.sdk, e.cfg.Strategy.Market.MarketID, e.pollInterval)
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

	slog.Info("engine started", "market_id", e.cfg.Strategy.Market.MarketID)
	e.logCollateralBalance()
	return nil
}

func (e *Engine) Stop() error {
	if e.cancel == nil {
		return nil
	}
	e.cancel()
	e.wg.Wait()

	if e.sdk != nil {
		e.sdk.Close()
	}
	e.setState(StateStopped)
	slog.Info("engine stopped")
	e.writeStats("manual_stop")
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
		slog.Warn("market snapshot error", "market_id", snapshot.MarketID, "error", snapshot.Err)
		return
	}

	if snapshot.Start.IsZero() || snapshot.End.IsZero() {
		return
	}

	now := time.Now()
	current := e.getState()
	var next State
	shouldTransition := false

	switch current {
	case StateInit:
		if !now.Before(snapshot.Start) {
			next = StateOpening
			shouldTransition = true
		}
	case StateOpening:
		if now.Sub(snapshot.Start) >= e.openWindow {
			next = StateRunning
			shouldTransition = true
		}
		if snapshot.End.Sub(now) <= e.closeWindow {
			next = StateEndGame
			shouldTransition = true
		}
	case StateRunning:
		if snapshot.End.Sub(now) <= e.closeWindow {
			next = StateEndGame
			shouldTransition = true
		}
	case StateEndGame:
		if now.After(snapshot.End) {
			next = StateStopped
			shouldTransition = true
		}
	}

	if shouldTransition && next != current {
		e.transitionTo(next)
	}
}

func (e *Engine) transitionTo(next State) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()

	if !e.state.CanTransitionTo(next) {
		slog.Warn("invalid state transition", "from", e.state, "to", next)
		return
	}

	prev := e.state
	e.state = next
	slog.Info("state transition", "from", prev, "to", next)

	go e.onStateEnter(next)
}

func (e *Engine) onStateEnter(state State) {
	switch state {
	case StateOpening:
		ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
		defer cancel()
		placed, err := e.opening.PlaceGrid(ctx)
		if err != nil {
			slog.Error("opening grid failed", "error", err)
			e.recordFailure("opening", err)
			return
		}
		e.recordSuccess()
		e.addOrdersPlaced(placed)
	case StateEndGame:
		ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
		defer cancel()
		if err := e.endgame.Handle(ctx); err != nil {
			slog.Error("endgame failed", "error", err)
			e.recordFailure("endgame", err)
			return
		}
		e.recordSuccess()
	case StateStopped:
		e.writeStats("market_end")
	}
}

func (e *Engine) checkAndHedge() {
	if e.getState() != StateRunning {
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
		slog.Warn("hedge check failed", "error", err)
		e.recordFailure("hedge", err)
		return
	}
	if placed > 0 {
		e.recordSuccess()
		e.addHedgeOrdersPlaced(placed)
	}
}

func (e *Engine) syncTrades() {
	if e.sdk == nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()

	trades, err := e.sdk.Trading.GetTradesByMarket(reqCtx, e.cfg.Strategy.Market.MarketID, 50)
	if err != nil {
		slog.Warn("sync trades failed", "error", err)
		return
	}
	if len(trades) == 0 {
		return
	}

	e.tradeMu.Lock()
	defer e.tradeMu.Unlock()

	newestID := trades[0].ID
	seenLatest := e.lastTradeID
	if seenLatest == "" {
		e.lastTradeID = newestID
		return
	}

	for i := len(trades) - 1; i >= 0; i-- {
		trade := trades[i]
		if trade.ID == seenLatest {
			continue
		}
		size, price, ok := parseTradeNumbers(trade.Size, trade.Price)
		if !ok {
			continue
		}
		outcome := normalizeOutcome(trade.Outcome)
		if outcome == "" {
			continue
		}
		e.position.ApplyTrade(outcome, strings.ToUpper(trade.Side), size, price)
		e.addTradesProcessed(1)
	}
	e.lastTradeID = newestID
}

func (e *Engine) logCollateralBalance() {
	if e.sdk == nil {
		return
	}
	ctx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()
	balance, err := e.sdk.Trading.GetCollateralBalance(ctx)
	if err != nil {
		slog.Warn("collateral balance check failed", "error", err)
		return
	}
	slog.Info("collateral balance", "balance", balance.Balance.String(), "allowance", balance.Allowance.String())
}

func (e *Engine) syncOrders() {
	if e.sdk == nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()

	orders, err := e.sdk.Trading.GetOpenOrders(reqCtx)
	if err != nil {
		slog.Warn("sync orders failed", "error", err)
		return
	}
	e.orderMgr.SyncFromOpenOrders(orders)
}

func (e *Engine) syncPositions() {
	if e.sdk == nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()

	upBal, err := e.sdk.Trading.GetConditionalBalance(reqCtx, e.cfg.Strategy.Market.UpTokenID)
	if err != nil {
		slog.Warn("sync up position failed", "error", err)
		return
	}
	downBal, err := e.sdk.Trading.GetConditionalBalance(reqCtx, e.cfg.Strategy.Market.DownTokenID)
	if err != nil {
		slog.Warn("sync down position failed", "error", err)
		return
	}

	upSize := upBal.Balance.IntPart()
	downSize := downBal.Balance.IntPart()
	e.position.SyncFromBalances(upSize, downSize)
}

func (e *Engine) recordFailure(stage string, err error) {
	e.failMu.Lock()
	defer e.failMu.Unlock()

	e.failures++
	e.lastFailureAt = time.Now().UTC()
	slog.Warn("strategy failure recorded", "stage", stage, "count", e.failures, "error", err)
	if e.failures >= defaultFailureThreshold && !e.paused {
		e.paused = true
		slog.Error("circuit breaker triggered, pausing service", "failures", e.failures)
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
	sdkCfg := polymarket.DefaultConfig()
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
