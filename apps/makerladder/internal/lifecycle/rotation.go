package lifecycle

import (
	"context"
	"fmt"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
)

// HandleMarketEnd 处理市场结束
//
// 执行以下操作:
//  1. 取消所有未成交订单
//  2. 强制 flush 待合并的 token
//
// 参数:
//   - ctx: 上下文
//   - cancelOrders: 取消订单回调函数 (可为 nil)
//   - forceFlush: 强制 flush 回调函数 (可为 nil)
func (m *Manager) HandleMarketEnd(
	ctx context.Context,
	cancelOrders func(context.Context) (*trading.CancelResponse, error),
	forceFlush func(),
) error {
	logger.Info("[lifecycle] handling market end")

	// 1. 取消所有未成交订单
	if cancelOrders != nil {
		if resp, err := cancelOrders(ctx); err != nil {
			logger.Warn("[lifecycle] failed to cancel orders", "error", err)
		} else if resp != nil {
			if len(resp.Canceled) > 0 {
				logger.Info("[lifecycle] cancel orders", "count", len(resp.Canceled))
			}
			if len(resp.NotCanceled) > 0 {
				logger.Warn("[lifecycle] cancel orders failed", "count", len(resp.NotCanceled))
			}
		}
	}

	// 2. 强制 flush 待合并的 token
	if forceFlush != nil {
		forceFlush()
	}

	return nil
}

// SwitchToNextMarket 切换到下一个市场
//
// 执行以下操作:
//  1. 将 nextMarket 设为 currentMarket
//  2. 重置仓位追踪器
//
// 前提条件: 必须先调用 PrepareNextMarket
//
// 返回:
//   - 新市场的信息
//   - 错误信息
func (m *Manager) SwitchToNextMarket() (*types.MarketInfo, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.nextMarket == nil {
		return nil, fmt.Errorf("next market not prepared")
	}

	// 轮换市场
	m.currentMarket = m.nextMarket
	m.currentSlug = m.nextMarket.Slug
	m.nextMarket = nil

	// 重置仓位追踪器
	m.position.Reset()

	logger.Info("[lifecycle] switched to next market",
		"market_id", m.currentMarket.ID,
		"slug", m.currentSlug,
	)

	info, err := types.MarketInfoFromMarket(m.currentMarket)
	if err != nil {
		return nil, err
	}
	return info, nil
}
