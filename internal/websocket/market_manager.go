package websocket

import (
	"encoding/json"
	"strconv"
	"sync"
)

// MarketManager Market Channel 订单簿管理器
type MarketManager struct {
	mu sync.RWMutex

	config *Config
	pool   *WSPool
	logger Logger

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

// NewMarketManager 创建新的订单簿管理器
func NewMarketManager(config *Config) *MarketManager {
	if config == nil {
		config = DefaultConfig()
	}

	m := &MarketManager{
		config:         config,
		logger:         getLogger(config),
		orderBooks:     make(map[string]*OrderBook),
		updateChan:     make(chan OrderBookUpdate, config.UpdateChannelSize),
		pendingChanges: make(map[string][]*pendingPriceChange),
		closeChan:      make(chan struct{}),
	}

	return m
}

// Subscribe 订阅token列表
func (m *MarketManager) Subscribe(tokenIDs []string) error {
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
		m.logger.Printf("[MarketManager] client %s state changed to %s", clientID, state)

		// 如果断开连接，清除相关订单簿的初始化状态
		if state == StateReconnecting || state == StateDisconnected {
			m.handleClientDisconnect(clientID)
		}
	})

	// 建立连接并订阅
	return m.pool.Subscribe(tokenIDs)
}

// handleClientDisconnect 处理客户端断开连接
func (m *MarketManager) handleClientDisconnect(clientID string) {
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
			m.logger.Printf("[MarketManager] reset orderbook for token %s due to client %s disconnect", tokenID, clientID)
		}
	}
}

// handleMessage 处理WebSocket消息
// 支持两种格式：
// 1. 数组格式（初始化订阅时批量发送）：[{event_type: "book", ...}, ...]
// 2. 单个对象格式（后续增量更新）：{event_type: "book", ...}
func (m *MarketManager) handleMessage(data []byte) {
	// 检查是否是数组格式（以 '[' 开头）
	if len(data) > 0 && data[0] == '[' {
		m.handleMessageArray(data)
		return
	}

	// 单个对象格式
	m.handleSingleMessage(data)
}

// handleMessageArray 处理消息数组
func (m *MarketManager) handleMessageArray(data []byte) {
	var rawMessages []json.RawMessage
	if err := json.Unmarshal(data, &rawMessages); err != nil {
		m.logger.Printf("[MarketManager] failed to unmarshal message array: %v", err)
		return
	}

	m.logger.Printf("[MarketManager] received batch of %d messages", len(rawMessages))

	for _, rawMsg := range rawMessages {
		m.handleSingleMessage(rawMsg)
	}
}

// handleSingleMessage 处理单条消息
func (m *MarketManager) handleSingleMessage(data []byte) {
	// 首先解析消息类型
	var raw RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		m.logger.Printf("[MarketManager] failed to unmarshal raw message: %v", err)
		return
	}

	switch raw.EventType {
	case EventTypeBook:
		m.handleBookMessage(data)
	case EventTypePriceChange:
		m.handlePriceChangeMessage(data)
	case EventTypeTickSizeChange:
		// 暂不处理tick size变更
		//m.logger.Printf("[MarketManager] received tick_size_change message")
	case EventTypeLastTradePrice:
		// 暂不处理最后成交价
		//m.logger.Printf("[MarketManager] received last_trade_price message")
	default:
		//m.logger.Printf("[MarketManager] unknown event type: %s", raw.EventType)
	}
}

// handleBookMessage 处理订单簿快照消息
func (m *MarketManager) handleBookMessage(data []byte) {
	var msg BookMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		m.logger.Printf("[MarketManager] failed to unmarshal book message: %v", err)
		return
	}

	// 解析时间戳
	ts, err := strconv.ParseInt(msg.Timestamp, 10, 64)
	if err != nil {
		m.logger.Printf("[MarketManager] failed to parse timestamp: %v", err)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	ob, exists := m.orderBooks[msg.AssetID]
	if !exists {
		m.logger.Printf("[MarketManager] received book for unknown token: %s", msg.AssetID)
		return
	}

	// 应用快照
	if ob.ApplyBookSnapshot(&msg, ts) {
		//m.logger.Printf("[MarketManager] applied book snapshot for token %s, bids: %d, asks: %d",
		//	msg.AssetID, len(msg.Bids), len(msg.Asks))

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
			m.logger.Printf("[MarketManager] applied %d pending price changes for token %s", appliedCount, msg.AssetID)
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
func (m *MarketManager) handlePriceChangeMessage(data []byte) {
	var msg PriceChangeMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		m.logger.Printf("[MarketManager] failed to unmarshal price_change message: %v", err)
		return
	}

	// 解析时间戳
	ts, err := strconv.ParseInt(msg.Timestamp, 10, 64)
	if err != nil {
		m.logger.Printf("[MarketManager] failed to parse timestamp: %v", err)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// 处理每个价格变动
	for _, change := range msg.PriceChanges {
		changeCopy := change // 创建副本避免闭包问题

		ob, exists := m.orderBooks[change.AssetID]
		if !exists {
			m.logger.Printf("[MarketManager] received price_change for unknown token: %s", change.AssetID)
			continue
		}

		// 如果订单簿未初始化，缓存消息
		if !ob.IsInitialized() {
			m.pendingChanges[change.AssetID] = append(m.pendingChanges[change.AssetID], &pendingPriceChange{
				change:    &changeCopy,
				timestamp: ts,
			})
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

// sendUpdate 发送更新通知
func (m *MarketManager) sendUpdate(update OrderBookUpdate) {
	select {
	case m.updateChan <- update:
	default:
		// channel满了，丢弃旧消息
		select {
		case <-m.updateChan:
		default:
		}
		select {
		case m.updateChan <- update:
		default:
		}
	}
}

// Updates 获取更新通知channel
func (m *MarketManager) Updates() <-chan OrderBookUpdate {
	return m.updateChan
}

// GetOrderBook 获取指定token的订单簿
func (m *MarketManager) GetOrderBook(tokenID string) *OrderBook {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.orderBooks[tokenID]
}

// GetAllOrderBooks 获取所有订单簿
func (m *MarketManager) GetAllOrderBooks() map[string]*OrderBook {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[string]*OrderBook)
	for k, v := range m.orderBooks {
		result[k] = v
	}
	return result
}

// IsInitialized 检查指定token的订单簿是否已初始化
func (m *MarketManager) IsInitialized(tokenID string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	ob, exists := m.orderBooks[tokenID]
	if !exists {
		return false
	}
	return ob.IsInitialized()
}

// IsAllInitialized 检查所有订单簿是否都已初始化
func (m *MarketManager) IsAllInitialized() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, ob := range m.orderBooks {
		if !ob.IsInitialized() {
			return false
		}
	}

	return len(m.orderBooks) > 0
}

// GetConnectionStatus 获取连接状态
func (m *MarketManager) GetConnectionStatus() map[string]ConnectionState {
	if m.pool == nil {
		return nil
	}
	return m.pool.GetStatus()
}

// Close 关闭管理器
func (m *MarketManager) Close() {
	m.closeOnce.Do(func() {
		close(m.closeChan)

		if m.pool != nil {
			m.pool.Close()
		}

		close(m.updateChan)
	})
}
