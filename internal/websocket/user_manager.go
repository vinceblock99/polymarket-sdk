package websocket

import (
	"encoding/json"
	"strconv"
	"sync"
)

// UserManager User Channel 管理器
type UserManager struct {
	mu sync.RWMutex

	config      *Config
	authPayload *WSAuthPayload
	wsClient    *WSClient
	logger      Logger

	// 订阅的市场
	markets []string

	// 事件通道
	orderChan  chan *OrderMessage
	tradeChan  chan *TradeMessage
	updateChan chan *UserChannelUpdate

	// 回调
	onOrderCallback func(*OrderMessage)
	onTradeCallback func(*TradeMessage)

	// 关闭控制
	closeChan chan struct{}
	closeOnce sync.Once
}

// NewUserManager 创建新的 User Channel 管理器
func NewUserManager(config *Config, authPayload *WSAuthPayload) *UserManager {
	if config == nil {
		config = DefaultConfig()
	}

	return &UserManager{
		config:      config,
		authPayload: authPayload,
		logger:      getLogger(config),
		orderChan:   make(chan *OrderMessage, config.UpdateChannelSize),
		tradeChan:   make(chan *TradeMessage, config.UpdateChannelSize),
		updateChan:  make(chan *UserChannelUpdate, config.UpdateChannelSize),
		closeChan:   make(chan struct{}),
	}
}

// Subscribe 订阅市场列表
func (m *UserManager) Subscribe(markets []string) error {
	m.mu.Lock()
	m.markets = markets
	m.mu.Unlock()

	// 创建 User Channel WebSocket 客户端
	m.wsClient = NewWSClientForUser(
		"user-client",
		m.config.UserWSEndpoint,
		markets,
		m.config,
		m.authPayload,
	)

	// 设置消息处理回调
	m.wsClient.SetMessageHandler(m.handleMessage)

	// 设置状态变更回调
	m.wsClient.SetStateChangeHandler(func(state ConnectionState) {
		m.logger.Printf("[UserManager] connection state changed to %s", state)
	})

	// 建立连接
	return m.wsClient.Connect()
}

// handleMessage 处理 WebSocket 消息
func (m *UserManager) handleMessage(data []byte) {
	// 检查是否是数组格式
	if len(data) > 0 && data[0] == '[' {
		m.handleMessageArray(data)
		return
	}

	// 单个对象格式
	m.handleSingleMessage(data)
}

// handleMessageArray 处理消息数组
func (m *UserManager) handleMessageArray(data []byte) {
	var rawMessages []json.RawMessage
	if err := json.Unmarshal(data, &rawMessages); err != nil {
		m.logger.Printf("[UserManager] failed to unmarshal message array: %v", err)
		return
	}

	m.logger.Printf("[UserManager] received batch of %d messages", len(rawMessages))

	for _, rawMsg := range rawMessages {
		m.handleSingleMessage(rawMsg)
	}
}

// handleSingleMessage 处理单条消息
func (m *UserManager) handleSingleMessage(data []byte) {
	// 首先解析消息类型
	var raw UserRawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		m.logger.Printf("[UserManager] failed to unmarshal raw message: %v", err)
		return
	}

	switch raw.EventType {
	case UserEventOrder:
		m.handleOrderMessage(data)
	case UserEventTrade:
		m.handleTradeMessage(data)
	default:
		m.logger.Printf("[UserManager] unknown event type: %s", raw.EventType)
	}
}

// handleOrderMessage 处理订单消息
func (m *UserManager) handleOrderMessage(data []byte) {
	var msg OrderMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		m.logger.Printf("[UserManager] failed to unmarshal order message: %v", err)
		return
	}

	m.logger.Printf("[UserManager] order event: type=%s, id=%s, market=%s, price=%s, placed=%s, matched=%s, side=%s",
		msg.Type, msg.ID, msg.Market, msg.Price, msg.OriginalSize, msg.SizeMatched, msg.Side)

	// 解析时间戳
	var ts int64
	if msg.Timestamp != "" {
		ts, _ = strconv.ParseInt(msg.Timestamp, 10, 64)
	}

	// 发送到通道
	m.sendOrderUpdate(&msg)

	// 发送到统一更新通道
	m.sendUpdate(&UserChannelUpdate{
		EventType: UserEventOrder,
		Order:     &msg,
		Timestamp: ts,
	})

	// 调用回调
	m.mu.RLock()
	callback := m.onOrderCallback
	m.mu.RUnlock()
	if callback != nil {
		callback(&msg)
	}
}

// handleTradeMessage 处理成交消息
func (m *UserManager) handleTradeMessage(data []byte) {
	var msg TradeMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		m.logger.Printf("[UserManager] failed to unmarshal trade message: %v", err)
		return
	}

	m.logger.Printf("[UserManager] trade event: status=%s, id=%s, market=%s, price=%s, size=%s, side=%s",
		msg.Status, msg.ID, msg.Market, msg.Price, msg.Size, msg.Side)

	// 解析时间戳
	var ts int64
	if msg.Timestamp != "" {
		ts, _ = strconv.ParseInt(msg.Timestamp, 10, 64)
	}

	// 发送到通道
	m.sendTradeUpdate(&msg)

	// 发送到统一更新通道
	m.sendUpdate(&UserChannelUpdate{
		EventType: UserEventTrade,
		Trade:     &msg,
		Timestamp: ts,
	})

	// 调用回调
	m.mu.RLock()
	callback := m.onTradeCallback
	m.mu.RUnlock()
	if callback != nil {
		callback(&msg)
	}
}

// sendOrderUpdate 发送订单更新
func (m *UserManager) sendOrderUpdate(msg *OrderMessage) {
	select {
	case m.orderChan <- msg:
	default:
		// channel满了，丢弃旧消息
		select {
		case <-m.orderChan:
		default:
		}
		select {
		case m.orderChan <- msg:
		default:
		}
	}
}

// sendTradeUpdate 发送成交更新
func (m *UserManager) sendTradeUpdate(msg *TradeMessage) {
	select {
	case m.tradeChan <- msg:
	default:
		// channel满了，丢弃旧消息
		select {
		case <-m.tradeChan:
		default:
		}
		select {
		case m.tradeChan <- msg:
		default:
		}
	}
}

// sendUpdate 发送统一更新
func (m *UserManager) sendUpdate(update *UserChannelUpdate) {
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

// OrderUpdates 获取订单更新通道
func (m *UserManager) OrderUpdates() <-chan *OrderMessage {
	return m.orderChan
}

// TradeUpdates 获取成交更新通道
func (m *UserManager) TradeUpdates() <-chan *TradeMessage {
	return m.tradeChan
}

// AllUpdates 获取所有更新通道
func (m *UserManager) AllUpdates() <-chan *UserChannelUpdate {
	return m.updateChan
}

// OnOrder 设置订单回调
func (m *UserManager) OnOrder(callback func(*OrderMessage)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onOrderCallback = callback
}

// OnTrade 设置成交回调
func (m *UserManager) OnTrade(callback func(*TradeMessage)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onTradeCallback = callback
}

// GetConnectionStatus 获取连接状态
func (m *UserManager) GetConnectionStatus() ConnectionState {
	if m.wsClient == nil {
		return StateDisconnected
	}
	return m.wsClient.GetState()
}

// Close 关闭管理器
func (m *UserManager) Close() {
	m.closeOnce.Do(func() {
		close(m.closeChan)

		if m.wsClient != nil {
			m.wsClient.Close()
		}

		close(m.orderChan)
		close(m.tradeChan)
		close(m.updateChan)
	})
}
