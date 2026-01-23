package strategy

import (
	"context"
	"fmt"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/marketinfo"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
)

// EndGameHandler handles endgame liquidation logic.
type EndGameHandler struct {
	cfg      *config.EndGameConfig
	market   *marketinfo.MarketInfo
	position *position.Tracker
	sdk      *polymarket.SDK
	funder   string
}

func NewEndGameHandler(cfg *config.EndGameConfig, market *marketinfo.MarketInfo, position *position.Tracker, sdk *polymarket.SDK, funder string) *EndGameHandler {
	return &EndGameHandler{
		cfg:      cfg,
		market:   market,
		position: position,
		sdk:      sdk,
		funder:   funder,
	}
}

func (h *EndGameHandler) Handle(ctx context.Context) error {
	if cResp, err := h.sdk.Trading.CancelAllOrders(ctx); err != nil {
		logger.Warn("[endgame] failed to cancel orders", "error", err)
	} else {
		if len(cResp.Canceled) > 0 {
			logger.Info("[endgame] cancel orders", "canceled", cResp.Canceled)
		}
		if len(cResp.NotCanceled) > 0 {
			logger.Warn("[endgame] cancel orders", "not_canceled", cResp.NotCanceled)
		}
	}

	net := h.position.GetNetPosition()
	if net == 0 {
		logger.Info("[endgame] balanced")
		return nil
	}

	tokenID, outcome, size := h.netPositionDetails(net)
	current, err := h.getBestBid(ctx, tokenID)
	if err != nil {
		return err
	}

	if h.shouldPanicSell(current) {
		logger.Warn("[endgame] panic sell", "outcome", outcome, "size", size, "price", current)
		return h.sellPosition(ctx, tokenID, size, current)
	}

	entry := h.entryPrice(outcome)
	if current.GreaterThan(entry) {
		logger.Info("[endgame] sell for profit", "outcome", outcome, "size", size, "price", current)
		return h.sellPosition(ctx, tokenID, size, current)
	}

	logger.Info("[endgame] hold to expiry", "outcome", outcome, "size", size, "entry", entry, "price", current)
	return nil
}

func (h *EndGameHandler) shouldPanicSell(price decimal.Decimal) bool {
	return price.LessThanOrEqual(decimal.NewFromFloat(h.cfg.PanicSellThreshold))
}

func (h *EndGameHandler) sellPosition(ctx context.Context, tokenID string, size int64, current decimal.Decimal) error {
	tick, err := h.sdk.Trading.GetTickSize(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get tick size: %w", err)
	}
	feeRate, err := h.sdk.Trading.GetFeeRateBps(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get fee rate: %w", err)
	}
	negRisk, err := h.sdk.Trading.GetNegRisk(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get neg risk: %w", err)
	}

	price := tick.TickSize
	if current.GreaterThan(tick.TickSize) {
		price = current
	}

	req := &trading.CreateOrderRequest{
		TokenID:    tokenID,
		Side:       trading.OrderSideSell,
		Price:      price,
		Size:       decimal.NewFromInt(size),
		Type:       trading.OrderTypeFAK,
		FeeRateBps: feeRate,
		PostOnly:   false,
		IsNegRisk:  negRisk,
		TickSize:   tick.TickSize,
	}
	if h.funder != "" {
		req.Funder = h.funder
	}
	_, err = h.sdk.Trading.CreateOrder(ctx, req)
	return err
}

func (h *EndGameHandler) getBestBid(ctx context.Context, tokenID string) (decimal.Decimal, error) {
	price, err := h.sdk.Trading.GetPrice(ctx, tokenID, trading.OrderSideBuy)
	if err != nil {
		return decimal.Zero, err
	}
	return price.Price, nil
}

func (h *EndGameHandler) netPositionDetails(net int64) (tokenID string, outcome string, size int64) {
	if net > 0 {
		return h.market.UpTokenID, "UP", net
	}
	return h.market.DownTokenID, "DOWN", -net
}

func (h *EndGameHandler) entryPrice(outcome string) decimal.Decimal {
	if outcome == "UP" {
		return h.position.UpAvg()
	}
	return h.position.DownAvg()
}
