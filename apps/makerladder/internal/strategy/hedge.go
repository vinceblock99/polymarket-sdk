package strategy

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/marketinfo"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
)

// HedgeManager 对冲管理器
// 负责监控净仓位敞口，并下达对冲订单以平衡风险
type HedgeManager struct {
	cfg      *config.HedgeConfig
	gridCfg  *config.GridConfig
	market   *marketinfo.MarketInfo
	orderMgr *order.Manager
	position *position.Tracker
	sdk      *polymarket.SDK
	funder   string

	retryInterval time.Duration
	lastHedgeAt   time.Time
}

func NewHedgeManager(
	cfg *config.HedgeConfig,
	gridCfg *config.GridConfig,
	market *marketinfo.MarketInfo,
	orderMgr *order.Manager,
	position *position.Tracker,
	sdk *polymarket.SDK,
	retryInterval time.Duration,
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
		funder:        funder,
	}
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
//  6. 撤销旧对冲单 + 对向网格单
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

	// 5. 生成对冲订单，progress 越大价格越激进
	progress := calcProgress(m.cfg.HedgePriceDecay, remaining, total)
	orders := order.GenerateHedgeOrders(hedgeSize, maxPrice, progress, trading.OrderSideBuy, hedgeTokenID)

	if err := m.enrichOrderParams(ctx, orders, hedgeTokenID); err != nil {
		return 0, err
	}

	// 6. 撤销旧单: 先撤所有对冲单(包括可能的反向对冲单)，再撤对向网格单
	// 如果撤销失败，不下新对冲单，避免重复下单
	if hasHedge {
		// 撤销所有对冲单，包括可能因净仓位翻转而产生的反向对冲单
		if err := m.cancelAllHedgeOrders(ctx); err != nil {
			return 0, fmt.Errorf("cancel hedge orders failed: %w", err)
		}
	}
	if err := m.cancelOppositeGridOrders(ctx, hedgeTokenID); err != nil {
		return 0, fmt.Errorf("cancel opposite grid orders failed: %w", err)
	}

	// 7. 下新对冲单
	if _, err := m.orderMgr.CreateOrdersWithRetry(ctx, orders, order.PurposeHedge, 3); err != nil {
		return 0, err
	}

	// 下单成功后输出每个对冲订单的详细信息
	for _, req := range orders {
		logger.Info("[hedge] order placed", "outcome", outcome, "side", req.Side, "price", req.Price.String(), "size", req.Size)
	}

	m.lastHedgeAt = time.Now()
	logger.Info("[hedge] orders placed", "outcome", outcome, "total_size", hedgeSize, "count", len(orders), "progress", fmt.Sprintf("%.2f", progress))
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
// 逻辑:
//   - net > 0 (多UP) → 买 DOWN 对冲，entryPrice = UP 均价
//   - net < 0 (多DOWN) → 买 UP 对冲，entryPrice = DOWN 均价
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

// cancelOppositeGridOrders 撤销对向网格单
// 当需要对冲时，对向的网格单不再需要，应该撤销以释放资金
// 例如: 买了 UP 需要对冲 → 撤销 DOWN 的网格单
func (m *HedgeManager) cancelOppositeGridOrders(ctx context.Context, hedgeTokenID string) error {
	var oppositeTokenID string
	if hedgeTokenID == m.market.UpTokenID {
		oppositeTokenID = m.market.DownTokenID
	} else {
		oppositeTokenID = m.market.UpTokenID
	}

	gridOrders := m.orderMgr.ActiveOrdersByTokenAndPurpose(oppositeTokenID, order.PurposeGrid)
	resp, err := m.orderMgr.CancelOrders(ctx, order.CollectOrderIDs(gridOrders))
	if err != nil {
		return err
	}
	if resp != nil {
		if len(resp.Canceled) > 0 {
			logger.Info("[hedge] canceled opposite grid orders", "canceled", resp.Canceled)
		}
		if len(resp.NotCanceled) > 0 {
			logger.Warn("[hedge] failed to cancel opposite grid orders", "not_canceled", resp.NotCanceled)
		}
	}
	return nil
}

// cancelAllHedgeOrders 撤销所有对冲单 (不区分 token)
//
// 重要: 当净仓位方向翻转时，需要撤销旧方向的对冲单
// 例如:
//  1. 初始 net=+30 → 买 DOWN 对冲
//  2. DOWN 成交后 net=-10 → 需要买 UP 对冲
//  3. 此时需要撤销所有 DOWN 对冲单，再下 UP 对冲单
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
			logger.Info("[hedge] canceled hedge orders", "canceled", resp.Canceled)
		}
		if len(resp.NotCanceled) > 0 {
			logger.Warn("[hedge] failed to cancel hedge orders", "not_canceled", resp.NotCanceled)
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
// 返回值范围 [0, 1]，值越大价格越激进
//
// 衰减模式:
//   - linear: 线性衰减，进度随时间线性增长
//   - exponential: 指数衰减，后期进度增长更快
//
// 价格区间由 GenerateHedgeOrders 根据 progress 计算:
//   - progress=0: 价格范围 [maxPrice*0.6, maxPrice*0.8] (保守)
//   - progress=1: 价格范围 [maxPrice*0.9, maxPrice*1.0] (激进)
func calcProgress(decay string, remaining, total time.Duration) float64 {
	if total <= 0 {
		return 1
	}
	if remaining <= 0 {
		return 1
	}

	// 计算已过去时间比例
	elapsedRatio := 1 - (float64(remaining) / float64(total))
	if elapsedRatio < 0 {
		elapsedRatio = 0
	}
	if elapsedRatio > 1 {
		elapsedRatio = 1
	}

	switch strings.ToLower(strings.TrimSpace(decay)) {
	case "exponential":
		// 指数衰减: progress = 1 - e^(-k*t)
		// k=3 时，市场结束时 progress ≈ 0.95
		const k = 3.0
		return 1 - math.Exp(-k*elapsedRatio)
	default:
		// 线性衰减
		return elapsedRatio
	}
}
