package strategy

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/marketinfo"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/internal/trading"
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
func (m *HedgeManager) CheckAndHedge(ctx context.Context, remaining, total time.Duration) (int, error) {
	net := m.position.GetNetPosition()
	if net == 0 {
		return 0, nil
	}

	hasHedge := m.hasActiveHedge()
	if hasHedge && time.Since(m.lastHedgeAt) < m.retryInterval {
		return 0, nil
	}

	hedgeTokenID, outcome, entryPrice, hedgeSize := m.hedgeParams(net)
	if hedgeSize == 0 {
		return 0, nil
	}

	maxPrice := decimal.NewFromFloat(m.cfg.MaxTotalCost).Sub(entryPrice)
	if maxPrice.LessThanOrEqual(decimal.Zero) {
		return 0, fmt.Errorf("max hedge price <= 0 (entry=%s)", entryPrice)
	}

	progress := calcProgress(m.cfg.HedgePriceDecay, remaining, total)
	orders := order.GenerateHedgeOrders(m.gridCfg.LadderLevels, maxPrice, progress, trading.OrderSideBuy, hedgeTokenID)

	if err := m.enrichOrderParams(ctx, orders, hedgeTokenID); err != nil {
		return 0, err
	}

	if hasHedge {
		if err := m.cancelHedgeOrders(ctx, hedgeTokenID); err != nil {
			slog.Warn("[hedge] failed to cancel hedge orders", "error", err)
		}
	}
	if err := m.cancelOppositeGridOrders(ctx, hedgeTokenID); err != nil {
		slog.Warn("[hedge] failed to cancel opposite grid orders", "error", err)
	}

	if _, err := m.orderMgr.CreateOrdersWithRetry(ctx, orders, order.PurposeHedge, 3); err != nil {
		return 0, err
	}

	m.lastHedgeAt = time.Now()
	slog.Info("[hedge] orders placed", "outcome", outcome, "size", hedgeSize, "progress", progress)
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
		slog.Warn("[hedge] size capped", "size", size, "max", m.cfg.MaxPositionSize)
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
	return m.orderMgr.CancelOrders(ctx, order.CollectOrderIDs(gridOrders))
}

func (m *HedgeManager) cancelHedgeOrders(ctx context.Context, hedgeTokenID string) error {
	hedgeOrders := m.orderMgr.ActiveOrdersByTokenAndPurpose(hedgeTokenID, order.PurposeHedge)
	return m.orderMgr.CancelOrders(ctx, order.CollectOrderIDs(hedgeOrders))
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
