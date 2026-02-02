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
	"github.com/polymarket/go-sdk/pkg/slug"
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
	slugPrefix := e.cfg.Strategy.Market.SlugPrefix
	if strings.TrimSpace(slugPrefix) == "" {
		return nil, fmt.Errorf("market.slug_prefix is required")
	}

	// 计算当前市场 slug
	stepSeconds := e.cfg.Strategy.Market.StepSeconds
	if stepSeconds <= 0 {
		stepSeconds = 900
	}
	currentSlug := slug.CalculateCurrentSlug(slugPrefix, stepSeconds)

	reqCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	mk, err := e.sdk.Markets.GetMarketBySlug(reqCtx, currentSlug)
	if err != nil {
		return nil, err
	}
	return types.MarketInfoFromMarket(mk)
}

// setMarketInfo 设置市场信息并初始化相关管理器
//
// 职责:
//  1. 缓存市场订单参数 (tickSize, feeRate)
//  2. 更新市场信息到 engine
//  3. 初始化策略管理器 (opening, hedge, endgame)
//  4. 更新 merge 管理器市场信息
//
// 注意: 必须在 engine.Start() 之后调用 (需要 e.ctx)
func (e *Engine) setMarketInfo(info *types.MarketInfo, funder string) {
	if info == nil {
		return
	}

	// 1. 缓存订单参数 (必须在初始化策略管理器之前，因为它们依赖这些参数)
	if e.ctx != nil && e.sdk != nil {
		ctx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
		defer cancel()
		if err := e.cacheOrderParams(ctx, info); err != nil {
			logger.Warn("[engine] failed to cache order params, will fallback to HTTP", "error", err)
		}
	}

	// 2. 更新市场信息
	e.marketMu.Lock()
	e.marketInfo = info
	e.marketMu.Unlock()

	e.statsMu.Lock()
	e.stats.MarketID = info.MarketID
	e.stats.MarketSlug = info.Slug
	e.statsMu.Unlock()

	// 3. 初始化策略管理器 (依赖已缓存的订单参数)
	e.opening = strategy.NewOpeningManager(&e.cfg.Strategy.Grid, info, e.orderMgr, e.sdk, e.gridWindow, funder)
	e.hedge = strategy.NewHedgeManager(&e.cfg.Strategy.Hedge, &e.cfg.Strategy.Grid, info, e.orderMgr, e.position, e.sdk, e.watcher, e.closeWindow, funder)
	e.endgame = strategy.NewEndGameHandler(&e.cfg.Strategy.EndGame, info, e.position, e.sdk, e.watcher, funder)

	// 设置 Hedge 订单回调，预注册订单 ID 以处理 Taker 成交
	// 此处设置是为切换市场准备：setMarketInfo 会创建新的 hedge 实例，
	if e.watcher != nil && e.hedge != nil {
		e.hedge.SetOnTakerOrder(func(orderID string) {
			e.watcher.RegisterTakerOrder(orderID)
		})
	}

	// 4. 更新 merge 管理器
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

// cacheOrderParams 缓存订单参数 (tickSize, feeRate)
//
// 这些参数只和市场有关，不会改变，因此可以在市场初始化时缓存
// 避免每次下单都发起 HTTP 请求
// 注意: NegRisk 已在 MarketInfoFromMarket 中设置，无需额外获取
func (e *Engine) cacheOrderParams(ctx context.Context, info *types.MarketInfo) error {
	if info == nil || e.sdk == nil {
		return nil
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// 获取 UP token tick size
	upTick, err := e.sdk.Trading.GetTickSize(reqCtx, info.UpTokenID)
	if err != nil {
		return fmt.Errorf("get up tick size: %w", err)
	}
	info.UpTickSize = upTick.TickSize

	// 获取 DOWN token tick size
	downTick, err := e.sdk.Trading.GetTickSize(reqCtx, info.DownTokenID)
	if err != nil {
		return fmt.Errorf("get down tick size: %w", err)
	}
	info.DownTickSize = downTick.TickSize

	// FeeRate 对 UP/DOWN 相同，只需查询一次
	feeRate, err := e.sdk.Trading.GetFeeRateBps(reqCtx, info.UpTokenID)
	if err != nil {
		return fmt.Errorf("get fee rate: %w", err)
	}
	info.FeeRateBps = feeRate

	info.OrderParamsCached = true
	logger.Info("[engine] order params cached",
		"up_tick", info.UpTickSize.String(),
		"down_tick", info.DownTickSize.String(),
		"fee_rate_bps", info.FeeRateBps,
		"neg_risk", info.NegRisk,
	)
	return nil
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

// updateMaxNetExposure 更新最大净敞口统计
func (e *Engine) updateMaxNetExposure() {
	if e.position == nil {
		return
	}
	net := e.position.GetNetPosition().Abs()
	// 转换为整数进行统计（maxNetExposure 是 int64）
	netInt := net.Round(0).IntPart()
	e.statsMu.Lock()
	if netInt > e.maxNetExposure {
		e.maxNetExposure = netInt
	}
	e.statsMu.Unlock()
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

	// Collect market info
	if info := e.getMarketInfo(); info != nil {
		stats.ConditionID = info.ConditionID
		stats.UpTokenID = info.UpTokenID
		stats.DownTokenID = info.DownTokenID
		stats.EventStartTime = info.Start.Format(time.DateTime)
		stats.EventEndTime = info.End.Format(time.DateTime)
	}

	// Collect position statistics
	if e.position != nil {
		upSize := e.position.UpSize()
		downSize := e.position.DownSize()
		upAvg := e.position.UpAvg()
		downAvg := e.position.DownAvg()

		// 转换为整数用于统计展示（四舍五入）
		stats.UpSize = upSize.Round(0).IntPart()
		stats.UpAvgPrice = upAvg.Round(4).String()
		stats.DownSize = downSize.Round(0).IntPart()
		stats.DownAvgPrice = downAvg.Round(4).String()

		// 计算资金投入 (USDC)，使用完整的 decimal 精度
		upCost := upAvg.Mul(upSize)
		downCost := downAvg.Mul(downSize)
		totalCost := upCost.Add(downCost)

		stats.UpCostUSDC = upCost.Round(2).String()
		stats.DownCostUSDC = downCost.Round(2).String()
		stats.TotalCostUSDC = totalCost.Round(2).String()

		// 计算最大净敞口
		stats.MaxNetExposure = e.maxNetExposure
	}

	// Collect merge statistics
	if e.mergeMgr != nil {
		totalMerged, totalProfit, mergeCount := e.mergeMgr.Stats()
		stats.TotalMerged = totalMerged
		stats.MergeProfit = totalProfit.Round(6).String()
		stats.MergeCount = mergeCount

		// 已实现盈亏 = merge 利润
		stats.RealizedPnL = totalProfit.Round(6).String()
	}

	// 计算未实现盈亏和总盈亏
	// 未实现盈亏 = 剩余仓位的预期价值 - 成本
	// 假设市场 50/50 时，每个 token 价值 0.5 USDC
	if e.position != nil {
		upSize := e.position.UpSize()
		downSize := e.position.DownSize()
		upAvg := e.position.UpAvg()
		downAvg := e.position.DownAvg()

		// 剩余仓位成本，使用完整的 decimal 精度
		remainingCost := upAvg.Mul(upSize).Add(downAvg.Mul(downSize))

		// 预期价值 (假设 50/50 市场，每个 token 结算价值 0.5)
		// 实际价值取决于市场结算结果
		totalSize := upSize.Add(downSize)
		expectedValue := decimal.NewFromFloat(0.5).Mul(totalSize)

		unrealizedPnL := expectedValue.Sub(remainingCost)
		stats.UnrealizedPnL = unrealizedPnL.Round(6).String()

		// 总盈亏 = 已实现 + 未实现
		realizedPnL := decimal.Zero
		if e.mergeMgr != nil {
			_, realizedPnL, _ = e.mergeMgr.Stats()
		}
		totalPnL := realizedPnL.Add(unrealizedPnL)
		stats.TotalPnL = totalPnL.Round(6).String()
	}

	stats.EndedAt = time.Now().UTC()
	stats.EndReason = reason

	_ = stats.WriteToFile()
}
