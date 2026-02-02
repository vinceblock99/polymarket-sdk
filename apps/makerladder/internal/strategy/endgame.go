package strategy

import (
	"context"
	"fmt"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/tracker"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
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
//  3. 直接以买一价（Best Bid）作为 Taker 卖出
type EndGameHandler struct {
	cfg      *config.EndGameConfig
	market   *types.MarketInfo
	position *position.Tracker
	sdk      *polymarket.SDK
	watcher  *tracker.Watcher // WebSocket 订单簿监听器（用于获取实时买一价）
	funder   string
}

func NewEndGameHandler(cfg *config.EndGameConfig, market *types.MarketInfo, position *position.Tracker, sdk *polymarket.SDK, watcher *tracker.Watcher, funder string) *EndGameHandler {
	return &EndGameHandler{
		cfg:      cfg,
		market:   market,
		position: position,
		sdk:      sdk,
		watcher:  watcher,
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
			logger.Info("[endgame] canceled orders", "count", len(cResp.Canceled))
		}
		if len(cResp.NotCanceled) > 0 {
			logger.Warn("[endgame] failed to cancel some orders", "count", len(cResp.NotCanceled))
		}
	}

	// 2. 计算净仓位详情
	tokenID, outcome, size, minedUp, minedDown, balanced := h.netPositionDetails()
	if balanced {
		logger.Info("[endgame] balanced net position", "mined_up", minedUp, "mined_down", minedDown)
		return nil
	}
	logger.Info("[endgame] unbalanced net position", "mined_up", minedUp, "mined_down", minedDown)

	// 3. 获取当前买一价
	current, err := h.getBestBid(ctx, tokenID)
	if err != nil {
		return err
	}

	// 4. 直接以买一价（Best Bid）作为 Taker 卖出
	if err := h.sellPositionWithRetry(ctx, tokenID, size, current); err != nil {
		return err
	}

	logger.Info("[endgame] sell at market success",
		"outcome", outcome,
		"size", size,
		"price", current)

	return nil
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
	if !h.market.OrderParamsCached {
		return fmt.Errorf("order params not cached, market not properly initialized")
	}

	var tickSize decimal.Decimal
	if tokenID == h.market.UpTokenID {
		tickSize = h.market.UpTickSize
	} else {
		tickSize = h.market.DownTickSize
	}

	// 使用当前价格，确保至少为最小 tick
	price := tickSize
	if current.GreaterThan(tickSize) {
		price = current
	}

	req := &trading.CreateOrderRequest{
		TokenID:    tokenID,
		Side:       trading.OrderSideSell,
		Price:      price,
		Size:       decimal.NewFromInt(size),
		Type:       trading.OrderTypeFAK, // Fill-and-Kill: 立即成交或取消
		FeeRateBps: h.market.FeeRateBps,
		PostOnly:   false,
		IsNegRisk:  h.market.NegRisk,
		TickSize:   tickSize,
	}
	if h.funder != "" {
		req.Funder = h.funder
	}
	_, err := h.sdk.Trading.CreateOrder(ctx, req)
	return err
}

// getBestBid 获取当前最佳买价（通过 WebSocket 订单簿）
func (h *EndGameHandler) getBestBid(_ context.Context, tokenID string) (decimal.Decimal, error) {
	if h.watcher == nil {
		return decimal.Zero, fmt.Errorf("watcher not available")
	}

	// 使用 Watcher.GetBestBid 获取实时买一价
	bestBid, err := h.watcher.GetBestBid(tokenID)
	if err != nil {
		return decimal.Zero, err
	}

	return bestBid.Price, nil
}

// netPositionDetails 计算净仓位详情
//
// 返回值:
//   - tokenID: 需要卖出的 token（如果平衡则为空）
//   - outcome: "UP" 或 "DOWN"（如果平衡则为空）
//   - size: 需要卖出的数量（正数，如果平衡则为 0）
//   - minedUp: 已上链的 UP 数量
//   - minedDown: 已上链的 DOWN 数量
//   - balanced: 是否平衡（true 表示净仓位为 0）
//
// 逻辑:
//   - net == 0 → balanced = true
//   - net > 0 (多UP) → 卖出 UP
//   - net < 0 (多DOWN) → 卖出 DOWN
func (h *EndGameHandler) netPositionDetails() (tokenID string, outcome string, size int64, minedUp int64, minedDown int64, balanced bool) {
	// 使用 MINED 仓位计算净敞口 (只有上链的 token 才能卖出)
	minedUpDec := h.position.MinedUpSize()
	minedDownDec := h.position.MinedDownSize()

	// 转换为整数用于订单创建（四舍五入）
	minedUp = minedUpDec.Round(0).IntPart()
	minedDown = minedDownDec.Round(0).IntPart()
	net := minedUp - minedDown

	if net == 0 {
		return "", "", 0, minedUp, minedDown, true
	}

	if net > 0 {
		return h.market.UpTokenID, "UP", net, minedUp, minedDown, false
	}
	return h.market.DownTokenID, "DOWN", -net, minedUp, minedDown, false
}
