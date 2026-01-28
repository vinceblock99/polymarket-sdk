package engine

import (
	"context"
	"errors"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
)

// ============================================================================
// 状态机逻辑
// ============================================================================

// checkStateTransition 检查并执行状态转换
// 使用 transitionOnce 互斥锁防止并发调用
func (e *Engine) checkStateTransition() {
	// 防止并发状态检查
	if !e.transitionOnce.TryLock() {
		return // 已有其他 goroutine 在检查，跳过
	}
	defer e.transitionOnce.Unlock()

	if e.marketWatcher == nil {
		return
	}

	snapshot := e.marketWatcher.GetSnapshot()
	if snapshot.Err != nil {
		// 错误去重：只在错误消息变化时输出日志
		errMsg := snapshot.Err.Error()
		if errMsg != e.lastSnapshotErrMsg {
			logger.Warn("[engine] market snapshot error", "market_id", snapshot.MarketID, "error", snapshot.Err)
			e.lastSnapshotErrMsg = errMsg
		}
		return
	}
	// 从错误恢复时清空记录
	if e.lastSnapshotErrMsg != "" {
		logger.Info("[engine] market snapshot recovered", "market_id", snapshot.MarketID)
		e.lastSnapshotErrMsg = ""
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
		shouldTransition, next = e.checkInitTransition(now, snapshot)
	case StateOpening:
		shouldTransition, next = e.checkOpeningTransition(now, snapshot)
	case StateRunning:
		shouldTransition, next = e.checkRunningTransition(now, snapshot)
	case StateHedging:
		shouldTransition, next = e.checkHedgingTransition(now, snapshot)
	case StateEndGame:
		shouldTransition, next = e.checkEndGameTransition(now, snapshot)
	case StateWaitingNextMarket:
		shouldTransition, next = e.checkWaitingTransition(now, snapshot)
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

// checkInitTransition 检查 Init 状态的转换条件
func (e *Engine) checkInitTransition(now time.Time, snapshot MarketSnapshot) (bool, State) {
	if now.Before(snapshot.Start) {
		return false, StateInit
	}

	// Market has started, check if we're still within the opening window
	timeSinceStart := now.Sub(snapshot.Start)
	if timeSinceStart < e.openWindow {
		// Still within opening window - proceed to place orders
		logger.Info("[engine] within opening window, proceeding to open",
			"time_since_start", timeSinceStart,
			"open_window", e.openWindow,
		)
		return true, StateOpening
	}

	// Too late for opening - skip this market and wait for next one
	logger.Warn("[engine] started too late for current market opening, waiting for next market",
		"time_since_start", timeSinceStart,
		"open_window", e.openWindow,
		"market_end", snapshot.End,
	)
	return true, StateWaitingNextMarket
}

// checkOpeningTransition 检查 Opening 状态的转换条件
func (e *Engine) checkOpeningTransition(now time.Time, snapshot MarketSnapshot) (bool, State) {
	// 优先检查是否接近收盘
	if snapshot.End.Sub(now) <= e.closeWindow {
		return true, StateEndGame
	}

	// 有净仓位时立即进入 Hedging 状态，确保铺单成交后立即对冲
	if e.position.GetNetPosition() != 0 {
		return true, StateHedging
	}

	// 开仓窗口结束，进入正常运行
	if now.Sub(snapshot.Start) >= e.openWindow {
		return true, StateRunning
	}

	return false, StateOpening
}

// checkRunningTransition 检查 Running 状态的转换条件
func (e *Engine) checkRunningTransition(now time.Time, snapshot MarketSnapshot) (bool, State) {
	// Check for net exposure -> transition to HEDGING
	if e.position.GetNetPosition() != 0 {
		return true, StateHedging
	}

	// Check for close window
	if snapshot.End.Sub(now) <= e.closeWindow {
		return true, StateEndGame
	}

	return false, StateRunning
}

// checkHedgingTransition 检查 Hedging 状态的转换条件
func (e *Engine) checkHedgingTransition(now time.Time, snapshot MarketSnapshot) (bool, State) {
	// Check for close window first (higher priority)
	if snapshot.End.Sub(now) <= e.closeWindow {
		return true, StateEndGame
	}

	// Check if hedging complete -> transition back to RUNNING
	if e.position.GetNetPosition() == 0 {
		return true, StateRunning
	}

	return false, StateHedging
}

// checkEndGameTransition 检查 EndGame 状态的转换条件
func (e *Engine) checkEndGameTransition(now time.Time, snapshot MarketSnapshot) (bool, State) {
	if !now.After(snapshot.End) {
		return false, StateEndGame
	}

	// If auto-rotate is enabled, switch to MarketSwitch state
	if e.lifecycleMgr != nil && e.lifecycleMgr.IsAutoRotateEnabled() {
		return true, StateMarketSwitch
	}
	return true, StateStopped
}

// checkWaitingTransition 检查 WaitingNextMarket 状态的转换条件
func (e *Engine) checkWaitingTransition(now time.Time, snapshot MarketSnapshot) (bool, State) {
	// Waiting for current market to end before starting on next market
	if !now.After(snapshot.End) {
		return false, StateWaitingNextMarket
	}

	logger.Info("[engine] current market ended, transitioning from waiting state")

	if e.lifecycleMgr != nil && e.lifecycleMgr.IsAutoRotateEnabled() {
		return true, StateMarketSwitch
	}
	return true, StateStopped
}

// transitionTo 执行状态转换
func (e *Engine) transitionTo(next State) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()

	if !e.state.CanTransitionTo(next) {
		logger.Warn("[engine] invalid state transition", "from", e.state, "to", next)
		return
	}

	prev := e.state
	e.state = next
	reason := transitionReason(prev, next)
	logger.Info("[engine] state transition", "from", prev, "to", next, "reason", reason)

	go e.onStateEnter(next)
}

// onStateEnter 状态进入时的处理逻辑
func (e *Engine) onStateEnter(state State) {
	switch state {
	case StateInit, StateRunning, StateWaitingNextMarket:
		// 这些状态进入时不需要特殊处理
	case StateOpening:
		e.handleOpeningEnter()
	case StateEndGame:
		e.handleEndGameEnter()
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

// handleOpeningEnter 处理进入 Opening 状态
// 负责首次铺单，补铺由 checkAndReplaceGrid 处理
func (e *Engine) handleOpeningEnter() {
	if e.opening == nil {
		logger.Error("[engine] opening manager not initialized")
		e.recordFailure("opening", errors.New("opening manager not initialized"))
		return
	}

	// 使用铺单锁防止与 checkAndReplaceGrid 并发
	e.gridPlaceMu.Lock()
	defer e.gridPlaceMu.Unlock()

	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()

	placed, err := e.opening.PlaceGrid(ctx)
	if err != nil {
		logger.Error("[engine] opening grid failed", "error", err)
		e.recordFailure("opening", err)
		return
	}
	e.gridPlaceCount++
	e.lastGridPlacedAt = time.Now()
	e.recordSuccess()
	e.addOrdersPlaced(placed)
}

// handleEndGameEnter 处理进入 EndGame 状态
func (e *Engine) handleEndGameEnter() {
	if e.endgame == nil {
		logger.Error("[engine] endgame handler not initialized")
		e.recordFailure("endgame", errors.New("endgame handler not initialized"))
		return
	}

	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()
	if err := e.endgame.Handle(ctx); err != nil {
		logger.Error("[engine] endgame failed", "error", err)
		e.recordFailure("endgame", err)
		return
	}
	e.recordSuccess()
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
	e.position.Reset()               // 重置仓位追踪器，清除旧市场数据
	e.gridPlaceCount = 0             // 重置铺单计数，新市场从0开始
	e.lastGridPlacedAt = time.Time{} // 重置铺单时间戳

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
	if e.hedge == nil {
		logger.Warn("[engine] hedge manager not initialized, skipping hedge check")
		return
	}
	if e.marketWatcher == nil {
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

// checkAndReplaceGrid 检查是否需要补铺网格单
// 职责：在 openWindow 时间窗口内，当双侧网格单都已成交时重新铺单
// 注意：首次铺单由 handleOpeningEnter 负责，本函数只负责补铺
func (e *Engine) checkAndReplaceGrid() {
	// 1. 首次铺单检查：必须等 handleOpeningEnter 完成首次铺单后才能补铺
	if e.gridPlaceCount == 0 {
		return
	}

	// 2. 时间窗口检查
	if e.marketWatcher == nil {
		return
	}
	snapshot := e.marketWatcher.GetSnapshot()
	if snapshot.Start.IsZero() {
		return
	}
	if time.Since(snapshot.Start) >= e.openWindow {
		return // 已超出开盘窗口
	}

	// 3. 状态检查
	state := e.getState()
	if state != StateOpening && state != StateRunning && state != StateHedging {
		return
	}

	// 4. 净仓位检查：只有净仓位为0时才考虑补铺
	if e.position.GetNetPosition() != 0 {
		return
	}

	// 5. 活跃网格单检查：还有活跃订单时不补铺
	gridOrders := e.orderMgr.ActiveOrdersByPurpose(order.PurposeGrid)
	if len(gridOrders) > 0 {
		return
	}

	// 6. opening 初始化检查
	if e.opening == nil {
		return
	}

	// 7. 铺单锁：TryLock 避免阻塞，如果锁被占用说明正在铺单
	if !e.gridPlaceMu.TryLock() {
		return
	}
	defer e.gridPlaceMu.Unlock()

	// 8. 时间间隔检查：防止短时间内重复铺单
	const minGridInterval = 30 * time.Second
	if time.Since(e.lastGridPlacedAt) < minGridInterval {
		return
	}

	// 双侧网格单都已成交，补铺新网格
	logger.Info("[engine] grid orders fully filled within open window, placing new grid")

	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()

	placed, err := e.opening.PlaceGrid(ctx)
	if err != nil {
		logger.Error("[engine] replace grid failed", "error", err)
		e.recordFailure("replace_grid", err)
		return
	}
	e.gridPlaceCount++
	e.lastGridPlacedAt = time.Now()
	e.recordSuccess()
	e.addOrdersPlaced(placed)
}
