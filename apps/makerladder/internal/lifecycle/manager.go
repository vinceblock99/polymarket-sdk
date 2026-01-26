package lifecycle

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
)

// ============================================================================
// Manager - 生命周期管理器
// ============================================================================

// Manager 管理市场生命周期
//
// 主要功能:
//   - 定位当前活跃市场 (FindCurrentMarket)
//   - 准备下一个市场 (PrepareNextMarket)
//   - 处理市场结束 (HandleMarketEnd)
//   - 切换到下一个市场 (SwitchToNextMarket)
//
// 市场轮换流程:
//  1. 当前市场即将结束时，调用 PrepareNextMarket 预加载下一个市场
//  2. 市场结束时，调用 HandleMarketEnd 取消订单并 flush merge
//  3. 调用 SwitchToNextMarket 切换到下一个市场
//
// 线程安全: 所有公开方法都是线程安全的
type Manager struct {
	cfg       *config.LifecycleConfig
	marketCfg *config.MarketConfig
	sdk       *polymarket.SDK
	position  *position.Tracker

	mu            sync.RWMutex
	currentSlug   string
	currentMarket *market.Market
	nextMarket    *market.Market

	// 当前市场信息
	currentInfo *types.MarketInfo
}

// NewManager 创建生命周期管理器
//
// 参数:
//   - cfg: 生命周期配置 (可为 nil)
//   - marketCfg: 市场配置
//   - sdk: Polymarket SDK 实例 (可为 nil，用于测试)
//   - pos: 仓位追踪器
func NewManager(
	cfg *config.LifecycleConfig,
	marketCfg *config.MarketConfig,
	sdk *polymarket.SDK,
	pos *position.Tracker,
) *Manager {
	return &Manager{
		cfg:         cfg,
		marketCfg:   marketCfg,
		sdk:         sdk,
		position:    pos,
		currentSlug: marketCfg.BaseSlug,
	}
}

// ============================================================================
// 市场定位与准备
// ============================================================================

// FindCurrentMarket 定位当前活跃的市场
//
// 根据 base_slug 和 step_seconds 计算可能的市场 slug，
// 然后探测找到时间窗口包含当前时间的市场
//
// 返回:
//   - 当前市场信息
//   - 错误信息
func (m *Manager) FindCurrentMarket(ctx context.Context) (*types.MarketInfo, error) {
	if m.marketCfg.BaseSlug == "" {
		return nil, fmt.Errorf("base_slug is required for market rotation")
	}

	// 获取基准市场信息
	baseMarket, err := m.sdk.Markets.GetMarketBySlug(ctx, m.marketCfg.BaseSlug)
	if err != nil {
		return nil, fmt.Errorf("base market not found: %w", err)
	}

	baseEnd, err := baseMarket.GetEndTime()
	if err != nil {
		return nil, fmt.Errorf("base end date invalid: %w", err)
	}

	baseEpoch, prefix, err := parseSlugEpoch(m.marketCfg.BaseSlug)
	if err != nil {
		return nil, err
	}

	// 估算当前市场偏移量
	now := time.Now()
	stepSeconds := m.marketCfg.StepSeconds
	if stepSeconds <= 0 {
		stepSeconds = 900 // 默认 15 分钟
	}
	estimate := (now.Unix() - baseEnd.Unix()) / stepSeconds

	// 在估算值附近探测 (±2 容差)
	offsets := []int64{estimate - 1, estimate, estimate + 1, estimate + 2}
	for _, off := range offsets {
		slug := fmt.Sprintf("%s%d", prefix, baseEpoch+(off*stepSeconds))

		mk, err := m.sdk.Markets.GetMarketBySlug(ctx, slug)
		if err != nil {
			continue
		}

		start, end := getMarketWindow(mk)
		if !start.IsZero() && !end.IsZero() {
			// 检查当前时间是否在市场窗口内 [start, end)
			if !now.Before(start) && now.Before(end) {
				m.mu.Lock()
				m.currentMarket = mk
				m.currentSlug = slug
				m.mu.Unlock()

				info, err := types.MarketInfoFromMarket(mk)
				if err != nil {
					return nil, err
				}
				m.mu.Lock()
				m.currentInfo = info
				m.mu.Unlock()

				logger.Info("[lifecycle] found current market",
					"slug", slug,
					"market_id", mk.ID,
					"start", start,
					"end", end,
				)
				return info, nil
			}
		}
	}

	return nil, fmt.Errorf("current market not found")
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

	baseEpoch, prefix, err := parseSlugEpoch(currentSlug)
	if err != nil {
		return nil, err
	}

	stepSeconds := m.marketCfg.StepSeconds
	if stepSeconds <= 0 {
		stepSeconds = 900
	}

	nextSlug := fmt.Sprintf("%s%d", prefix, baseEpoch+stepSeconds)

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

// ============================================================================
// 市场结束处理
// ============================================================================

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
				logger.Info("[lifecycle] cancel orders", "canceled", resp.Canceled)
			}
			if len(resp.NotCanceled) > 0 {
				logger.Warn("[lifecycle] cancel orders", "not_canceled", resp.NotCanceled)
			}
		}
	}

	// 2. 强制 flush 待合并的 token
	if forceFlush != nil {
		forceFlush()
	}

	return nil
}

// ============================================================================
// 市场切换
// ============================================================================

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
	m.currentInfo = info
	return info, nil
}

// ============================================================================
// 查询方法
// ============================================================================

// GetCurrentMarket 获取当前市场
func (m *Manager) GetCurrentMarket() *market.Market {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.currentMarket
}

// GetCurrentSlug 获取当前市场 slug
func (m *Manager) GetCurrentSlug() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.currentSlug
}

// GetNextMarket 获取已准备的下一个市场
func (m *Manager) GetNextMarket() *market.Market {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.nextMarket
}

// IsAutoRotateEnabled 检查是否启用自动轮换
func (m *Manager) IsAutoRotateEnabled() bool {
	return m.cfg != nil && m.cfg.AutoRotate
}

// ============================================================================
// 辅助函数
// ============================================================================

// parseSlugEpoch 从市场 slug 中提取 epoch 时间戳和前缀
//
// 示例: "btc-updown-15m-1768747500" -> (1768747500, "btc-updown-15m-", nil)
func parseSlugEpoch(slug string) (int64, string, error) {
	if slug == "" {
		return 0, "", fmt.Errorf("slug is empty")
	}

	idx := strings.LastIndex(slug, "-")
	if idx <= 0 || idx == len(slug)-1 {
		return 0, "", fmt.Errorf("invalid slug format: %s", slug)
	}

	prefix := slug[:idx+1]
	suffix := slug[idx+1:]

	epoch, err := strconv.ParseInt(suffix, 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("invalid epoch in slug: %s", slug)
	}

	return epoch, prefix, nil
}

// getMarketWindow 获取市场的时间窗口
//
// 尝试从以下字段获取开始时间 (按优先级):
//  1. EventStartTime
//  2. StartDate
//  3. EndDate - 15分钟 (备选)
//
// 返回:
//   - start: 开始时间
//   - end: 结束时间
func getMarketWindow(m *market.Market) (time.Time, time.Time) {
	endDate, _ := m.GetEndTime()

	var startDate time.Time
	if m.EventStartTime != "" {
		if t, err := m.GetEventStartTime(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() {
		if t, err := m.GetStartTime(); err == nil {
			startDate = t
		}
	}
	// 备选: 对于 15 分钟市场，估算开始时间为结束时间 - 15 分钟
	if startDate.IsZero() && !endDate.IsZero() {
		startDate = endDate.Add(-15 * time.Minute)
	}

	return startDate, endDate
}
