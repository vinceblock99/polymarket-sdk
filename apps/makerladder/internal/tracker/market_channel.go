package tracker

import (
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/shopspring/decimal"
)

// MarketChannel 管理 Market Channel WebSocket 连接
// 负责订单簿数据的接收与查询
type MarketChannel struct {
	mu sync.RWMutex

	config   *WatcherConfig
	tokenIDs []string // 当前订阅的 token IDs

	// WebSocket 客户端
	client *websocket.MarketClient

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

// NewMarketChannel 创建 Market Channel 管理器
func NewMarketChannel(
	config *WatcherConfig,
	logger *slog.Logger,
) *MarketChannel {
	if config == nil {
		config = DefaultWatcherConfig()
	}
	if logger == nil {
		logger = slog.Default()
	}

	return &MarketChannel{
		config:    config,
		closeChan: make(chan struct{}),
		logger:    logger,
	}
}

// Subscribe 订阅订单簿
func (mc *MarketChannel) Subscribe(tokenIDs []string) error {
	mc.mu.Lock()
	defer mc.mu.Unlock()

	if mc.closed {
		return ErrWatcherClosed
	}

	if mc.started {
		return ErrAlreadyStarted
	}

	if len(tokenIDs) == 0 {
		return ErrEmptyMarkets
	}

	mc.tokenIDs = tokenIDs

	// 创建并连接 WebSocket 客户端
	if err := mc.connect(); err != nil {
		return err
	}

	mc.started = true

	// 启动连接状态监控协程
	go mc.monitorConnection()

	mc.logger.Info("[market_channel] started", "token_ids", tokenIDs)

	return nil
}

// Resubscribe 重新订阅订单簿
func (mc *MarketChannel) Resubscribe(tokenIDs []string) error {
	mc.mu.Lock()
	defer mc.mu.Unlock()

	if mc.closed {
		return ErrWatcherClosed
	}

	if len(tokenIDs) == 0 {
		return ErrEmptyMarkets
	}

	// 更新 token 列表
	mc.tokenIDs = tokenIDs

	// 使用 MarketClient.Resubscribe 接口重连
	if mc.client != nil {
		if err := mc.client.Resubscribe(tokenIDs); err != nil {
			return fmt.Errorf("resubscribe failed: %w", err)
		}
	} else {
		// 没有现有 client，创建新的
		if err := mc.connect(); err != nil {
			return err
		}
	}

	mc.logger.Info("[market_channel] resubscribed", "token_ids", tokenIDs)

	return nil
}

// Close 关闭 Market Channel
func (mc *MarketChannel) Close() {
	mc.closeOnce.Do(func() {
		mc.mu.Lock()
		mc.closed = true
		close(mc.closeChan)

		if mc.client != nil {
			mc.client.Close()
			mc.client = nil
		}
		mc.mu.Unlock()

		mc.logger.Info("[market_channel] closed")
	})
}

// IsConnected 检查是否已连接（至少一个 token 连接正常）
func (mc *MarketChannel) IsConnected() bool {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	if mc.client == nil {
		return false
	}

	statusMap := mc.client.GetConnectionStatus()
	for _, status := range statusMap {
		if status == websocket.StateActive {
			return true
		}
	}
	return false
}

// IsHealthy 检查连接是否健康
func (mc *MarketChannel) IsHealthy() bool {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	if mc.closed || !mc.started || mc.client == nil {
		return false
	}

	return mc.client.IsHealthy()
}

// GetConnectionStatus 获取所有 token 的连接状态
func (mc *MarketChannel) GetConnectionStatus() map[string]websocket.ConnectionState {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	if mc.client == nil {
		return nil
	}

	return mc.client.GetConnectionStatus()
}

// SetOnDisconnect 设置断连回调
func (mc *MarketChannel) SetOnDisconnect(callback DisconnectCallback) {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	mc.onDisconnect = callback
}

// connect 创建并连接 WebSocket 客户端（需持有锁）
func (mc *MarketChannel) connect() error {
	wsConfig := websocket.DefaultConfig()

	client := websocket.NewMarketClient(wsConfig)

	if err := client.Subscribe(mc.tokenIDs); err != nil {
		return err
	}

	mc.client = client
	mc.reconnectCount = 0

	return nil
}

// monitorConnection 监控连接状态，处理断连重连
func (mc *MarketChannel) monitorConnection() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-mc.closeChan:
			return
		case <-ticker.C:
			mc.checkConnectionAndReconnect()
		}
	}
}

// checkConnectionAndReconnect 检查连接状态，必要时重连
func (mc *MarketChannel) checkConnectionAndReconnect() {
	mc.mu.Lock()

	if mc.closed || mc.client == nil {
		mc.mu.Unlock()
		return
	}

	statusMap := mc.client.GetConnectionStatus()

	// 检查是否有任何连接需要重连
	needReconnect := false
	for _, status := range statusMap {
		// 如果有任何连接不是正常或处理中状态，需要重连
		if status != websocket.StateActive && status != websocket.StateConnecting &&
			status != websocket.StateSubscribing && status != websocket.StateReconnecting {
			needReconnect = true
			break
		}
	}

	if !needReconnect {
		mc.mu.Unlock()
		return
	}

	// 已经在重连中
	if mc.reconnecting {
		mc.mu.Unlock()
		return
	}

	mc.reconnecting = true
	mc.mu.Unlock()

	mc.logger.Warn("[market_channel] connection lost, attempting reconnect",
		"status_map", statusMap,
	)

	// 执行重连
	mc.doReconnect()
}

// doReconnect 执行重连逻辑
func (mc *MarketChannel) doReconnect() {
	defer func() {
		mc.mu.Lock()
		mc.reconnecting = false
		mc.mu.Unlock()
	}()

	maxRetries := mc.config.MaxReconnectRetries
	baseInterval := mc.config.ReconnectInterval

	for i := 0; i < maxRetries; i++ {
		select {
		case <-mc.closeChan:
			return
		default:
		}

		// 指数退避
		delay := baseInterval * time.Duration(1<<uint(i))
		if delay > 60*time.Second {
			delay = 60 * time.Second
		}

		mc.logger.Info("[market_channel] reconnect attempt",
			"attempt", i+1,
			"max", maxRetries,
			"delay", delay,
		)

		time.Sleep(delay)

		// 检查是否已关闭
		mc.mu.RLock()
		closed := mc.closed
		mc.mu.RUnlock()
		if closed {
			return
		}

		// 尝试重连
		if err := mc.reconnect(); err == nil {
			mc.logger.Info("[market_channel] reconnected successfully")
			return
		} else {
			mc.logger.Warn("[market_channel] reconnect failed",
				"attempt", i+1,
				"error", err,
			)
		}
	}

	// 重连失败，通知上层
	mc.logger.Error("[market_channel] all reconnect attempts failed")

	mc.mu.RLock()
	callback := mc.onDisconnect
	mc.mu.RUnlock()

	if callback != nil {
		callback()
	}
}

// reconnect 执行一次重连
func (mc *MarketChannel) reconnect() error {
	mc.mu.Lock()
	defer mc.mu.Unlock()

	// 使用 MarketClient.Resubscribe 接口重连
	if mc.client != nil {
		if err := mc.client.Resubscribe(mc.tokenIDs); err != nil {
			return fmt.Errorf("reconnect failed: %w", err)
		}
		mc.reconnectCount = 0
		return nil
	}

	// 没有现有 client，创建新的
	return mc.connect()
}

// ============================================================================
// 订单簿查询接口
// ============================================================================

// GetBestBid 获取指定 token 的最优买价
func (mc *MarketChannel) GetBestBid(tokenID string) (*websocket.BestPrice, error) {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	if mc.client == nil {
		return nil, websocket.ErrNotInitialized
	}
	return mc.client.GetBestBid(tokenID)
}

// GetBestAsk 获取指定 token 的最优卖价
func (mc *MarketChannel) GetBestAsk(tokenID string) (*websocket.BestPrice, error) {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	if mc.client == nil {
		return nil, websocket.ErrNotInitialized
	}
	return mc.client.GetBestAsk(tokenID)
}

// GetMidPrice 获取指定 token 的中间价
func (mc *MarketChannel) GetMidPrice(tokenID string) (decimal.Decimal, error) {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	if mc.client == nil {
		return decimal.Zero, websocket.ErrNotInitialized
	}
	return mc.client.GetMidPrice(tokenID)
}

// GetSpread 获取指定 token 的价差
func (mc *MarketChannel) GetSpread(tokenID string) (decimal.Decimal, error) {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	if mc.client == nil {
		return decimal.Zero, websocket.ErrNotInitialized
	}
	return mc.client.GetSpread(tokenID)
}

// SimulateBuyAsks 模拟买入指定 token 的卖单
func (mc *MarketChannel) SimulateBuyAsks(tokenID string, requiredSize decimal.Decimal) (*websocket.FillResult, error) {
	mc.mu.RLock()
	defer mc.mu.RUnlock()

	if mc.client == nil {
		return nil, websocket.ErrNotInitialized
	}
	return mc.client.SimulateBuyAsks(tokenID, requiredSize)
}
