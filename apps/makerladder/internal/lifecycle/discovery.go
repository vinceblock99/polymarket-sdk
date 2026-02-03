package lifecycle

import (
	"context"
	"fmt"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/polymarket/go-sdk/pkg/slug"
)

// FindCurrentMarket 定位当前活跃的市场
//
// 算法（基于时间戳计算）：
//
//	timestamp = floor(now / stepSeconds) * stepSeconds
//	slug = prefix + timestamp
//
// 返回:
//   - 当前市场信息
//   - 错误信息
func (m *Manager) FindCurrentMarket(ctx context.Context) (*types.MarketInfo, error) {
	if m.marketCfg.SlugPrefix == "" {
		return nil, fmt.Errorf("slug_prefix is required for market rotation")
	}

	stepSeconds := m.marketCfg.StepSeconds
	if stepSeconds <= 0 {
		stepSeconds = 900 // 默认 15 分钟
	}

	// 基于时间戳计算当前市场 slug
	now := time.Now()
	currentSlug := slug.CalculateSlugForTime(m.marketCfg.SlugPrefix, now.Unix(), stepSeconds)

	mk, err := m.sdk.Markets.GetMarketBySlug(ctx, currentSlug)
	if err != nil {
		return nil, fmt.Errorf("market not found: %w", err)
	}

	// 验证市场时间窗口
	start, end := getMarketWindow(mk)
	if !start.IsZero() && !end.IsZero() {
		// 检查当前时间是否在市场窗口内 [start, end)
		if !now.Before(start) && now.Before(end) {
			m.mu.Lock()
			m.currentMarket = mk
			m.currentSlug = currentSlug
			m.mu.Unlock()

			info, err := types.MarketInfoFromMarket(mk)
			if err != nil {
				return nil, err
			}

			logger.Info("[lifecycle] found current market",
				"slug", currentSlug,
				"market_id", mk.ID,
				"start", start,
				"end", end,
			)
			return info, nil
		}
	}

	return nil, fmt.Errorf("current time not in market window")
}

// PrepareNextMarket 准备下一个市场
//
// 根据当前市场 slug 计算下一个市场的 slug 并预加载
//
// 返回:
//   - 下一个市场
//   - 错误信息
func (m *Manager) PrepareNextMarket(ctx context.Context) (*market.Market, error) {
	m.mu.RLock()
	currentSlug := m.currentSlug
	m.mu.RUnlock()

	if currentSlug == "" {
		return nil, fmt.Errorf("current market not set")
	}

	stepSeconds := m.marketCfg.StepSeconds
	if stepSeconds <= 0 {
		stepSeconds = 900
	}

	// 使用 slug 包计算下一个市场 slug
	nextSlug, err := slug.CalculateNextSlug(currentSlug, stepSeconds)
	if err != nil {
		return nil, err
	}

	mk, err := m.sdk.Markets.GetMarketBySlug(ctx, nextSlug)
	if err != nil {
		return nil, fmt.Errorf("next market not found: %w", err)
	}

	m.mu.Lock()
	m.nextMarket = mk
	m.mu.Unlock()

	logger.Info("[lifecycle] prepared next market",
		"slug", nextSlug,
		"market_id", mk.ID,
	)

	return mk, nil
}
