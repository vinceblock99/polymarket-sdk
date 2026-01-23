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

// HedgeManager places and manages hedge orders for net exposure.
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

	// 6. 撤销旧单: 先撤对冲单，再撤对向网格单
	// 如果撤销失败，不下新对冲单，避免重复下单
	if hasHedge {
		if err := m.cancelHedgeOrders(ctx, hedgeTokenID); err != nil {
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

func (m *HedgeManager) hasActiveHedge() bool {
	orders := m.orderMgr.ActiveOrdersByPurpose(order.PurposeHedge)
	return len(orders) > 0
}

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
			logger.Info("[hedge] cancel hedge orders", "canceled", resp.Canceled)
		}
		if len(resp.NotCanceled) > 0 {
			logger.Warn("[endgame] cancel hedge orders", "not_canceled", resp.NotCanceled)
		}
	}
	return nil
}

func (m *HedgeManager) cancelHedgeOrders(ctx context.Context, hedgeTokenID string) error {
	hedgeOrders := m.orderMgr.ActiveOrdersByTokenAndPurpose(hedgeTokenID, order.PurposeHedge)
	resp, err := m.orderMgr.CancelOrders(ctx, order.CollectOrderIDs(hedgeOrders))
	if err != nil {
		return err
	}
	if resp != nil {
		if len(resp.Canceled) > 0 {
			logger.Info("[hedge] cancel hedge orders", "canceled", resp.Canceled)
		}
		if len(resp.NotCanceled) > 0 {
			logger.Warn("[endgame] cancel hedge orders", "not_canceled", resp.NotCanceled)
		}
	}
	return nil
}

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

func hedgeProgress(remaining, total time.Duration) float64 {
	if total <= 0 {
		return 1
	}
	if remaining <= 0 {
		return 1
	}
	progress := 1 - (float64(remaining) / float64(total))
	if progress < 0 {
		return 0
	}
	if progress > 1 {
		return 1
	}
	return progress
}

func calcProgress(decay string, remaining, total time.Duration) float64 {
	progress := hedgeProgress(remaining, total)
	switch strings.ToLower(strings.TrimSpace(decay)) {
	case "exponential":
		elapsedRatio := 1 - (float64(remaining) / float64(total))
		if elapsedRatio < 0 {
			elapsedRatio = 0
		}
		if elapsedRatio > 1 {
			elapsedRatio = 1
		}
		const k = 3.0
		return 1 - math.Exp(-k*elapsedRatio)
	default:
		return progress
	}
}
