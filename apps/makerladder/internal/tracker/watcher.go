package tracker

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/shopspring/decimal"
)

// Watcher WebSocket 订阅管理器
// 组合 User Channel (成交) 和 Market Channel (订单簿)
type Watcher struct {
	mu sync.RWMutex

	config      *WatcherConfig
	credentials *auth.Credentials

	// 两个独立的 WebSocket Channel
	userChannel   *UserChannel   // User Channel: 订单/成交消息
	marketChannel *MarketChannel // Market Channel: 订单簿数据

	// 成交追踪器
	tracker *FillTracker

	// 当前订阅的市场和 tokens
	markets     []string
	upTokenID   string
	downTokenID string

	// 回调
	onDisconnect DisconnectCallback

	// 状态
	started   bool
	closed    bool
	closeChan chan struct{}
	closeOnce sync.Once

	logger *slog.Logger
}

// NewWatcher 创建 Watcher
func NewWatcher(
	config *WatcherConfig,
	credentials *auth.Credentials,
	logger *slog.Logger,
) *Watcher {
	if config == nil {
		config = DefaultWatcherConfig()
	}
	if logger == nil {
		logger = slog.Default()
	}

	tracker := NewFillTracker(logger)

	return &Watcher{
		config:        config,
		credentials:   credentials,
		tracker:       tracker,
		userChannel:   NewUserChannel(config, credentials, tracker, logger),
		marketChannel: NewMarketChannel(config, logger),
		closeChan:     make(chan struct{}),
		logger:        logger,
	}
}

// SetTokenOutcomes 设置 token ID 到 outcome 的映射
func (w *Watcher) SetTokenOutcomes(upTokenID, downTokenID string) {
	w.mu.Lock()
	w.upTokenID = upTokenID
	w.downTokenID = downTokenID
	w.mu.Unlock()

	w.tracker.SetTokenOutcomes(upTokenID, downTokenID)
}

// SetOnFill 设置成交回调
func (w *Watcher) SetOnFill(callback FillCallback) {
	w.tracker.SetOnFill(callback)
}

// SetOnOrderEvent 设置订单事件回调
func (w *Watcher) SetOnOrderEvent(callback OrderEventCallback) {
	w.tracker.SetOnOrderEvent(callback)
}

// SetOnMined 设置上链回调
func (w *Watcher) SetOnMined(callback MinedCallback) {
	w.tracker.SetOnMined(callback)
}

// SetOnDisconnect 设置断连回调 (重连失败后调用)
func (w *Watcher) SetOnDisconnect(callback DisconnectCallback) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.onDisconnect = callback

	// 设置到两个 channel
	w.userChannel.SetOnDisconnect(callback)
	w.marketChannel.SetOnDisconnect(callback)
}

// Subscribe 订阅市场
func (w *Watcher) Subscribe(markets []string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return ErrWatcherClosed
	}

	if w.started {
		return ErrAlreadyStarted
	}

	if len(markets) == 0 {
		return ErrEmptyMarkets
	}

	w.markets = markets

	// 启动 User Channel（订单成交）
	if err := w.userChannel.Subscribe(markets); err != nil {
		return fmt.Errorf("subscribe user channel: %w", err)
	}

	// 启动 Market Channel（订单簿），如果已设置 tokenIDs
	if w.upTokenID != "" && w.downTokenID != "" {
		tokenIDs := []string{w.upTokenID, w.downTokenID}
		if err := w.marketChannel.Subscribe(tokenIDs); err != nil {
			w.logger.Warn("[watcher] failed to subscribe market channel", "error", err)
			// 不阻止启动，订单簿订阅失败不影响成交追踪
		}
	}

	w.started = true

	w.logger.Info("[watcher] started", "markets", markets)

	return nil
}

// Resubscribe 重新订阅新的市场 (用于市场切换)
func (w *Watcher) Resubscribe(markets []string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return ErrWatcherClosed
	}

	if len(markets) == 0 {
		return ErrEmptyMarkets
	}

	// 重置追踪器 (保留 tokenOutcomes)
	w.tracker.Reset()

	// 更新市场列表
	w.markets = markets

	// 重新订阅 User Channel
	if err := w.userChannel.Resubscribe(markets); err != nil {
		return fmt.Errorf("resubscribe user channel: %w", err)
	}

	// 重新订阅 Market Channel（如果已设置 tokenIDs）
	if w.upTokenID != "" && w.downTokenID != "" {
		tokenIDs := []string{w.upTokenID, w.downTokenID}
		if err := w.marketChannel.Resubscribe(tokenIDs); err != nil {
			w.logger.Warn("[watcher] failed to resubscribe market channel", "error", err)
			// 不阻止重新订阅，订单簿订阅失败不影响成交追踪
		}
	}

	w.logger.Info("[watcher] resubscribed", "markets", markets)

	return nil
}

// Close 关闭 Watcher
func (w *Watcher) Close() {
	w.closeOnce.Do(func() {
		w.mu.Lock()
		w.closed = true
		close(w.closeChan)
		w.mu.Unlock()

		// 关闭两个 channel
		w.userChannel.Close()
		w.marketChannel.Close()

		// 停止 tracker
		w.tracker.Stop()

		w.logger.Info("[watcher] closed")
	})
}

// IsConnected 检查 User Channel 是否已连接
func (w *Watcher) IsConnected() bool {
	return w.userChannel.IsConnected()
}

// IsHealthy 检查 Watcher 是否健康
// 健康条件：已启动、未关闭、User Channel 连接正常
func (w *Watcher) IsHealthy() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.closed || !w.started {
		return false
	}

	return w.userChannel.IsHealthy()
}

// GetConnectionStatus 获取 User Channel 连接状态
func (w *Watcher) GetConnectionStatus() websocket.ConnectionState {
	return w.userChannel.GetConnectionStatus()
}

// ResetTracker 重置追踪器状态
func (w *Watcher) ResetTracker() {
	w.tracker.Reset()
}

// RegisterTakerOrder 预注册订单 ID 并处理已存在的 pending trades
//
// 背景：Taker 订单没有 PLACEMENT 消息，只有 Trade MATCHED。
// 问题：Trade MATCHED 可能在 HTTP 响应返回前到达（网络竞态），此时 orderID 未注册。
// 解决：下单后立即预注册 orderID，同时处理可能已进入 pendingTrades 的成交。
func (w *Watcher) RegisterTakerOrder(orderID string) {
	w.tracker.RegisterTakerOrder(orderID)
}

// ClearTokenOutcomes 清理 token 映射
func (w *Watcher) ClearTokenOutcomes() {
	w.tracker.ClearTokenOutcomes()
}

// WaitForConnection 等待连接建立
func (w *Watcher) WaitForConnection(ctx context.Context, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)

	for {
		if w.IsConnected() {
			return nil
		}

		if time.Now().After(deadline) {
			return ErrConnectionTimeout
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-w.closeChan:
			return ErrWatcherClosed
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// ============================================================================
// Market Channel 订单簿查询接口
// ============================================================================

// GetBestBid 获取指定 token 的最优买价
func (w *Watcher) GetBestBid(tokenID string) (*websocket.BestPrice, error) {
	return w.marketChannel.GetBestBid(tokenID)
}

// GetBestAsk 获取指定 token 的最优卖价
func (w *Watcher) GetBestAsk(tokenID string) (*websocket.BestPrice, error) {
	return w.marketChannel.GetBestAsk(tokenID)
}

// GetMidPrice 获取指定 token 的中间价
func (w *Watcher) GetMidPrice(tokenID string) (decimal.Decimal, error) {
	return w.marketChannel.GetMidPrice(tokenID)
}

// GetSpread 获取指定 token 的价差
func (w *Watcher) GetSpread(tokenID string) (decimal.Decimal, error) {
	return w.marketChannel.GetSpread(tokenID)
}

// SimulateBuyAsks 模拟买入指定 token 的卖单
// 用于计算吃单的加权平均成交价格
func (w *Watcher) SimulateBuyAsks(tokenID string, requiredSize decimal.Decimal) (*websocket.FillResult, error) {
	return w.marketChannel.SimulateBuyAsks(tokenID, requiredSize)
}
