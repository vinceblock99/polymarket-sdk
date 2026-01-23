package engine

import (
	"context"
	"fmt"
	"strings"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/strategy"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	sdkconfig "github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
)

// ============================================================================
// SDK 初始化
// ============================================================================

// initSDK 初始化 Polymarket SDK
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

// logProxyWalletBalance 记录 Proxy Wallet 余额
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

// ============================================================================
// 市场信息管理
// ============================================================================

// resolveMarketInfo 解析市场信息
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

// setMarketInfo 设置市场信息并初始化相关管理器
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

// getMarketInfo 获取当前市场信息
func (e *Engine) getMarketInfo() *types.MarketInfo {
	e.marketMu.RLock()
	defer e.marketMu.RUnlock()
	return e.marketInfo
}

// ============================================================================
// 状态管理
// ============================================================================

// getState 获取当前状态
func (e *Engine) getState() State {
	e.stateMu.RLock()
	defer e.stateMu.RUnlock()
	return e.state
}

// setState 设置当前状态 (不检查转换规则)
func (e *Engine) setState(state State) {
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	e.state = state
}

// ============================================================================
// 熔断机制
// ============================================================================

// recordFailure 记录失败并检查熔断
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

// recordSuccess 记录成功，重置失败计数
func (e *Engine) recordSuccess() {
	e.failMu.Lock()
	defer e.failMu.Unlock()
	e.failures = 0
}

// ============================================================================
// 统计管理
// ============================================================================

// addOrdersPlaced 增加网格订单计数
func (e *Engine) addOrdersPlaced(count int) {
	if count <= 0 {
		return
	}
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	e.stats.OrdersPlaced += count
}

// addHedgeOrdersPlaced 增加对冲订单计数
func (e *Engine) addHedgeOrdersPlaced(count int) {
	if count <= 0 {
		return
	}
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	e.stats.HedgeOrdersPlaced += count
}

// addTradesProcessed 增加成交处理计数
func (e *Engine) addTradesProcessed(count int) {
	if count <= 0 {
		return
	}
	e.statsMu.Lock()
	defer e.statsMu.Unlock()
	e.stats.TradesProcessed += count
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
