package tracker

import (
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
	"github.com/polymarket/go-sdk/internal/websocket"
)

// UserChannel 管理 User Channel WebSocket 连接
// 负责订单和成交消息的接收与处理
type UserChannel struct {
	mu sync.RWMutex

	config      *WatcherConfig
	credentials *auth.Credentials
	markets     []string

	// WebSocket 客户端
	client *websocket.UserClient

	// 成交追踪器
	tracker *FillTracker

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
	clientVersion  int // 客户端版本号，用于检测 client 变更

	logger *slog.Logger
}

// NewUserChannel 创建 User Channel 管理器
func NewUserChannel(
	config *WatcherConfig,
	credentials *auth.Credentials,
	tracker *FillTracker,
	logger *slog.Logger,
) *UserChannel {
	if config == nil {
		config = DefaultWatcherConfig()
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &UserChannel{
		config:      config,
		credentials: credentials,
		tracker:     tracker,
		closeChan:   make(chan struct{}),
		logger:      logger,
	}
}

// Subscribe 订阅市场
func (uc *UserChannel) Subscribe(markets []string) error {
	uc.mu.Lock()
	defer uc.mu.Unlock()

	if uc.closed {
		return ErrWatcherClosed
	}

	if uc.started {
		return ErrAlreadyStarted
	}

	if len(markets) == 0 {
		return ErrEmptyMarkets
	}

	uc.markets = markets

	// 创建并连接 WebSocket 客户端
	if err := uc.connect(); err != nil {
		return err
	}

	uc.started = true

	// 启动消息处理协程
	go uc.processMessages()

	// 启动连接状态监控协程
	go uc.monitorConnection()

	uc.logger.Info("[user_channel] started", "markets", markets)

	return nil
}

// Resubscribe 重新订阅新的市场
func (uc *UserChannel) Resubscribe(markets []string) error {
	uc.mu.Lock()
	defer uc.mu.Unlock()

	if uc.closed {
		return ErrWatcherClosed
	}

	if len(markets) == 0 {
		return ErrEmptyMarkets
	}

	// 更新市场列表
	uc.markets = markets

	// 使用 UserClient.Resubscribe 接口重连
	if uc.client != nil {
		if err := uc.client.Resubscribe(markets); err != nil {
			return fmt.Errorf("resubscribe failed: %w", err)
		}
	} else {
		// 没有现有 client，创建新的
		if err := uc.connect(); err != nil {
			return err
		}
	}

	uc.logger.Info("[user_channel] resubscribed", "markets", markets)

	return nil
}

// Close 关闭 User Channel
func (uc *UserChannel) Close() {
	uc.closeOnce.Do(func() {
		uc.mu.Lock()
		uc.closed = true
		close(uc.closeChan)

		if uc.client != nil {
			uc.client.Close()
			uc.client = nil
		}
		uc.mu.Unlock()

		uc.logger.Info("[user_channel] closed")
	})
}

// IsConnected 检查是否已连接
func (uc *UserChannel) IsConnected() bool {
	uc.mu.RLock()
	defer uc.mu.RUnlock()

	if uc.client == nil {
		return false
	}

	status := uc.client.GetConnectionStatus()
	return status == websocket.StateActive
}

// IsHealthy 检查连接是否健康
func (uc *UserChannel) IsHealthy() bool {
	uc.mu.RLock()
	defer uc.mu.RUnlock()

	if uc.closed || !uc.started || uc.client == nil {
		return false
	}

	return uc.client.IsHealthy()
}

// GetConnectionStatus 获取连接状态
func (uc *UserChannel) GetConnectionStatus() websocket.ConnectionState {
	uc.mu.RLock()
	defer uc.mu.RUnlock()

	if uc.client == nil {
		return websocket.StateDisconnected
	}

	return uc.client.GetConnectionStatus()
}

// SetOnDisconnect 设置断连回调
func (uc *UserChannel) SetOnDisconnect(callback DisconnectCallback) {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	uc.onDisconnect = callback
}

// connect 创建并连接 WebSocket 客户端（需持有锁）
func (uc *UserChannel) connect() error {
	wsConfig := websocket.DefaultConfig()

	client, err := websocket.NewUserClient(wsConfig, uc.credentials)
	if err != nil {
		return err
	}

	if err := client.Subscribe(uc.markets); err != nil {
		client.Close()
		return err
	}

	uc.client = client
	uc.reconnectCount = 0
	uc.clientVersion++ // 递增版本号

	return nil
}

// processMessages 处理 WebSocket 消息
func (uc *UserChannel) processMessages() {
	var currentVersion int
	var orderChan <-chan *websocket.OrderMessage
	var tradeChan <-chan *websocket.TradeMessage

	for {
		// 检查是否需要更新 client
		uc.mu.RLock()
		if uc.closed {
			uc.mu.RUnlock()
			return
		}

		// 检测 client 变更
		if currentVersion != uc.clientVersion {
			currentVersion = uc.clientVersion
			if uc.client != nil {
				orderChan = uc.client.OrderUpdates()
				tradeChan = uc.client.TradeUpdates()
			} else {
				orderChan = nil
				tradeChan = nil
			}
		}
		uc.mu.RUnlock()

		// 如果没有有效的 channel，等待
		if orderChan == nil || tradeChan == nil {
			select {
			case <-uc.closeChan:
				return
			case <-time.After(100 * time.Millisecond):
				continue
			}
		}

		// 处理消息
		select {
		case <-uc.closeChan:
			return
		case msg, ok := <-orderChan:
			if !ok {
				// channel 关闭，强制刷新 client
				uc.mu.Lock()
				uc.clientVersion++
				uc.mu.Unlock()
				orderChan = nil
				tradeChan = nil
				continue
			}
			uc.tracker.HandleOrderMessage(msg)
		case msg, ok := <-tradeChan:
			if !ok {
				// channel 关闭，强制刷新 client
				uc.mu.Lock()
				uc.clientVersion++
				uc.mu.Unlock()
				orderChan = nil
				tradeChan = nil
				continue
			}
			uc.tracker.HandleTradeMessage(msg)
		}
	}
}

// monitorConnection 监控连接状态，处理断连重连
func (uc *UserChannel) monitorConnection() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-uc.closeChan:
			return
		case <-ticker.C:
			uc.checkConnectionAndReconnect()
		}
	}
}

// checkConnectionAndReconnect 检查连接状态，必要时重连
func (uc *UserChannel) checkConnectionAndReconnect() {
	uc.mu.Lock()

	if uc.closed || uc.client == nil {
		uc.mu.Unlock()
		return
	}

	status := uc.client.GetConnectionStatus()

	// 连接正常或正在处理中
	if status == websocket.StateActive || status == websocket.StateConnecting ||
		status == websocket.StateSubscribing || status == websocket.StateReconnecting {
		uc.mu.Unlock()
		return
	}

	// 已经在重连中
	if uc.reconnecting {
		uc.mu.Unlock()
		return
	}

	uc.reconnecting = true
	uc.mu.Unlock()

	uc.logger.Warn("[user_channel] connection lost, attempting reconnect",
		"status", status.String(),
	)

	// 执行重连
	uc.doReconnect()
}

// doReconnect 执行重连逻辑
func (uc *UserChannel) doReconnect() {
	defer func() {
		uc.mu.Lock()
		uc.reconnecting = false
		uc.mu.Unlock()
	}()

	maxRetries := uc.config.MaxReconnectRetries
	baseInterval := uc.config.ReconnectInterval

	for i := 0; i < maxRetries; i++ {
		select {
		case <-uc.closeChan:
			return
		default:
		}

		// 指数退避
		delay := baseInterval * time.Duration(1<<uint(i))
		if delay > 60*time.Second {
			delay = 60 * time.Second
		}

		uc.logger.Info("[user_channel] reconnect attempt",
			"attempt", i+1,
			"max", maxRetries,
			"delay", delay,
		)

		time.Sleep(delay)

		// 检查是否已关闭
		uc.mu.RLock()
		closed := uc.closed
		uc.mu.RUnlock()
		if closed {
			return
		}

		// 尝试重连
		if err := uc.reconnect(); err == nil {
			uc.logger.Info("[user_channel] reconnected successfully")
			return
		} else {
			uc.logger.Warn("[user_channel] reconnect failed",
				"attempt", i+1,
				"error", err,
			)
		}
	}

	// 重连失败，通知 Engine
	uc.logger.Error("[user_channel] all reconnect attempts failed")

	uc.mu.RLock()
	callback := uc.onDisconnect
	uc.mu.RUnlock()

	if callback != nil {
		callback()
	}
}

// reconnect 执行一次重连
func (uc *UserChannel) reconnect() error {
	uc.mu.Lock()
	defer uc.mu.Unlock()

	// 使用 UserClient.Resubscribe 接口重连
	if uc.client != nil {
		if err := uc.client.Resubscribe(uc.markets); err != nil {
			return fmt.Errorf("reconnect failed: %w", err)
		}
		uc.reconnectCount = 0
		return nil
	}

	// 没有现有 client，创建新的
	return uc.connect()
}
