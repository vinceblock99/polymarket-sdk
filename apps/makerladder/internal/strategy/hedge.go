package strategy

import (
	"context"
	"fmt"
	"math"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/pricing"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/tracker"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/polymarket/go-sdk/pkg/tick"
	"github.com/shopspring/decimal"
)

// ============================================================================
// 类型定义
// ============================================================================

// HedgeManager 对冲管理器
// 负责监控净仓位敞口，并下达对冲订单以平衡风险
type HedgeManager struct {
	// 配置和依赖
	cfg      *config.HedgeConfig
	gridCfg  *config.GridConfig
	market   *types.MarketInfo
	orderMgr *order.Manager
	position *position.Tracker
	sdk      *polymarket.SDK
	watcher  *tracker.Watcher // 订单簿监听器（用于获取市场价格）
	funder   string

	// 时间窗口
	closeWindow time.Duration // 收盘窗口，用于计算有效对冲时间

	// 对冲状态跟踪（用于计算超时因子）
	lastHedgeTime time.Time // 对冲开始时间（首次对冲时设置，对冲单成交时重置）

	// 回调函数
	onTakerOrder TakerOrderCallback // 下单后的回调，用于预注册 Taker 订单 ID 到 FillTracker

	// 缓存值（初始化时计算一次，避免重复计算）
	progressConfig     pricing.ProgressConfig // Progress 计算配置
	singleSideGridSize int64                  // 单边网格总量
}

// TakerOrderCallback Taker 订单回调函数类型
type TakerOrderCallback func(orderID string)

// ============================================================================
// 构造函数和初始化
// ============================================================================

// NewHedgeManager 创建对冲管理器
//
// 注意: 如果配置解析失败（例如 timeout_factor.threshold 格式错误），会 panic
// 这是有意为之，因为配置错误应该在启动时就发现，而不是在运行时静默失败
func NewHedgeManager(
	cfg *config.HedgeConfig,
	gridCfg *config.GridConfig,
	market *types.MarketInfo,
	orderMgr *order.Manager,
	position *position.Tracker,
	sdk *polymarket.SDK,
	watcher *tracker.Watcher,
	closeWindow time.Duration,
	funder string,
) *HedgeManager {
	m := &HedgeManager{
		cfg:         cfg,
		gridCfg:     gridCfg,
		market:      market,
		orderMgr:    orderMgr,
		position:    position,
		sdk:         sdk,
		watcher:     watcher,
		closeWindow: closeWindow,
		funder:      funder,
	}

	// 初始化缓存值（只计算一次）
	// 如果配置解析失败，直接 panic（fail-fast 原则）
	progressCfg, err := m.buildProgressConfig()
	if err != nil {
		panic(fmt.Sprintf("failed to build progress config: %v", err))
	}
	m.progressConfig = progressCfg
	m.singleSideGridSize = m.calculateSingleSideGridSize()

	return m
}

// buildProgressConfig 构建 Progress 配置
//
// 从配置文件构建 ProgressConfig，委托给 pricing 包的工厂函数
func (m *HedgeManager) buildProgressConfig() (pricing.ProgressConfig, error) {
	return pricing.NewProgressConfigFromStrings(
		m.cfg.ProgressWeights.Time,
		m.cfg.ProgressWeights.Exposure,
		m.cfg.ProgressWeights.Timeout,
		m.cfg.ProgressWeights.Deviation,
		m.cfg.TimeoutFactor.Threshold,
		m.cfg.TimeoutFactor.MaxOvertime,
		m.cfg.DeviationFactor.Threshold,
		m.cfg.DeviationFactor.MaxDeviation,
	)
}

// calculateSingleSideGridSize 计算单边铺单总量
func (m *HedgeManager) calculateSingleSideGridSize() int64 {
	var total int64
	for _, level := range m.gridCfg.LadderLevels {
		total += level.Size
	}
	return total
}

// ============================================================================
// 生命周期和回调
// ============================================================================

// SetOnTakerOrder 设置 Taker 订单回调
// 用于在下单后立即预注册订单 ID 到 FillTracker
func (m *HedgeManager) SetOnTakerOrder(callback TakerOrderCallback) {
	m.onTakerOrder = callback
}

// OnHedgeFill 对冲单成交回调
// 在对冲单成交时重置计时器，用于准确计算超时因子
func (m *HedgeManager) OnHedgeFill() {
	m.lastHedgeTime = time.Time{} // 重置计时器
}

// ============================================================================
// 核心对冲逻辑
// ============================================================================

// CheckAndHedge 检查净仓位并下达对冲订单
//
// 触发时机:
//   - Grid 铺单成交后立即触发
//   - hedgeTicker 定时兜底触发
//
// 流程:
//  1. 检查净仓位（decimal），无敞口则跳过
//  2. 转换为整数（追踪成交用 decimal 精确，下单时转整型简化对冲逻辑）
//  3. 计算对冲参数: 方向、均价、数量
//  4. 计算最大对冲价格
//  5. 生成对冲订单（使用 pricing 模块）
//  6. 撤销旧对冲单
//  7. 下新对冲单
func (m *HedgeManager) CheckAndHedge(ctx context.Context, remaining, total time.Duration) (int, error) {
	// 1. 检查净仓位
	net := m.position.GetNetPosition()
	if net.IsZero() {
		return 0, nil
	}

	// 2. 转换为整数用于对冲（四舍五入）
	// 原因：
	//   - Position Tracker 保留 decimal 精度（核心数据准确）
	//   - 对冲订单使用整数 size（简化 pricing 档位计算）
	//   - 对冲目的是快速平仓，不需要小数精度
	//   - 误差最多 ±0.5，可接受（如 5.98 → 6，过度对冲 0.02）
	netInt := net.Round(0).IntPart()

	// 3. 计算对冲参数
	hedgeTokenID, outcome, entryPrice, hedgeSize := m.hedgeParams(netInt)
	if hedgeSize == 0 {
		return 0, nil
	}

	// 4. 计算最大对冲价格（已对齐到 tick）
	maxPrice := m.calculateMaxHedgePrice(entryPrice, outcome)
	if maxPrice.LessThanOrEqual(decimal.Zero) {
		return 0, fmt.Errorf("max hedge price <= 0 (entry=%s)", entryPrice)
	}

	// 5. 生成对冲订单
	orders, progress, targetPrice, marketPrice, err := m.generateHedgeOrders(
		ctx, hedgeTokenID, hedgeSize, entryPrice, maxPrice, netInt, remaining, total,
	)
	if err != nil {
		return 0, err
	}

	// 5. 撤销旧对冲单（内部包含兜底逻辑）
	if err := m.cancelAllHedgeOrders(ctx); err != nil {
		return 0, fmt.Errorf("cancel hedge orders failed: %w", err)
	}

	// 6. 下新对冲单
	activeOrders, err := m.orderMgr.CreateOrdersWithRetry(ctx, orders, order.PurposeHedge, 3)
	if err != nil {
		return 0, err
	}

	// 预注册 Taker 订单 ID
	if m.onTakerOrder != nil {
		for _, ao := range activeOrders {
			m.onTakerOrder(ao.OrderID)
		}
	}

	// 输出日志
	m.logHedgeOrders(orders, outcome, netInt, hedgeSize, progress, targetPrice, marketPrice, entryPrice, maxPrice)

	return len(orders), nil
}

// ============================================================================
// 对冲参数计算
// ============================================================================

// hedgeParams 根据净仓位计算对冲参数
//
// 参数:
//   - net: 净仓位（整数，已在 CheckAndHedge 中从 decimal 四舍五入）
//
// 返回值:
//   - tokenID: 对冲标的 (要买入的 token)
//   - outcome: 对冲方向 ("UP" 或 "DOWN")
//   - entryPrice: 已持有头寸的平均成本价
//   - size: 需要对冲的数量（整数）
//
// 净仓位含义:
//   - net > 0: 有未配平的 UP 铺单 → 买 DOWN 对冲，entryPrice = UP 均价
//   - net < 0: 有未配平的 DOWN 铺单 → 买 UP 对冲，entryPrice = DOWN 均价
func (m *HedgeManager) hedgeParams(net int64) (tokenID string, outcome string, entryPrice decimal.Decimal, size int64) {
	var avgPrice decimal.Decimal
	if net > 0 {
		tokenID = m.market.DownTokenID
		outcome = "DOWN"
		avgPrice = m.position.UpAvg()
		size = net
	} else {
		tokenID = m.market.UpTokenID
		outcome = "UP"
		avgPrice = m.position.DownAvg()
		size = int64(math.Abs(float64(net)))
	}

	// 对齐 entryPrice 到 tick（因为它会用于后续的价格计算）
	tickSize := m.getTickSizeByOutcome(outcome)
	entryPrice = tick.AlignToTick(avgPrice, tickSize)

	return tokenID, outcome, entryPrice, size
}

// getTickSize 获取指定 token 的 tick 大小
func (m *HedgeManager) getTickSize(tokenID string) decimal.Decimal {
	if tokenID == m.market.UpTokenID {
		return m.market.UpTickSize
	}
	return m.market.DownTickSize
}

// getTickSizeByOutcome 根据 outcome 获取对应 token 的 tick 大小
func (m *HedgeManager) getTickSizeByOutcome(outcome string) decimal.Decimal {
	if outcome == "UP" {
		return m.market.UpTickSize
	}
	return m.market.DownTickSize
}

// calculateMaxHedgePrice 计算最大对冲价格
//
// 确保 entryPrice + hedgePrice ≤ MaxTotalCost
// 向下取整到 tick，确保不超过 MaxTotalCost
func (m *HedgeManager) calculateMaxHedgePrice(entryPrice decimal.Decimal, outcome string) decimal.Decimal {
	tickSize := m.getTickSizeByOutcome(outcome)
	maxPrice := decimal.NewFromFloat(m.cfg.MaxTotalCost).Sub(entryPrice)
	// 对齐到 tick（向下取整，确保不超过 MaxTotalCost）
	return tick.AlignToTick(maxPrice, tickSize)
}

// ============================================================================
// 订单生成（基于 pricing 模块）
// ============================================================================

// generateHedgeOrders 生成对冲订单
//
// 流程:
//  1. 提取定价输入 (targetPrice, marketPrice, hedgeDuration)
//  2. 计算 Progress
//  3. 生成订单档位
//  4. 转换为订单请求
//
// 返回值:
//   - orders: 订单请求列表
//   - progress: Progress 值
//   - targetPrice: 目标价格
//   - marketPrice: 市场参考价
func (m *HedgeManager) generateHedgeOrders(
	ctx context.Context,
	hedgeTokenID string,
	hedgeSize int64,
	entryPrice, maxPrice decimal.Decimal,
	net int64,
	remaining, total time.Duration,
) ([]*trading.CreateOrderRequest, float64, decimal.Decimal, decimal.Decimal, error) {
	// 1. 提取定价输入
	targetPrice, marketPrice, hedgeDuration, err := m.extractPricingInput(ctx, hedgeTokenID, entryPrice, maxPrice)
	if err != nil {
		return nil, 0, decimal.Zero, decimal.Zero, err
	}

	// 2. 计算 Progress
	progress := m.calculateHedgeProgress(net, hedgeDuration, targetPrice, marketPrice, remaining, total)

	// 3. 生成订单档位（价格会自动对齐到 tick）
	levels := pricing.GenerateOrderLevels(pricing.OrderLevelsInput{
		HedgeSize:   hedgeSize,
		TargetPrice: targetPrice,
		MarketPrice: marketPrice,
		Progress:    progress,
		TickSize:    m.getTickSize(hedgeTokenID),
	})

	// 5. 转换为订单请求
	orders := m.levelsToOrders(levels, hedgeTokenID)

	if err := m.enrichOrderParams(ctx, orders, hedgeTokenID); err != nil {
		return nil, 0, decimal.Zero, decimal.Zero, err
	}

	return orders, progress, targetPrice, marketPrice, nil
}

// extractPricingInput 提取定价所需的输入参数
//
// 返回值:
//   - targetPrice: 目标价格（已对齐到 tick）
//   - marketPrice: 市场参考价（已对齐到 tick）
//   - hedgeDuration: 对冲持续时间
//   - err: 错误信息
func (m *HedgeManager) extractPricingInput(
	ctx context.Context,
	hedgeTokenID string,
	entryPrice, maxPrice decimal.Decimal,
) (targetPrice, marketPrice decimal.Decimal, hedgeDuration time.Duration, err error) {
	// 获取 tick 大小
	tickSize := m.getTickSize(hedgeTokenID)

	// 计算目标价格并对齐到 tick
	targetPrice = pricing.CalculateTargetPrice(entryPrice, maxPrice, m.cfg.ProfitRatio)
	targetPrice = tick.AlignToTick(targetPrice, tickSize)

	// 获取市场参考价（买一价）并对齐到 tick
	marketPrice, err = m.getBestBid(ctx, hedgeTokenID)
	if err != nil {
		logger.Warn("[hedge] failed to get market price, using target price", "error", err)
		marketPrice = targetPrice
	} else {
		marketPrice = tick.AlignToTick(marketPrice, tickSize)
	}

	// 计算对冲持续时间（用于超时因子）
	hedgeDuration = m.getHedgeDuration()

	return targetPrice, marketPrice, hedgeDuration, nil
}

// calculateHedgeProgress 计算对冲 Progress
//
// Progress 综合考虑时间、敞口、超时、偏离四个因子
func (m *HedgeManager) calculateHedgeProgress(
	net int64,
	hedgeDuration time.Duration,
	targetPrice, marketPrice decimal.Decimal,
	remaining, total time.Duration,
) float64 {
	// 使用缓存的配置和网格总量
	return pricing.CalculateProgressFromParams(
		remaining, total, m.closeWindow,
		net, m.singleSideGridSize,
		hedgeDuration,
		targetPrice, marketPrice,
		m.progressConfig,
	)
}

// levelsToOrders 将 pricing.OrderLevels 转换为订单请求
func (m *HedgeManager) levelsToOrders(levels pricing.OrderLevels, tokenID string) []*trading.CreateOrderRequest {
	orders := make([]*trading.CreateOrderRequest, 0, len(levels))

	for _, level := range levels {
		orders = append(orders, &trading.CreateOrderRequest{
			TokenID: tokenID,
			Price:   level.Price,
			Size:    decimal.NewFromInt(level.Size),
			Side:    trading.OrderSideBuy,
		})
	}

	return orders
}

// ============================================================================
// 订单管理
// ============================================================================

// cancelAllHedgeOrders 撤销所有对冲单（包含兜底逻辑）
//
// 流程:
//  1. 从本地状态获取对冲单
//  2. 如果本地状态为空，从交易所 API 获取（兜底）
//  3. 批量撤销所有对冲单
//
// 兜底机制说明:
//   - 正常情况: 本地状态准确，直接撤销，无额外 API 调用
//   - 异常情况: 本地状态丢失，调用交易所 API 查找孤儿订单并撤销
func (m *HedgeManager) cancelAllHedgeOrders(ctx context.Context) error {
	// 1. 尝试从本地状态获取对冲单
	hedgeOrders := m.orderMgr.ActiveOrdersByPurpose(order.PurposeHedge)

	// 2. 如果本地状态为空，尝试从交易所获取（兜底机制）
	if len(hedgeOrders) == 0 {
		orphanIDs, err := m.findOrphanHedgeOrders(ctx)
		if err != nil {
			logger.Warn("[hedge] failed to check exchange for orphan orders", "error", err)
			// 不返回错误，允许继续下新对冲单
			return nil
		}

		if len(orphanIDs) > 0 {
			logger.Warn("[hedge] found and cancelling orphan orders",
				"count", len(orphanIDs),
				"order_ids", orphanIDs,
			)
			// 直接调用交易所 API 撤销孤儿订单
			if err := m.cancelOrdersByIDs(ctx, orphanIDs); err != nil {
				return fmt.Errorf("failed to cancel orphan orders: %w", err)
			}
		}
		return nil
	}

	// 3. 正常流程：撤销本地追踪的对冲单
	orderIDs := order.CollectOrderIDs(hedgeOrders)
	resp, err := m.orderMgr.CancelOrders(ctx, orderIDs)
	if err != nil {
		return err
	}

	// 只记录撤销失败的情况
	if resp != nil && len(resp.NotCanceled) > 0 {
		logger.Warn("[hedge] failed to cancel some orders", "count", len(resp.NotCanceled))
	}

	return nil
}

// findOrphanHedgeOrders 从交易所查找孤儿对冲订单
//
// 识别逻辑:
//   - 查询交易所所有活跃订单
//   - 筛选出对冲 token 的订单（与当前净仓位方向相反）
//   - 排除已知的网格单（通过 OrderManager 查询）
//
// 返回: 孤儿订单的 ID 列表
func (m *HedgeManager) findOrphanHedgeOrders(ctx context.Context) ([]string, error) {
	// 1. 获取交易所所有活跃订单
	openOrders, err := m.sdk.Trading.GetOpenOrders(ctx)
	if err != nil {
		return nil, fmt.Errorf("get open orders: %w", err)
	}

	if len(openOrders) == 0 {
		return nil, nil
	}

	// 2. 确定对冲 token（与净仓位方向相反）
	net := m.position.GetNetPosition()
	hedgeTokenID := ""
	if net.GreaterThan(decimal.Zero) {
		hedgeTokenID = m.market.DownTokenID // net > 0，需要买 DOWN 对冲
	} else if net.LessThan(decimal.Zero) {
		hedgeTokenID = m.market.UpTokenID // net < 0，需要买 UP 对冲
	} else {
		// 净仓位为 0，不应该有对冲单
		return nil, nil
	}

	// 3. 筛选对冲 token 的 BUY 订单
	orphanIDs := []string{}
	for _, o := range openOrders {
		// 必须是对冲 token 的 BUY 订单
		if o.AssetID != hedgeTokenID || o.Side != trading.OrderSideBuy {
			continue
		}

		// 检查是否被本地追踪（任何被追踪的订单都跳过）
		_, found := m.orderMgr.GetOrderPurpose(o.ID)
		if found {
			continue // 已被本地追踪的订单，跳过
		}

		// 未被本地追踪的订单 → 孤儿订单
		orphanIDs = append(orphanIDs, o.ID)
	}

	return orphanIDs, nil
}

// cancelOrdersByIDs 直接通过订单 ID 撤销（不依赖本地状态）
func (m *HedgeManager) cancelOrdersByIDs(ctx context.Context, orderIDs []string) error {
	if len(orderIDs) == 0 {
		return nil
	}

	_, err := m.sdk.Trading.CancelOrders(ctx, orderIDs)
	return err
}

// enrichOrderParams 填充订单参数 (tickSize, feeRate, negRisk, funder)
func (m *HedgeManager) enrichOrderParams(_ context.Context, orders []*trading.CreateOrderRequest, tokenID string) error {
	if !m.market.OrderParamsCached {
		return fmt.Errorf("order params not cached, market not properly initialized")
	}

	var tickSize decimal.Decimal
	if tokenID == m.market.UpTokenID {
		tickSize = m.market.UpTickSize
	} else {
		tickSize = m.market.DownTickSize
	}

	for _, req := range orders {
		req.FeeRateBps = m.market.FeeRateBps
		req.TickSize = tickSize
		req.IsNegRisk = m.market.NegRisk
		if m.funder != "" {
			req.Funder = m.funder
		}
	}

	return nil
}

// ============================================================================
// 日志输出
// ============================================================================

// logHedgeOrders 输出对冲订单日志
//
// 注意: 所有价格参数已在计算时对齐到 tick，直接输出即可
func (m *HedgeManager) logHedgeOrders(
	orders []*trading.CreateOrderRequest,
	outcome string,
	net, hedgeSize int64,
	progress float64,
	targetPrice, marketPrice, entryPrice, maxPrice decimal.Decimal,
) {
	// 输出每个对冲订单的详细信息
	for i, req := range orders {
		levelName := []string{"高价档", "中价档", "低价档"}
		name := levelName[i]
		if i >= len(levelName) {
			name = fmt.Sprintf("档位%d", i+1)
		}
		logger.Info("[hedge] order placed",
			"level", name,
			"outcome", outcome,
			"side", req.Side,
			"price", req.Price.String(),
			"size", req.Size)
	}

	// 输出汇总信息
	logger.Info("[hedge] summary",
		"outcome", outcome,
		"net", net,
		"hedge_size", hedgeSize,
		"level_count", len(orders),
		"progress", fmt.Sprintf("%.2f", progress),
		"target_price", targetPrice.String(),
		"market_price", marketPrice.String(),
		"entry_price", entryPrice.String(),
		"max_price", maxPrice.String(),
	)
}

// ============================================================================
// 市场数据获取
// ============================================================================

// getHedgeDuration 获取对冲持续时间（用于超时因子）
//
// 首次调用时设置 lastHedgeTime（对应第一次铺单成交需要对冲的时刻）
func (m *HedgeManager) getHedgeDuration() time.Duration {
	if m.lastHedgeTime.IsZero() {
		m.lastHedgeTime = time.Now()
		return 0
	}
	return time.Since(m.lastHedgeTime)
}

// getBestBid 获取市场买一价
func (m *HedgeManager) getBestBid(_ context.Context, tokenID string) (decimal.Decimal, error) {
	if m.watcher == nil {
		return decimal.Zero, fmt.Errorf("watcher not available")
	}

	// 使用 Watcher.GetBestBid 获取最优买价
	bestBid, err := m.watcher.GetBestBid(tokenID)
	if err != nil {
		return decimal.Zero, err
	}

	return bestBid.Price, nil
}
