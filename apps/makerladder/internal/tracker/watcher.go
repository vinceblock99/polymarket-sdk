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
// 负责管理 User Channel (成交) 和 Market Channel (订单簿) 连接
type Watcher struct {
	mu sync.RWMutex

	config      *WatcherConfig
	credentials *auth.Credentials

	// WebSocket 客户端
	userClient   *websocket.UserClient   // User Channel: 订单成交
	marketClient *websocket.MarketClient // Market Channel: 订单簿

	// 成交追踪器
	tracker *FillTracker

	// 当前订阅的市场
	markets []string

	// 当前订阅的 tokens (UP/DOWN)
	upTokenID   string
	downTokenID string

	// 回调
	onDisconnect DisconnectCallback

	// 状态
	started   bool
	closed    bool
	closeChan chan struct{}
	closeOnce sync.Once

	// 重连控制
	reconnecting   bool
	reconnectCount int

	// 客户端版本号，用于检测 client 变更
	clientVersion int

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

	return &Watcher{
		config:      config,
		credentials: credentials,
		tracker:     NewFillTracker(logger),
		closeChan:   make(chan struct{}),
		logger:      logger,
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

	// 创建并启动 User Channel WebSocket 客户端（订单成交）
	if err := w.connect(); err != nil {
		return err
	}

	// 启动 Market Channel（订单簿），如果已设置 tokenIDs
	if err := w.subscribeOrderBooks(); err != nil {
		w.logger.Warn("[watcher] failed to subscribe orderbooks", "error", err)
		// 不阻止启动，订单簿订阅失败不影响成交追踪
	}

	w.started = true

	// 启动消息处理协程
	go w.processMessages()

	// 启动连接状态监控协程
	go w.monitorConnection()

	w.logger.Info("[watcher] started",
		"markets", markets,
	)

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

	// 使用 UserClient.Resubscribe 接口
	// 内部关闭旧 WSClient 并创建新 WSClient，但 UserManager 的 channel 保持不变
	if w.userClient != nil {
		if err := w.userClient.Resubscribe(markets); err != nil {
			return fmt.Errorf("resubscribe user channel failed: %w", err)
		}
	} else {
		// 没有现有 client，创建新的
		if err := w.connect(); err != nil {
			return err
		}
	}

	// 重新订阅订单簿
	if err := w.resubscribeOrderBooks(); err != nil {
		w.logger.Warn("[watcher] failed to resubscribe orderbooks", "error", err)
		// 不阻止重新订阅，订单簿订阅失败不影响成交追踪
	}

	w.logger.Info("[watcher] resubscribed",
		"markets", markets,
	)

	return nil
}

// Close 关闭 Watcher
func (w *Watcher) Close() {
	w.closeOnce.Do(func() {
		w.mu.Lock()
		w.closed = true
		close(w.closeChan)

		if w.userClient != nil {
			w.userClient.Close()
			w.userClient = nil
		}
		w.mu.Unlock()

		// 停止 tracker
		w.tracker.Stop()

		w.logger.Info("[watcher] closed")
	})
}

// IsConnected 检查是否已连接
func (w *Watcher) IsConnected() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.userClient == nil {
		return false
	}

	status := w.userClient.GetConnectionStatus()
	return status == websocket.StateActive
}

// IsHealthy 检查 Watcher 是否健康
// 健康条件：已启动、未关闭、连接处于 Active 状态
func (w *Watcher) IsHealthy() bool {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.closed || !w.started || w.userClient == nil {
		return false
	}

	return w.userClient.IsHealthy()
}

// GetConnectionStatus 获取连接状态
func (w *Watcher) GetConnectionStatus() websocket.ConnectionState {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.userClient == nil {
		return websocket.StateDisconnected
	}

	return w.userClient.GetConnectionStatus()
}

// connect 创建并连接 WebSocket 客户端 (需要持有锁)
func (w *Watcher) connect() error {
	wsConfig := websocket.DefaultConfig()

	client, err := websocket.NewUserClient(wsConfig, w.credentials)
	if err != nil {
		return err
	}

	if err := client.Subscribe(w.markets); err != nil {
		client.Close()
		return err
	}

	w.userClient = client
	w.reconnectCount = 0
	w.clientVersion++ // 递增版本号，通知 processMessages 获取新 client

	return nil
}

// processMessages 处理 WebSocket 消息
//
// 改进：使用 clientVersion 检测 client 变更，避免在 reconnect 期间丢失消息
func (w *Watcher) processMessages() {
	var currentVersion int
	var orderChan <-chan *websocket.OrderMessage
	var tradeChan <-chan *websocket.TradeMessage

	for {
		// 检查是否需要更新 client
		w.mu.RLock()
		if w.closed {
			w.mu.RUnlock()
			return
		}

		// 检测 client 变更
		if currentVersion != w.clientVersion {
			currentVersion = w.clientVersion
			if w.userClient != nil {
				orderChan = w.userClient.OrderUpdates()
				tradeChan = w.userClient.TradeUpdates()
			} else {
				orderChan = nil
				tradeChan = nil
			}
		}
		w.mu.RUnlock()

		// 如果没有有效的 channel，等待
		if orderChan == nil || tradeChan == nil {
			select {
			case <-w.closeChan:
				return
			case <-time.After(100 * time.Millisecond):
				continue
			}
		}

		// 处理消息
		select {
		case <-w.closeChan:
			return
		case msg, ok := <-orderChan:
			if !ok {
				// channel 关闭，强制刷新 client
				w.mu.Lock()
				w.clientVersion++
				w.mu.Unlock()
				orderChan = nil
				tradeChan = nil
				continue
			}
			w.tracker.HandleOrderMessage(msg)
		case msg, ok := <-tradeChan:
			if !ok {
				// channel 关闭，强制刷新 client
				w.mu.Lock()
				w.clientVersion++
				w.mu.Unlock()
				orderChan = nil
				tradeChan = nil
				continue
			}
			w.tracker.HandleTradeMessage(msg)
		}
	}
}

// monitorConnection 监控连接状态，处理断连重连
func (w *Watcher) monitorConnection() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-w.closeChan:
			return
		case <-ticker.C:
			w.checkConnectionAndReconnect()
		}
	}
}

// checkConnectionAndReconnect 检查连接状态，必要时重连
func (w *Watcher) checkConnectionAndReconnect() {
	w.mu.Lock()

	if w.closed || w.userClient == nil {
		w.mu.Unlock()
		return
	}

	status := w.userClient.GetConnectionStatus()

	// 连接正常或正在处理中
	if status == websocket.StateActive || status == websocket.StateConnecting ||
		status == websocket.StateSubscribing || status == websocket.StateReconnecting {
		w.mu.Unlock()
		return
	}

	// 已经在重连中
	if w.reconnecting {
		w.mu.Unlock()
		return
	}

	w.reconnecting = true
	w.mu.Unlock()

	w.logger.Warn("[watcher] connection lost, attempting reconnect",
		"status", status.String(),
	)

	// 执行重连
	w.doReconnect()
}

// doReconnect 执行重连逻辑
func (w *Watcher) doReconnect() {
	defer func() {
		w.mu.Lock()
		w.reconnecting = false
		w.mu.Unlock()
	}()

	maxRetries := w.config.MaxReconnectRetries
	baseInterval := w.config.ReconnectInterval

	for i := 0; i < maxRetries; i++ {
		select {
		case <-w.closeChan:
			return
		default:
		}

		// 指数退避
		delay := baseInterval * time.Duration(1<<uint(i))
		if delay > 60*time.Second {
			delay = 60 * time.Second
		}

		w.logger.Info("[watcher] reconnect attempt",
			"attempt", i+1,
			"max", maxRetries,
			"delay", delay,
		)

		time.Sleep(delay)

		// 检查是否已关闭
		w.mu.RLock()
		closed := w.closed
		w.mu.RUnlock()
		if closed {
			return
		}

		// 尝试重连
		if err := w.reconnect(); err == nil {
			w.logger.Info("[watcher] reconnected successfully")
			return
		} else {
			w.logger.Warn("[watcher] reconnect failed",
				"attempt", i+1,
				"error", err,
			)
		}
	}

	// 重连失败，通知 Engine
	w.logger.Error("[watcher] all reconnect attempts failed")

	w.mu.RLock()
	callback := w.onDisconnect
	w.mu.RUnlock()

	if callback != nil {
		callback()
	}
}

// reconnect 执行一次重连
func (w *Watcher) reconnect() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	// 使用 UserClient.Resubscribe 接口重连
	// 内部关闭旧 WSClient 并创建新 WSClient，但 UserManager 的 channel 保持不变
	if w.userClient != nil {
		if err := w.userClient.Resubscribe(w.markets); err != nil {
			return fmt.Errorf("reconnect failed: %w", err)
		}
		w.reconnectCount = 0
		return nil
	}

	// 没有现有 client，创建新的
	return w.connect()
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
// OrderBook 订阅管理（Market Channel）
// ============================================================================

// subscribeOrderBooks 订阅订单簿（内部方法，需持有锁）
func (w *Watcher) subscribeOrderBooks() error {
	// 检查是否已设置 tokenIDs
	if w.upTokenID == "" || w.downTokenID == "" {
		// 尚未设置 token，跳过订单簿订阅
		return nil
	}

	// 创建 MarketClient
	config := websocket.DefaultConfig()
	w.marketClient = websocket.NewMarketClient(config)

	// 订阅 UP/DOWN token 的订单簿
	tokenIDs := []string{w.upTokenID, w.downTokenID}
	if err := w.marketClient.Subscribe(tokenIDs); err != nil {
		return fmt.Errorf("subscribe orderbooks: %w", err)
	}

	w.logger.Info("[watcher] orderbooks subscribed",
		"up_token", w.upTokenID,
		"down_token", w.downTokenID,
	)

	return nil
}

// resubscribeOrderBooks 重新订阅订单簿（内部方法，需持有锁）
func (w *Watcher) resubscribeOrderBooks() error {
	// 检查是否已设置 tokenIDs
	if w.upTokenID == "" || w.downTokenID == "" {
		// 尚未设置 token，跳过订单簿订阅
		return nil
	}

	// 如果没有 MarketClient，创建并订阅
	if w.marketClient == nil {
		return w.subscribeOrderBooks()
	}

	// 重新订阅
	tokenIDs := []string{w.upTokenID, w.downTokenID}
	if err := w.marketClient.Resubscribe(tokenIDs); err != nil {
		return fmt.Errorf("resubscribe orderbooks: %w", err)
	}

	w.logger.Info("[watcher] orderbooks resubscribed",
		"up_token", w.upTokenID,
		"down_token", w.downTokenID,
	)

	return nil
}

// GetOrderBookBBO 获取 UP/DOWN 的最优买卖价
// 返回: upBid, upAsk, downBid, downAsk (nil 表示不可用)
func (w *Watcher) GetOrderBookBBO() (upBid, upAsk, downBid, downAsk *websocket.BestPrice) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.marketClient == nil {
		return nil, nil, nil, nil
	}

	// 获取 UP token 的 BBO
	if w.upTokenID != "" {
		if bbo, err := w.marketClient.GetBBO(w.upTokenID); err == nil && bbo != nil {
			upBid = bbo.BestBid
			upAsk = bbo.BestAsk
		}
	}

	// 获取 DOWN token 的 BBO
	if w.downTokenID != "" {
		if bbo, err := w.marketClient.GetBBO(w.downTokenID); err == nil && bbo != nil {
			downBid = bbo.BestBid
			downAsk = bbo.BestAsk
		}
	}

	return upBid, upAsk, downBid, downAsk
}

// GetMidPrice 获取指定 token 的中间价
func (w *Watcher) GetMidPrice(tokenID string) (decimal.Decimal, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.marketClient == nil {
		return decimal.Zero, websocket.ErrNotInitialized
	}
	return w.marketClient.GetMidPrice(tokenID)
}

// GetSpread 获取指定 token 的价差
func (w *Watcher) GetSpread(tokenID string) (decimal.Decimal, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.marketClient == nil {
		return decimal.Zero, websocket.ErrNotInitialized
	}
	return w.marketClient.GetSpread(tokenID)
}

// SimulateBuyAsks 模拟买入指定 token 的卖单
// 用于计算吃单的加权平均成交价格
func (w *Watcher) SimulateBuyAsks(tokenID string, requiredSize decimal.Decimal) (*websocket.FillResult, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	if w.marketClient == nil {
		return nil, websocket.ErrNotInitialized
	}
	return w.marketClient.SimulateBuyAsks(tokenID, requiredSize)
}
