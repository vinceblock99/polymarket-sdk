package websocket

import (
	"encoding/json"
	"strconv"
	"sync"

	"github.com/polymarket/go-sdk/pkg/logger"
)

// ============================================================================
// userManager - User Channel 管理器（内部使用）
// ============================================================================

// userManager User Channel 管理器（仅供 UserClient 使用）
type userManager struct {
	mu sync.RWMutex

	config      *Config
	authPayload *WSAuthPayload
	wsClient    *WSClient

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

// ============================================================================
// 构造函数
// ============================================================================

// newUserManager 创建新的 User Channel 管理器（仅供 UserClient 使用）
func newUserManager(config *Config, authPayload *WSAuthPayload) *userManager {
	if config == nil {
		config = DefaultConfig()
	}

	return &userManager{
		config:      config,
		authPayload: authPayload,
		orderChan:   make(chan *OrderMessage, config.UpdateChannelSize),
		tradeChan:   make(chan *TradeMessage, config.UpdateChannelSize),
		updateChan:  make(chan *UserChannelUpdate, config.UpdateChannelSize),
		closeChan:   make(chan struct{}),
	}
}

// ============================================================================
// 生命周期方法
// ============================================================================

// Subscribe 订阅市场列表
func (m *userManager) Subscribe(markets []string) error {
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
		logger.WS("[UserManager] connection state changed", "state", state.String())
	})

	// 建立连接
	return m.wsClient.Connect()
}

// Resubscribe 重新订阅新的市场列表
// 内部会关闭旧连接并建立新连接
func (m *userManager) Resubscribe(markets []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 关闭旧连接
	if m.wsClient != nil {
		m.wsClient.Close()
		m.wsClient = nil
	}

	// 更新市场列表
	m.markets = markets

	// 创建新的 WebSocket 客户端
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
		logger.WS("[UserManager] connection state changed", "state", state.String())
	})

	// 建立连接
	return m.wsClient.Connect()
}

// Close 关闭管理器
func (m *userManager) Close() {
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

// ============================================================================
// 状态查询方法
// ============================================================================

// GetConnectionStatus 获取连接状态
func (m *userManager) GetConnectionStatus() ConnectionState {
	if m.wsClient == nil {
		return StateDisconnected
	}
	return m.wsClient.GetState()
}

// ============================================================================
// 事件通道方法
// ============================================================================

// OrderUpdates 获取订单更新通道
func (m *userManager) OrderUpdates() <-chan *OrderMessage {
	return m.orderChan
}

// TradeUpdates 获取成交更新通道
func (m *userManager) TradeUpdates() <-chan *TradeMessage {
	return m.tradeChan
}

// AllUpdates 获取所有更新通道
func (m *userManager) AllUpdates() <-chan *UserChannelUpdate {
	return m.updateChan
}

// ============================================================================
// 回调注册方法
// ============================================================================

// OnOrder 设置订单回调
func (m *userManager) OnOrder(callback func(*OrderMessage)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onOrderCallback = callback
}

// OnTrade 设置成交回调
func (m *userManager) OnTrade(callback func(*TradeMessage)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onTradeCallback = callback
}

// ============================================================================
// 内部消息处理方法
// ============================================================================

// handleMessage 处理 WebSocket 消息
func (m *userManager) handleMessage(data []byte) {
	// 检查是否是数组格式
	if len(data) > 0 && data[0] == '[' {
		m.handleMessageArray(data)
		return
	}

	// 单个对象格式
	m.handleSingleMessage(data)
}

// handleMessageArray 处理消息数组
func (m *userManager) handleMessageArray(data []byte) {
	var rawMessages []json.RawMessage
	if err := json.Unmarshal(data, &rawMessages); err != nil {
		logger.WS("[UserManager] failed to unmarshal message array", "error", err)
		return
	}

	logger.WS("[UserManager] received batch", "count", len(rawMessages))

	for _, rawMsg := range rawMessages {
		m.handleSingleMessage(rawMsg)
	}
}

// handleSingleMessage 处理单条消息
func (m *userManager) handleSingleMessage(data []byte) {
	// 首先解析消息类型
	var raw UserRawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		logger.WS("[UserManager] failed to unmarshal raw message", "error", err)
		return
	}

	switch raw.EventType {
	case UserEventOrder:
		m.handleOrderMessage(data)
	case UserEventTrade:
		m.handleTradeMessage(data)
	default:
		logger.WS("[UserManager] unknown event type", "eventType", raw.EventType)
	}
}

// handleOrderMessage 处理订单消息
func (m *userManager) handleOrderMessage(data []byte) {
	var msg OrderMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		logger.WS("[UserManager] failed to unmarshal order message", "error", err)
		return
	}

	logger.WS("[UserManager] order event",
		"type", msg.Type,
		"id", msg.ID,
		"market", msg.Market,
		"price", msg.Price,
		"placed", msg.OriginalSize,
		"matched", msg.SizeMatched,
		"side", msg.Side,
	)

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
func (m *userManager) handleTradeMessage(data []byte) {
	var msg TradeMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		logger.WS("[UserManager] failed to unmarshal trade message", "error", err)
		return
	}

	logger.WS("[UserManager] trade event",
		"status", msg.Status,
		"id", msg.ID,
		"market", msg.Market,
		"price", msg.Price,
		"size", msg.Size,
		"side", msg.Side,
	)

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

// ============================================================================
// 内部发送方法
// ============================================================================

// sendOrderUpdate 发送订单更新
func (m *userManager) sendOrderUpdate(msg *OrderMessage) {
	select {
	case <-m.closeChan:
		return // 已关闭，不再发送
	default:
	}

	select {
	case m.orderChan <- msg:
	case <-m.closeChan:
		return
	default:
		// channel满了，丢弃旧消息
		select {
		case <-m.orderChan:
		default:
		}
		select {
		case m.orderChan <- msg:
		case <-m.closeChan:
		default:
		}
	}
}

// sendTradeUpdate 发送成交更新
func (m *userManager) sendTradeUpdate(msg *TradeMessage) {
	select {
	case <-m.closeChan:
		return
	default:
	}

	select {
	case m.tradeChan <- msg:
	case <-m.closeChan:
		return
	default:
		// channel满了，丢弃旧消息
		select {
		case <-m.tradeChan:
		default:
		}
		select {
		case m.tradeChan <- msg:
		case <-m.closeChan:
		default:
		}
	}
}

// sendUpdate 发送统一更新
func (m *userManager) sendUpdate(update *UserChannelUpdate) {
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
