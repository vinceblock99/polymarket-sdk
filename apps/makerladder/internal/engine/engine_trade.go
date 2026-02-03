package engine

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/tracker"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
)

// ============================================================================
// WebSocket 成交监听
// ============================================================================

// initTradeWatcher 初始化 WebSocket 成交监听
func (e *Engine) initTradeWatcher() error {
	creds := e.sdk.Trading.GetCredentials()
	if creds == nil {
		return errors.New("trading credentials not available")
	}

	watcherConfig := tracker.DefaultWatcherConfig()
	e.watcher = tracker.NewWatcher(watcherConfig, creds, nil) // 使用默认 slog.Logger

	info := e.getMarketInfo()
	e.watcher.SetTokenOutcomes(info.UpTokenID, info.DownTokenID)

	// 设置成交回调 (MATCHED 事件)
	e.watcher.SetOnFill(e.handleFill)

	// 设置上链回调 (MINED 事件，用于更新 mined 仓位)
	e.watcher.SetOnMined(e.handleMined)

	// 设置订单事件回调
	e.watcher.SetOnOrderEvent(e.handleOrderEvent)

	// 设置断连回调
	e.watcher.SetOnDisconnect(e.handleWSDisconnect)

	// 订阅当前市场
	markets := []string{info.ConditionID}
	if err := e.watcher.Subscribe(markets); err != nil {
		return fmt.Errorf("subscribe markets: %w", err)
	}

	// 等待连接建立
	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()
	if err := e.watcher.WaitForConnection(ctx, 30*time.Second); err != nil {
		logger.Warn("[engine] trade watcher connection timeout", "error", err)
		// 不返回错误，允许后台继续尝试连接
	}

	// 设置 Hedge 订单回调，预注册订单 ID 以处理 Taker 成交
	// 此处设置是为首次启动准备（此时 hedge 已存在）。
	if e.hedge != nil {
		e.hedge.SetOnTakerOrder(func(orderID string) {
			e.watcher.RegisterTakerOrder(orderID)
		})
	}

	logger.Info("[engine] trade watcher initialized", "markets", markets)
	return nil
}

// handleFill 处理成交回调（所有订单成交的统一入口 grid & hedge）
//
// 数据来源 (由 FillTracker 统一回调):
//   - Maker 成交: Order UPDATE 消息 → handleOrderUpdate → fillCallback
//   - Taker 成交: Trade MATCHED 消息 → handleTradeMatched → fillCallback
//
// 处理逻辑:
//  1. 校验 fill 数据有效性
//  2. 更新 MATCHED 仓位 (用于 hedge 计算)
//  3. Grid 铺单成交时立即触发对冲检查
//  4. 触发状态检查 (是否进入 EndGame)
//
// 注意: merge 队列在 handleMined 中处理，因为只有上链后的 token 才能 merge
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

	// 更新 MATCHED 仓位 (用于 hedge 计算)
	e.position.ApplyTrade(fill.Outcome, fill.Side, fill.Size, fill.Price)

	// 获取更新后的仓位状态
	upSize := e.position.UpSize()
	downSize := e.position.DownSize()
	net := e.position.GetNetPosition()

	logger.Info("[engine] order fill received",
		"outcome", fill.Outcome,
		"side", fill.Side,
		"price", fill.Price.String(),
		"size", fill.Size,
		"is_maker", fill.IsMaker,
		"up", upSize,
		"down", downSize,
		"net", net,
	)
	e.addTradesProcessed(1)

	// 更新最大净敞口统计
	e.updateMaxNetExposure()

	// Grid 铺单成交时立即触发对冲检查
	if e.isGridFill(fill.OrderID) {
		e.checkAndHedge()
	}

	// 对冲单成交时重置对冲计时器（用于准确计算超时因子）
	if e.isHedgeFill(fill.OrderID) {
		e.hedge.OnHedgeFill()
	}

	// 触发状态检查（是否进入 EndGame）
	e.checkStateTransition()
}

// isGridFill 判断成交是否来自 Grid 铺单
func (e *Engine) isGridFill(orderID string) bool {
	if orderID == "" || e.orderMgr == nil {
		return false
	}
	purpose, exists := e.orderMgr.GetOrderPurpose(orderID)
	return exists && purpose == order.PurposeGrid
}

// isHedgeFill 判断成交是否来自 Hedge 对冲单
func (e *Engine) isHedgeFill(orderID string) bool {
	if orderID == "" || e.orderMgr == nil {
		return false
	}
	purpose, exists := e.orderMgr.GetOrderPurpose(orderID)
	return exists && purpose == order.PurposeHedge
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
	if fill.Size.LessThanOrEqual(decimal.Zero) {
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
func (e *Engine) handleMined(outcome string, side string, size decimal.Decimal) {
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
		if mergeableSize.GreaterThan(decimal.Zero) {
			// QueueMerge 需要整数 size，使用 Round 转换
			e.mergeMgr.QueueMerge(mergeableSize.Round(0).IntPart(), false)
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

// ============================================================================
// 仓位同步
// ============================================================================

// syncPositions 同步链上仓位（兜底机制）
func (e *Engine) syncPositions() {
	if e.sdk == nil || e.sdk.Polygon == nil {
		return
	}

	info := e.getMarketInfo()
	if info == nil {
		return
	}

	// 将 tokenID 字符串转换为 *big.Int
	upTokenID, ok := new(big.Int).SetString(info.UpTokenID, 10)
	if !ok {
		logger.Warn("[engine] invalid up token ID", "token_id", info.UpTokenID)
		return
	}
	downTokenID, ok := new(big.Int).SetString(info.DownTokenID, 10)
	if !ok {
		logger.Warn("[engine] invalid down token ID", "token_id", info.DownTokenID)
		return
	}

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
	// 保留 decimal 精度，避免截断误差
	upSize := decimal.NewFromBigInt(upBal, -6)
	downSize := decimal.NewFromBigInt(downBal, -6)
	e.position.SyncFromBalances(upSize, downSize)
}
