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

// EndGameHandler 收盘处理器
// 负责在市场收盘前处理净仓位敞口
//
// 处理逻辑:
//  1. 取消所有挂单
//  2. 检查净仓位，平衡则跳过
//  3. 价格低于 panic_sell_threshold → 止损卖出
//  4. 价格高于入场均价 → 盈利卖出
//  5. 否则持有到到期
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

// Handle 处理收盘逻辑
func (h *EndGameHandler) Handle(ctx context.Context) error {
	// 1. 取消所有挂单
	if cResp, err := h.sdk.Trading.CancelAllOrders(ctx); err != nil {
		logger.Warn("[endgame] failed to cancel orders", "error", err)
	} else {
		if len(cResp.Canceled) > 0 {
			logger.Info("[endgame] canceled orders", "canceled", cResp.Canceled)
		}
		if len(cResp.NotCanceled) > 0 {
			logger.Warn("[endgame] failed to cancel some orders", "not_canceled", cResp.NotCanceled)
		}
	}

	// 2. 使用 MINED 仓位计算净敞口 (只有上链的 token 才能卖出)
	minedUp := h.position.MinedUpSize()
	minedDown := h.position.MinedDownSize()
	net := minedUp - minedDown

	if net == 0 {
		logger.Info("[endgame] balanced", "mined_up", minedUp, "mined_down", minedDown)
		return nil
	}

	tokenID, outcome, size := h.netPositionDetails(net)
	current, err := h.getBestBid(ctx, tokenID)
	if err != nil {
		return err
	}

	// 3. 价格低于阈值 → 止损卖出
	if h.shouldPanicSell(current) {
		logger.Warn("[endgame] panic sell", "outcome", outcome, "size", size, "price", current)
		return h.sellPositionWithRetry(ctx, tokenID, size, current)
	}

	// 4. 价格高于入场均价 → 盈利卖出
	entry := h.entryPrice(outcome)
	if current.GreaterThan(entry) {
		logger.Info("[endgame] sell for profit", "outcome", outcome, "size", size, "price", current, "entry", entry)
		return h.sellPositionWithRetry(ctx, tokenID, size, current)
	}

	// 5. 持有到到期
	logger.Info("[endgame] hold to expiry", "outcome", outcome, "size", size, "entry", entry, "price", current)
	return nil
}

// shouldPanicSell 判断是否应该止损卖出
// 当价格低于 panic_sell_threshold 时触发
func (h *EndGameHandler) shouldPanicSell(price decimal.Decimal) bool {
	return price.LessThanOrEqual(decimal.NewFromFloat(h.cfg.PanicSellThreshold))
}

// sellPositionWithRetry 卖出仓位 (带重试)
// 最多重试 3 次，每次刷新最新价格
func (h *EndGameHandler) sellPositionWithRetry(ctx context.Context, tokenID string, size int64, initialPrice decimal.Decimal) error {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		// 每次重试刷新价格
		price := initialPrice
		if attempt > 1 {
			if newPrice, err := h.getBestBid(ctx, tokenID); err == nil {
				price = newPrice
			}
		}

		err := h.sellPosition(ctx, tokenID, size, price)
		if err == nil {
			logger.Info("[endgame] sell order placed", "size", size, "price", price, "attempt", attempt)
			return nil
		}

		lastErr = err
		logger.Warn("[endgame] sell failed, retrying", "attempt", attempt, "error", err)
	}
	return fmt.Errorf("sell position failed after 3 attempts: %w", lastErr)
}

// sellPosition 卖出仓位 (单次)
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

	// 使用当前价格，确保至少为最小 tick
	price := tick.TickSize
	if current.GreaterThan(tick.TickSize) {
		price = current
	}

	req := &trading.CreateOrderRequest{
		TokenID:    tokenID,
		Side:       trading.OrderSideSell,
		Price:      price,
		Size:       decimal.NewFromInt(size),
		Type:       trading.OrderTypeFAK, // Fill-and-Kill: 立即成交或取消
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

// getBestBid 获取当前最佳买价
func (h *EndGameHandler) getBestBid(ctx context.Context, tokenID string) (decimal.Decimal, error) {
	price, err := h.sdk.Trading.GetPrice(ctx, tokenID, trading.OrderSideBuy)
	if err != nil {
		return decimal.Zero, err
	}
	return price.Price, nil
}

// netPositionDetails 根据净仓位返回详情
//
// 返回值:
//   - tokenID: 需要卖出的 token
//   - outcome: "UP" 或 "DOWN"
//   - size: 需要卖出的数量 (正数)
//
// 逻辑:
//   - net > 0 (多UP) → 卖出 UP
//   - net < 0 (多DOWN) → 卖出 DOWN
func (h *EndGameHandler) netPositionDetails(net int64) (tokenID string, outcome string, size int64) {
	if net > 0 {
		return h.market.UpTokenID, "UP", net
	}
	return h.market.DownTokenID, "DOWN", -net
}

// entryPrice 获取入场均价
func (h *EndGameHandler) entryPrice(outcome string) decimal.Decimal {
	if outcome == "UP" {
		return h.position.UpAvg()
	}
	return h.position.DownAvg()
}
