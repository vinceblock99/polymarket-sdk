package strategy

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
)

// HedgeManager 对冲管理器
// 负责监控净仓位敞口，并下达对冲订单以平衡风险
type HedgeManager struct {
	cfg      *config.HedgeConfig
	gridCfg  *config.GridConfig
	market   *types.MarketInfo
	orderMgr *order.Manager
	position *position.Tracker
	sdk      *polymarket.SDK
	funder   string

	retryInterval time.Duration
	closeWindow   time.Duration // 收盘窗口，用于计算有效对冲时间
	lastHedgeAt   time.Time

	// onTakerOrder 下单后的回调，用于预注册 Taker 订单 ID 到 FillTracker
	// 解决 Trade MATCHED 先于 Order PLACEMENT 到达时无法识别订单的问题
	onTakerOrder TakerOrderCallback
}
type TakerOrderCallback func(orderID string)

func NewHedgeManager(
	cfg *config.HedgeConfig,
	gridCfg *config.GridConfig,
	market *types.MarketInfo,
	orderMgr *order.Manager,
	position *position.Tracker,
	sdk *polymarket.SDK,
	retryInterval time.Duration,
	closeWindow time.Duration,
	funder string,
) *HedgeManager {
	return &HedgeManager{
		cfg:           cfg,
		gridCfg:       gridCfg,
		market:        market,
		orderMgr:      orderMgr,
		position:      position,
		sdk:           sdk,
		retryInterval: retryInterval,
		closeWindow:   closeWindow,
		funder:        funder,
	}
}

// SetOnTakerOrder 设置 Taker 订单回调
// 用于在下单后立即预注册订单 ID 到 FillTracker
func (m *HedgeManager) SetOnTakerOrder(callback TakerOrderCallback) {
	m.onTakerOrder = callback
}

// CheckAndHedge evaluates net exposure and places hedge orders.
//
// 触发时机:
//   - 固定时间间隔 (hedge_retry_interval)
//   - 铺单成交后立即触发
//
// 流程:
//  1. 检查净仓位，无敞口则跳过
//  2. 节流检查，避免频繁下单 (已有对冲单且未到重试间隔)
//  3. 计算对冲参数: 方向、均价、数量
//  4. 计算 maxPrice = MaxTotalCost - entryPrice(已持有头寸的平均成本价)
//  5. 生成对冲订单 (价格随 progress 递增)
//  6. 撤销旧对冲单 (保留双侧网格单)
//  7. 下新对冲单
func (m *HedgeManager) CheckAndHedge(ctx context.Context, remaining, total time.Duration) (int, error) {
	// 1. 净仓=0 无需对冲
	net := m.position.GetNetPosition()
	if net == 0 {
		return 0, nil
	}

	// 2. 节流: 已有对冲单且未到重试间隔
	hasHedge := m.hasActiveHedge()
	if hasHedge && time.Since(m.lastHedgeAt) < m.retryInterval {
		return 0, nil
	}

	// 3. 计算对冲参数
	// net>0 (多UP) → 买DOWN, entryPrice=UP均价
	// net<0 (多DOWN) → 买UP, entryPrice=DOWN均价
	hedgeTokenID, outcome, entryPrice, hedgeSize := m.hedgeParams(net)
	if hedgeSize == 0 {
		return 0, nil
	}

	// 4. maxPrice = 最大对冲价格，确保 entryPrice + hedgePrice ≤ MaxTotalCost
	// 向下取整到 0.01，确保不超过 MaxTotalCost
	maxPrice := decimal.NewFromFloat(m.cfg.MaxTotalCost).Sub(entryPrice)
	maxPrice = maxPrice.Mul(decimal.NewFromInt(100)).Floor().Div(decimal.NewFromInt(100))
	if maxPrice.LessThanOrEqual(decimal.Zero) {
		return 0, fmt.Errorf("max hedge price <= 0 (entry=%s)", entryPrice)
	}

	// 5. 生成对冲订单，progress 越大价格越高（更容易成交）
	progress := calcProgress(m.cfg.HedgePriceDecay, remaining, total, m.closeWindow)
	orders := order.GenerateHedgeOrders(hedgeSize, maxPrice, progress, trading.OrderSideBuy, hedgeTokenID)

	if err := m.enrichOrderParams(ctx, orders, hedgeTokenID); err != nil {
		return 0, err
	}

	// 6. 撤销旧对冲单，重新下单以提高成交率
	// 随着时间推移 (progress 增大)，对冲单价格需要更激进才能成交
	// 保留双侧网格单：
	//   - 成交侧网格单继续挂单等待成交
	//   - 对冲侧网格单也保留，防止价格快速下跌时吃不到低价铺单
	if hasHedge {
		if err := m.cancelAllHedgeOrders(ctx); err != nil {
			return 0, fmt.Errorf("cancel hedge orders failed: %w", err)
		}
	}

	// 7. 下新对冲单
	activeOrders, err := m.orderMgr.CreateOrdersWithRetry(ctx, orders, order.PurposeHedge, 3)
	if err != nil {
		return 0, err
	}

	// 预注册 Taker 订单 ID，避免 Trade MATCHED 先于 Order PLACEMENT 到达时无法识别
	if m.onTakerOrder != nil {
		for _, ao := range activeOrders {
			m.onTakerOrder(ao.OrderID)
		}
	}

	// 下单成功后输出每个对冲订单的详细信息
	for _, req := range orders {
		logger.Info("[hedge] order placed", "outcome", outcome, "side", req.Side, "price", req.Price.String(), "size", req.Size)
	}

	m.lastHedgeAt = time.Now()
	logger.Info("[hedge] orders placed",
		"outcome", outcome,
		"net", net,
		"hedge_size", hedgeSize,
		"level", len(orders),
		"progress", fmt.Sprintf("%.2f", progress),
		"entry_price", entryPrice.String(),
		"max_price", maxPrice.String(),
	)
	return len(orders), nil
}

// hasActiveHedge 检查是否有活跃的对冲订单
func (m *HedgeManager) hasActiveHedge() bool {
	orders := m.orderMgr.ActiveOrdersByPurpose(order.PurposeHedge)
	return len(orders) > 0
}

// hedgeParams 根据净仓位计算对冲参数
//
// 返回值:
//   - tokenID: 对冲标的 (要买入的 token)
//   - outcome: 对冲方向 ("UP" 或 "DOWN")
//   - entryPrice: 已持有头寸的平均成本价
//   - size: 需要对冲的数量
//
// 净仓位含义:
//   - net > 0: 有未配平的 UP 铺单 → 买 DOWN 对冲，entryPrice = UP 均价
//   - net < 0: 有未配平的 DOWN 铺单 → 买 UP 对冲，entryPrice = DOWN 均价
func (m *HedgeManager) hedgeParams(net int64) (tokenID string, outcome string, entryPrice decimal.Decimal, size int64) {
	if net > 0 {
		tokenID = m.market.DownTokenID
		outcome = "DOWN"
		entryPrice = m.position.UpAvg()
		size = net
	} else {
		tokenID = m.market.UpTokenID
		outcome = "UP"
		entryPrice = m.position.DownAvg()
		size = int64(math.Abs(float64(net)))
	}

	if m.cfg.MaxPositionSize > 0 && size > m.cfg.MaxPositionSize {
		logger.Warn("[hedge] size capped", "size", size, "max", m.cfg.MaxPositionSize)
		size = m.cfg.MaxPositionSize
	}

	return tokenID, outcome, entryPrice, size
}

// cancelAllHedgeOrders 撤销所有对冲单，用于重新下单
//
// 用途: 随着时间推移，需要重新计算对冲单档位以提高成交率
// 流程: 撤销旧对冲单 → 根据新的 progress 计算更激进的价格 → 下新对冲单
//
// 注意: 净仓位翻转时不会有旧对冲单残留
// 因为对冲单数量 = |net|，翻转意味着对冲单已全部成交
func (m *HedgeManager) cancelAllHedgeOrders(ctx context.Context) error {
	hedgeOrders := m.orderMgr.ActiveOrdersByPurpose(order.PurposeHedge)
	if len(hedgeOrders) == 0 {
		return nil
	}
	resp, err := m.orderMgr.CancelOrders(ctx, order.CollectOrderIDs(hedgeOrders))
	if err != nil {
		return err
	}
	if resp != nil {
		if len(resp.Canceled) > 0 {
			logger.Info("[hedge] canceled hedge orders", "count", len(resp.Canceled))
		}
		if len(resp.NotCanceled) > 0 {
			logger.Warn("[hedge] failed to cancel hedge orders", "count", len(resp.NotCanceled))
		}
	}
	return nil
}

// enrichOrderParams 填充订单参数 (tickSize, feeRate, negRisk, funder)
func (m *HedgeManager) enrichOrderParams(ctx context.Context, orders []*trading.CreateOrderRequest, tokenID string) error {
	tick, err := m.sdk.Trading.GetTickSize(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get tick size: %w", err)
	}
	feeRate, err := m.sdk.Trading.GetFeeRateBps(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get fee rate: %w", err)
	}
	negRisk, err := m.sdk.Trading.GetNegRisk(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get neg risk: %w", err)
	}

	for _, req := range orders {
		req.FeeRateBps = feeRate
		req.TickSize = tick.TickSize
		req.IsNegRisk = negRisk
		if m.funder != "" {
			req.Funder = m.funder
		}
	}
	return nil
}

// calcProgress 计算对冲价格进度
//
// 返回值范围 [0, 1]，值越大价格越高（更容易成交）
//
// 时间语义:
//   - remaining 小（剩余时间少）→ progress 大 → 价格高 → 确保成交
//   - remaining 大（剩余时间多）→ progress 小 → 价格低 → 争取利润
//
// closeWindow 修正:
//   - 当 remaining <= closeWindow 时，引擎进入 EndGame，不再对冲
//   - 因此有效对冲时间 = total - closeWindow
//   - 当 remaining = closeWindow 时，progress 应该 = 1（最高价确保成交）
//
// 衰减模式:
//   - linear: 线性增长，进度随时间均匀增长
//   - exponential: 指数增长，后期进度增长更快
//
// 价格区间由 GenerateHedgeOrders 根据 progress 计算:
//   - progress=0: 价格范围 [maxPrice*0.6, maxPrice*0.8] (低价，争取利润)
//   - progress=1: 价格范围 [maxPrice*0.9, maxPrice*1.0] (高价，确保成交)
func calcProgress(decay string, remaining, total, closeWindow time.Duration) float64 {
	if total <= 0 {
		return 1
	}
	if remaining <= 0 {
		return 1
	}

	// 有效对冲时间窗口 = 总时间 - 收盘窗口
	// 当 remaining = closeWindow 时，progress 应该 = 1
	effectiveTotal := total - closeWindow
	effectiveRemaining := remaining - closeWindow

	// 边界处理
	if effectiveTotal <= 0 {
		return 1 // 没有有效对冲时间，直接用最高价
	}
	if effectiveRemaining <= 0 {
		return 1 // 已经到达收盘窗口边界，用最高价
	}

	// 计算已过去时间比例 (基于有效对冲时间)
	elapsedRatio := 1 - (float64(effectiveRemaining) / float64(effectiveTotal))
	if elapsedRatio < 0 {
		elapsedRatio = 0
	}
	if elapsedRatio > 1 {
		elapsedRatio = 1
	}

	switch strings.ToLower(strings.TrimSpace(decay)) {
	case "exponential":
		// 指数增长: progress = 1 - e^(-k*t)
		// k=3 时，在有效时间结束时 progress ≈ 0.95
		const k = 3.0
		return 1 - math.Exp(-k*elapsedRatio)
	default:
		// 线性增长
		return elapsedRatio
	}
}
