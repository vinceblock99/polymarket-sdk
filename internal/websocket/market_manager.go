package websocket

import (
	"encoding/json"
	"strconv"
	"sync"

	"github.com/polymarket/go-sdk/pkg/logger"
)

// ============================================================================
// marketManager - Market Channel 订单簿管理器（内部使用）
// ============================================================================

// marketManager Market Channel 订单簿管理器（仅供 MarketClient 使用）
type marketManager struct {
	mu sync.RWMutex

	config *Config
	pool   *WSPool

	// tokenID -> OrderBook
	orderBooks map[string]*OrderBook

	// 更新通知channel
	updateChan chan OrderBookUpdate

	// 待处理的price_change消息（订单簿初始化前）
	pendingChanges map[string][]*pendingPriceChange

	// 关闭控制
	closeChan chan struct{}
	closeOnce sync.Once
}

// pendingPriceChange 待处理的价格变动
type pendingPriceChange struct {
	change    *PriceChange
	timestamp int64
}

// maxPendingChanges 每个 token 最大待处理消息数，防止内存泄漏
const maxPendingChanges = 500

// ============================================================================
// 构造函数
// ============================================================================

// newMarketManager 创建新的订单簿管理器（仅供 MarketClient 使用）
func newMarketManager(config *Config) *marketManager {
	if config == nil {
		config = DefaultConfig()
	}

	return &marketManager{
		config:         config,
		orderBooks:     make(map[string]*OrderBook),
		updateChan:     make(chan OrderBookUpdate, config.UpdateChannelSize),
		pendingChanges: make(map[string][]*pendingPriceChange),
		closeChan:      make(chan struct{}),
	}
}

// ============================================================================
// 生命周期方法
// ============================================================================

// Subscribe 订阅token列表
func (m *marketManager) Subscribe(tokenIDs []string) error {
	m.mu.Lock()

	// 初始化订单簿
	for _, tokenID := range tokenIDs {
		if _, exists := m.orderBooks[tokenID]; !exists {
			m.orderBooks[tokenID] = NewOrderBook(tokenID)
			m.pendingChanges[tokenID] = make([]*pendingPriceChange, 0)
		}
	}

	m.mu.Unlock()

	// 创建连接池
	m.pool = NewWSPool(m.config)

	// 设置消息处理回调
	m.pool.SetMessageHandler(m.handleMessage)

	// 设置状态变更回调
	m.pool.SetStateChangeHandler(func(clientID string, state ConnectionState) {
		logger.WS("[MarketManager] connection state changed", "client", clientID, "state", state.String())

		// 如果断开连接，清除相关订单簿的初始化状态
		if state == StateReconnecting || state == StateDisconnected {
			m.handleClientDisconnect(clientID)
		}
	})

	// 建立连接并订阅
	return m.pool.Subscribe(tokenIDs)
}

// Resubscribe 重新订阅新的 token 列表
// 内部会关闭旧连接并建立新连接
func (m *marketManager) Resubscribe(tokenIDs []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 关闭旧连接池
	if m.pool != nil {
		m.pool.Close()
		m.pool = nil
	}

	// 重置订单簿
	m.orderBooks = make(map[string]*OrderBook)
	m.pendingChanges = make(map[string][]*pendingPriceChange)

	// 初始化新的订单簿
	for _, tokenID := range tokenIDs {
		m.orderBooks[tokenID] = NewOrderBook(tokenID)
		m.pendingChanges[tokenID] = make([]*pendingPriceChange, 0)
	}

	// 创建新的连接池
	m.pool = NewWSPool(m.config)

	// 设置消息处理回调
	m.pool.SetMessageHandler(m.handleMessage)

	// 设置状态变更回调
	m.pool.SetStateChangeHandler(func(clientID string, state ConnectionState) {
		logger.WS("[MarketManager] connection state changed", "client", clientID, "state", state.String())

		if state == StateReconnecting || state == StateDisconnected {
			m.handleClientDisconnect(clientID)
		}
	})

	// 建立连接并订阅
	return m.pool.Subscribe(tokenIDs)
}

// Close 关闭管理器
func (m *marketManager) Close() {
	m.closeOnce.Do(func() {
		close(m.closeChan)

		if m.pool != nil {
			m.pool.Close()
		}

		close(m.updateChan)
	})
}

// ============================================================================
// 状态查询方法
// ============================================================================

// GetConnectionStatus 获取连接状态
func (m *marketManager) GetConnectionStatus() map[string]ConnectionState {
	if m.pool == nil {
		return nil
	}
	return m.pool.GetStatus()
}

// IsInitialized 检查指定token的订单簿是否已初始化
func (m *marketManager) IsInitialized(tokenID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	ob, exists := m.orderBooks[tokenID]
	if !exists {
		return false
	}
	return ob.IsInitialized()
}

// IsAllInitialized 检查所有订单簿是否都已初始化
func (m *marketManager) IsAllInitialized() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, ob := range m.orderBooks {
		if !ob.IsInitialized() {
			return false
		}
	}

	return len(m.orderBooks) > 0
}

// ============================================================================
// 订单簿查询方法
// ============================================================================

// GetOrderBook 获取指定token的订单簿
func (m *marketManager) GetOrderBook(tokenID string) *OrderBook {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.orderBooks[tokenID]
}

// GetAllOrderBooks 获取所有订单簿
func (m *marketManager) GetAllOrderBooks() map[string]*OrderBook {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[string]*OrderBook)
	for k, v := range m.orderBooks {
		result[k] = v
	}
	return result
}

// ============================================================================
// 事件通道方法
// ============================================================================

// Updates 获取更新通知channel
func (m *marketManager) Updates() <-chan OrderBookUpdate {
	return m.updateChan
}

// ============================================================================
// 内部连接处理
// ============================================================================

// handleClientDisconnect 处理客户端断开连接
func (m *marketManager) handleClientDisconnect(clientID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.pool == nil {
		return
	}

	// 遍历所有订单簿，重置与该客户端相关的
	for tokenID, ob := range m.orderBooks {
		c := m.pool.GetClientForToken(tokenID)
		if c != nil && c.ID() == clientID {
			// 重置订单簿状态（保留对象引用，避免外部持有旧引用的问题）
			ob.Reset()
			m.pendingChanges[tokenID] = make([]*pendingPriceChange, 0)
			logger.WS("[MarketManager] reset orderbook due to disconnect", "token", tokenID, "client", clientID)
		}
	}
}

// ============================================================================
// 内部消息处理方法
// ============================================================================

// handleMessage 处理WebSocket消息
// 支持两种格式：
// 1. 数组格式（初始化订阅时批量发送）：[{event_type: "book", ...}, ...]
// 2. 单个对象格式（后续增量更新）：{event_type: "book", ...}
func (m *marketManager) handleMessage(data []byte) {
	// 检查是否是数组格式（以 '[' 开头）
	if len(data) > 0 && data[0] == '[' {
		m.handleMessageArray(data)
		return
	}

	// 单个对象格式
	m.handleSingleMessage(data)
}

// handleMessageArray 处理消息数组
func (m *marketManager) handleMessageArray(data []byte) {
	var rawMessages []json.RawMessage
	if err := json.Unmarshal(data, &rawMessages); err != nil {
		logger.WS("[MarketManager] failed to unmarshal message array", "error", err)
		return
	}

	logger.WS("[MarketManager] received batch", "count", len(rawMessages))

	for _, rawMsg := range rawMessages {
		m.handleSingleMessage(rawMsg)
	}
}

// handleSingleMessage 处理单条消息
func (m *marketManager) handleSingleMessage(data []byte) {
	// 首先解析消息类型
	var raw RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		logger.WS("[MarketManager] failed to unmarshal raw message", "error", err)
		return
	}

	switch raw.EventType {
	case EventTypeBook:
		m.handleBookMessage(data)
	case EventTypePriceChange:
		m.handlePriceChangeMessage(data)
	case EventTypeTickSizeChange:
		// 暂不处理tick size变更
	case EventTypeLastTradePrice:
		// 暂不处理最后成交价
	default:
		// 忽略未知消息类型
	}
}

// handleBookMessage 处理订单簿快照消息
func (m *marketManager) handleBookMessage(data []byte) {
	var msg BookMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		logger.WS("[MarketManager] failed to unmarshal book message", "error", err)
		return
	}

	// 解析时间戳
	ts, err := strconv.ParseInt(msg.Timestamp, 10, 64)
	if err != nil {
		logger.WS("[MarketManager] failed to parse timestamp", "error", err)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	ob, exists := m.orderBooks[msg.AssetID]
	if !exists {
		logger.WS("[MarketManager] received book for unknown token", "token", msg.AssetID)
		return
	}

	// 应用快照
	if ob.ApplyBookSnapshot(&msg, ts) {
		// 应用待处理的price_change消息
		pending := m.pendingChanges[msg.AssetID]
		appliedCount := 0
		for _, p := range pending {
			if p.timestamp >= ts {
				if ob.ApplyPriceChange(p.change, p.timestamp) {
					appliedCount++
				}
			}
		}
		if appliedCount > 0 {
			logger.WS("[MarketManager] applied pending price changes", "count", appliedCount, "token", msg.AssetID)
		}

		// 清空待处理消息
		m.pendingChanges[msg.AssetID] = make([]*pendingPriceChange, 0)

		// 发送更新通知
		m.sendUpdate(OrderBookUpdate{
			TokenID:   msg.AssetID,
			EventType: EventTypeBook,
			Timestamp: ts,
		})
	}
}

// handlePriceChangeMessage 处理价格变动消息
func (m *marketManager) handlePriceChangeMessage(data []byte) {
	var msg PriceChangeMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		logger.WS("[MarketManager] failed to unmarshal price_change message", "error", err)
		return
	}

	// 解析时间戳
	ts, err := strconv.ParseInt(msg.Timestamp, 10, 64)
	if err != nil {
		logger.WS("[MarketManager] failed to parse timestamp", "error", err)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// 处理每个价格变动
	for _, change := range msg.PriceChanges {
		changeCopy := change // 创建副本避免闭包问题

		ob, exists := m.orderBooks[change.AssetID]
		if !exists {
			logger.WS("[MarketManager] received price_change for unknown token", "token", change.AssetID)
			continue
		}

		// 如果订单簿未初始化，缓存消息（设置上限防止内存泄漏）
		if !ob.IsInitialized() {
			pending := m.pendingChanges[change.AssetID]
			if len(pending) < maxPendingChanges {
				m.pendingChanges[change.AssetID] = append(pending, &pendingPriceChange{
					change:    &changeCopy,
					timestamp: ts,
				})
			}
			// 超过上限则丢弃，等待 book snapshot 重新同步
			continue
		}

		// 应用价格变动
		if ob.ApplyPriceChange(&changeCopy, ts) {
			// 发送更新通知
			m.sendUpdate(OrderBookUpdate{
				TokenID:   change.AssetID,
				EventType: EventTypePriceChange,
				Timestamp: ts,
			})
		}
	}
}

// ============================================================================
// 内部发送方法
// ============================================================================

// sendUpdate 发送更新通知
func (m *marketManager) sendUpdate(update OrderBookUpdate) {
	select {
	case <-m.closeChan:
		return
	default:
	}

	select {
	case m.updateChan <- update:
	case <-m.closeChan:
		return
	default:
		// channel满了，丢弃旧消息
		select {
		case <-m.updateChan:
		default:
		}
		select {
		case m.updateChan <- update:
		case <-m.closeChan:
		default:
		}
	}
}
