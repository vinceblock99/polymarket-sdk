package lifecycle

import (
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/internal/market"
)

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
		cfg:       cfg,
		marketCfg: marketCfg,
		sdk:       sdk,
		position:  pos,
	}
}

// ============================================================================
// Getter 方法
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
