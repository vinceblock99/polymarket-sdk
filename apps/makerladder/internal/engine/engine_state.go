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
	case StateRunning:
		shouldTransition, next = e.checkRunningTransition(now, snapshot)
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
	if timeSinceStart < e.gridWindow {
		// Still within opening window - proceed to place orders
		logger.Info("[engine] within grid window, proceeding to open",
			"time_since_start", timeSinceStart,
			"grid_window", e.gridWindow,
		)
		return true, StateOpening
	}

	// Too late for opening - skip this market and wait for next one
	logger.Warn("[engine] started too late for current market grid window, waiting for next market",
		"time_since_start", timeSinceStart,
		"grid_window", e.gridWindow,
		"market_end", snapshot.End,
	)
	return true, StateWaitingNextMarket
}

// checkRunningTransition 检查 Running 状态的转换条件
func (e *Engine) checkRunningTransition(now time.Time, snapshot MarketSnapshot) (bool, State) {
	// 1. 检查是否超出grid_window，撤销未成交Grid订单
	timeSinceStart := now.Sub(snapshot.Start)
	if timeSinceStart >= e.gridWindow {
		e.cancelGridOrdersOnTimeout(timeSinceStart)
	}

	// 2. 检查是否进入收盘窗口
	if snapshot.End.Sub(now) <= e.closeWindow {
		return true, StateEndGame
	}

	return false, StateRunning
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
		e.transitionTo(StateStopped)
		return
	}
	e.gridPlaceCount++
	e.lastGridPlacedAt = time.Now()
	e.recordSuccess()
	e.addOrdersPlaced(placed)

	// 铺单结束立刻转换到 Running 状态
	e.transitionTo(StateRunning)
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
	e.gridCanceled = false           // 重置Grid超时撤单标志

	// 重新订阅 WebSocket 到新市场 (包括成交和订单簿)
	if e.tradeWatcher != nil {
		e.tradeWatcher.SetTokenOutcomes(nextInfo.UpTokenID, nextInfo.DownTokenID)
		if err := e.tradeWatcher.Resubscribe([]string{nextInfo.ConditionID}); err != nil {
			logger.Error("[engine] failed to resubscribe watcher", "error", err)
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
//
// 触发时机:
//   - Grid 铺单成交时立即触发 (handleFill)
//   - hedgeTicker 定时触发 (兜底保护)
//
// 执行条件:
//   - 仅在 Running 状态下执行
func (e *Engine) checkAndHedge() {
	state := e.getState()
	if state != StateRunning {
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
// 职责：在 gridWindow 时间窗口内，当双侧网格单都已成交时重新铺单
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
	if time.Since(snapshot.Start) >= e.gridWindow {
		return // 已超出网格窗口
	}

	// 3. 状态检查
	state := e.getState()
	if state != StateRunning {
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
	logger.Info("[engine] grid orders fully filled within grid window, placing new grid")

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

// cancelGridOrdersOnTimeout 在超出grid_window后撤销未成交的Grid订单
// 职责：防止单边行情继续吃旧Grid单，限制净敞口风险
// 特性：只执行一次（通过 gridCanceled 标志位）
func (e *Engine) cancelGridOrdersOnTimeout(timeSinceStart time.Duration) {
	// 1. 避免重复撤单
	if e.gridCanceled {
		return
	}

	// 2. 检查依赖组件
	if e.orderMgr == nil || e.marketInfo == nil {
		e.gridCanceled = true
		return
	}

	// 3. 检查是否有活跃Grid订单
	gridOrders := e.orderMgr.ActiveOrdersByPurpose(order.PurposeGrid)
	if len(gridOrders) == 0 {
		// 没有Grid订单，标记已处理
		e.gridCanceled = true
		return
	}

	// 4. 计算未成交的UP/DOWN订单数量
	var upCount, downCount int
	for _, o := range gridOrders {
		if o.TokenID == e.marketInfo.UpTokenID {
			upCount++
		} else if o.TokenID == e.marketInfo.DownTokenID {
			downCount++
		}
	}

	logger.Info("[engine] grid window expired, canceling remaining grid orders",
		"time_since_start", timeSinceStart,
		"grid_window", e.gridWindow,
		"total_orders", len(gridOrders),
		"up_orders", upCount,
		"down_orders", downCount,
	)

	// 5. 撤销订单
	ctx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()

	resp, err := e.orderMgr.CancelOrders(ctx, order.CollectOrderIDs(gridOrders))
	if err != nil {
		logger.Error("[engine] cancel grid orders failed", "error", err)
		return
	}

	// 6. 记录撤单结果
	if resp != nil {
		if len(resp.Canceled) > 0 {
			logger.Info("[engine] grid orders canceled",
				"count", len(resp.Canceled),
				"total_orders", len(gridOrders),
			)
		}
		if len(resp.NotCanceled) > 0 {
			logger.Warn("[engine] some grid orders failed to cancel",
				"count", len(resp.NotCanceled),
				"total_orders", len(gridOrders),
			)
		}
	}

	// 7. 标记已撤单
	e.gridCanceled = true
}
