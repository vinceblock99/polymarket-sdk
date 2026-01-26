package lifecycle

import (
	"context"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
)

// ============================================================================
// 常量
// ============================================================================

const (
	// defaultRedeemRetry 默认赎回重试次数
	defaultRedeemRetry = 1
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
//   - 赎回上一个市场的残余 token (RedeemPreviousMarket)
//
// 市场轮换流程:
//  1. 当前市场即将结束时，调用 PrepareNextMarket 预加载下一个市场
//  2. 市场结束时，调用 HandleMarketEnd 取消订单并 flush merge
//  3. 调用 SwitchToNextMarket 切换到下一个市场
//  4. 新市场 Opening 阶段，调用 RedeemPreviousMarket 赎回上一个市场的 token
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

	// 当前市场信息 (用于赎回)
	currentInfo *types.MarketInfo

	// 上一个市场信息 (用于延迟赎回)
	prevConditionID string
	prevNegRisk     bool
	prevUpTokenID   string
	prevDownTokenID string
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
// 注意: 赎回操作延迟到下一个市场 Opening 阶段执行
// 通过 RedeemPreviousMarket 方法完成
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
//  1. 保存当前市场的 conditionID (用于后续赎回)
//  2. 将 nextMarket 设为 currentMarket
//  3. 重置仓位追踪器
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

	// 保存上一个市场的信息，用于下一盘 Opening 时赎回
	if m.currentMarket != nil && m.currentInfo != nil {
		m.prevConditionID = m.currentMarket.ConditionID
		m.prevNegRisk = m.currentMarket.NegRisk
		m.prevUpTokenID = m.currentInfo.UpTokenID
		m.prevDownTokenID = m.currentInfo.DownTokenID
		logger.Info("[lifecycle] saved previous market for redeem",
			"condition_id", m.prevConditionID,
			"neg_risk", m.prevNegRisk,
			"up_token", m.prevUpTokenID,
			"down_token", m.prevDownTokenID,
		)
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
// 赎回操作
// ============================================================================

// RedeemPreviousMarket 赎回上一个市场的残余 token
//
// 在新市场 Opening 阶段调用，赎回上一个市场结算后的 token
//
// 流程:
//  1. 检查 token 余额
//  2. 如果余额为 0，跳过赎回 (避免 relayer 返回 STATE_FAILED)
//  3. 调用 relayer 执行赎回
//
// 返回:
//   - 错误信息 (如果赎回失败)
func (m *Manager) RedeemPreviousMarket(ctx context.Context) error {
	m.mu.RLock()
	conditionID := m.prevConditionID
	negRisk := m.prevNegRisk
	upTokenID := m.prevUpTokenID
	downTokenID := m.prevDownTokenID
	m.mu.RUnlock()

	if conditionID == "" {
		logger.Debug("[lifecycle] no previous market to redeem")
		return nil
	}

	if m.sdk == nil || m.sdk.Polygon == nil {
		logger.Warn("[lifecycle] polygon client not available for redeem")
		return nil
	}

	// 检查 token 余额，如果两侧余额都为 0，跳过赎回
	hasTokens, upBalance, downBalance, err := m.checkTokenBalances(upTokenID, downTokenID)
	if err != nil {
		logger.Warn("[lifecycle] failed to check token balances, proceeding with redeem",
			"condition_id", conditionID,
			"error", err,
		)
		// 余额检查失败时仍然尝试赎回，避免遗漏
	} else if !hasTokens {
		logger.Info("[lifecycle] no tokens to redeem, skipping",
			"condition_id", conditionID,
		)
		// 清除上一个市场信息
		m.clearPreviousMarket()
		return nil
	}

	// 输出余额信息
	var upBalStr, downBalStr string
	if upBalance != nil {
		upBalStr = upBalance.String()
	}
	if downBalance != nil {
		downBalStr = downBalance.String()
	}
	logger.Info("[lifecycle] redeeming previous market tokens",
		"condition_id", conditionID,
		"neg_risk", negRisk,
		"up_balance", upBalStr,
		"down_balance", downBalStr,
	)

	conditionHash := common.HexToHash(conditionID)

	retryCount := defaultRedeemRetry
	if m.cfg != nil && m.cfg.RedeemRetry > 0 {
		retryCount = m.cfg.RedeemRetry
	}

	var lastErr error
	for i := 0; i < retryCount; i++ {
		var err error

		if negRisk {
			// NegRisk 市场需要传入 amounts
			// 使用大数值确保赎回所有可能的 token
			amounts := []*big.Int{
				new(big.Int).SetUint64(1e18),
				new(big.Int).SetUint64(1e18),
			}
			_, err = m.sdk.Polygon.RedeemPositionGaslessNegRisk(conditionHash, amounts)
		} else {
			_, err = m.sdk.Polygon.RedeemPositionGasless(conditionHash)
		}

		if err == nil {
			logger.Info("[lifecycle] previous market redeem completed", "condition_id", conditionID)
			m.clearPreviousMarket()
			return nil
		}

		lastErr = err
		logger.Warn("[lifecycle] previous market redeem attempt failed",
			"attempt", i+1,
			"condition_id", conditionID,
			"error", err,
		)
		time.Sleep(time.Duration(i+1) * time.Second)
	}

	return fmt.Errorf("previous market redeem failed after %d attempts: %w", retryCount, lastErr)
}

// checkTokenBalances 检查 token 余额
// 返回 (hasTokens, upBalance, downBalance, error)
// hasTokens: true 如果任一侧有余额，false 如果两侧余额都为 0
func (m *Manager) checkTokenBalances(upTokenID, downTokenID string) (bool, *big.Int, *big.Int, error) {
	if upTokenID == "" && downTokenID == "" {
		// 没有 token ID 信息，无法检查余额
		return true, nil, nil, fmt.Errorf("no token IDs available")
	}

	proxyAddr := m.sdk.Polygon.GetProxyWalletAddress()

	var upBalance, downBalance *big.Int

	// 检查 UP token 余额
	if upTokenID != "" {
		upID, ok := new(big.Int).SetString(upTokenID, 10)
		if ok {
			balance, err := m.sdk.Polygon.GetTokenBalance(upID, proxyAddr)
			if err != nil {
				return true, nil, nil, fmt.Errorf("failed to get UP token balance: %w", err)
			}
			upBalance = balance
		}
	}

	// 检查 DOWN token 余额
	if downTokenID != "" {
		downID, ok := new(big.Int).SetString(downTokenID, 10)
		if ok {
			balance, err := m.sdk.Polygon.GetTokenBalance(downID, proxyAddr)
			if err != nil {
				return true, nil, nil, fmt.Errorf("failed to get DOWN token balance: %w", err)
			}
			downBalance = balance
		}
	}

	hasTokens := (upBalance != nil && upBalance.Sign() > 0) || (downBalance != nil && downBalance.Sign() > 0)
	return hasTokens, upBalance, downBalance, nil
}

// clearPreviousMarket 清除上一个市场信息
func (m *Manager) clearPreviousMarket() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.prevConditionID = ""
	m.prevNegRisk = false
	m.prevUpTokenID = ""
	m.prevDownTokenID = ""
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

// GetPreviousConditionID 获取上一个市场的 conditionID
//
// 返回:
//   - conditionID: 上一个市场的条件 ID (空字符串表示无)
//   - negRisk: 是否为 NegRisk 市场
func (m *Manager) GetPreviousConditionID() (string, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.prevConditionID, m.prevNegRisk
}

// HasPreviousMarket 检查是否有待赎回的上一个市场
func (m *Manager) HasPreviousMarket() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.prevConditionID != ""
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
