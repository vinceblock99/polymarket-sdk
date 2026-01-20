package strategy

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/marketinfo"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

// OpeningManager handles opening grid placement.
type OpeningManager struct {
	cfg      *config.GridConfig
	market   *marketinfo.MarketInfo
	orderMgr *order.Manager
	sdk      *polymarket.SDK
	funder   string

	startTime  time.Time
	openWindow time.Duration
}

func NewOpeningManager(cfg *config.GridConfig, market *marketinfo.MarketInfo, orderMgr *order.Manager, sdk *polymarket.SDK, openWindow time.Duration, funder string) *OpeningManager {
	return &OpeningManager{
		cfg:        cfg,
		market:     market,
		orderMgr:   orderMgr,
		sdk:        sdk,
		openWindow: openWindow,
		funder:     funder,
	}
}

func (m *OpeningManager) PlaceGrid(ctx context.Context) (int, error) {
	if m.sdk == nil {
		return 0, fmt.Errorf("sdk is not initialized")
	}
	if len(m.cfg.LadderLevels) == 0 {
		return 0, fmt.Errorf("ladder levels are empty")
	}

	required, err := m.requiredCollateral()
	if err != nil {
		return 0, err
	}
	balance, err := m.sdk.Trading.GetCollateralBalance(ctx)
	if err != nil {
		return 0, fmt.Errorf("get collateral balance: %w", err)
	}
	if balance.Balance.LessThan(required) {
		return 0, fmt.Errorf("insufficient balance: need %s, have %s", required.String(), balance.Balance.String())
	}

	upOrders := order.GenerateLadderOrders(m.cfg.LadderLevels, trading.OrderSideBuy, m.market.UpTokenID)
	downOrders := order.GenerateLadderOrders(m.cfg.LadderLevels, trading.OrderSideBuy, m.market.DownTokenID)

	if err := m.checkSpreadSafety(upOrders, downOrders); err != nil {
		return 0, err
	}

	if err := m.enrichOrderParams(ctx, upOrders, m.market.UpTokenID); err != nil {
		return 0, err
	}
	if err := m.enrichOrderParams(ctx, downOrders, m.market.DownTokenID); err != nil {
		return 0, err
	}

	allOrders := append(upOrders, downOrders...)
	_, err = m.orderMgr.CreateOrdersWithRetry(ctx, allOrders, order.PurposeGrid, 3)
	if err != nil {
		return 0, err
	}

	m.startTime = time.Now()
	slog.Info("[opening] grid placed", "up_orders", len(upOrders), "down_orders", len(downOrders))
	return len(allOrders), nil
}

func (m *OpeningManager) IsWindowExpired() bool {
	if m.startTime.IsZero() {
		return false
	}
	return time.Since(m.startTime) >= m.openWindow
}

func (m *OpeningManager) checkSpreadSafety(upOrders, downOrders []*trading.CreateOrderRequest) error {
	if len(upOrders) != len(downOrders) {
		return fmt.Errorf("ladder size mismatch")
	}
	maxSum := decimal.NewFromFloat(1.0 - m.cfg.InitialSpread)
	for i := range upOrders {
		if upOrders[i].Price.Add(downOrders[i].Price).GreaterThan(maxSum) {
			return fmt.Errorf("spread violation at level %d", i)
		}
	}
	return nil
}

func (m *OpeningManager) requiredCollateral() (decimal.Decimal, error) {
	total := decimal.Zero
	for _, level := range m.cfg.LadderLevels {
		price := decimal.NewFromFloat(level.Price)
		size := decimal.NewFromInt(level.Size)
		total = total.Add(price.Mul(size))
	}
	// Up + Down sides
	return total.Mul(decimal.NewFromInt(2)), nil
}

func (m *OpeningManager) enrichOrderParams(ctx context.Context, orders []*trading.CreateOrderRequest, tokenID string) error {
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
