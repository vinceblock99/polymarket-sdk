package trade

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
	"github.com/polymarket/go-sdk/internal/websocket"
)

// Watcher WebSocket 订阅管理器
// 负责管理 User Channel 连接，分发消息到 FillTracker
type Watcher struct {
	mu sync.RWMutex

	config      *WatcherConfig
	credentials *auth.Credentials

	// WebSocket 客户端
	userClient *websocket.UserClient

	// 成交追踪器
	tracker *FillTracker

	// 当前订阅的市场
	markets []string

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

	// 创建并启动 WebSocket 客户端
	if err := w.connect(); err != nil {
		return err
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

	// 关闭旧连接
	if w.userClient != nil {
		w.userClient.Close()
		w.userClient = nil
	}

	// 重置追踪器
	w.tracker.Reset()

	// 更新市场列表
	w.markets = markets

	// 重新连接
	if err := w.connect(); err != nil {
		return err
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

	return nil
}

// processMessages 处理 WebSocket 消息
func (w *Watcher) processMessages() {
	for {
		select {
		case <-w.closeChan:
			return
		default:
		}

		w.mu.RLock()
		client := w.userClient
		w.mu.RUnlock()

		if client == nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}

		orderChan := client.OrderUpdates()
		tradeChan := client.TradeUpdates()

		if orderChan == nil || tradeChan == nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}

		select {
		case <-w.closeChan:
			return
		case msg, ok := <-orderChan:
			if !ok {
				continue
			}
			w.tracker.HandleOrderMessage(msg)
		case msg, ok := <-tradeChan:
			if !ok {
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

	// 连接正常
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

	// 关闭旧连接
	if w.userClient != nil {
		w.userClient.Close()
		w.userClient = nil
	}

	// 创建新连接
	return w.connect()
}

// ResetTracker 重置追踪器状态
func (w *Watcher) ResetTracker() {
	w.tracker.Reset()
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
