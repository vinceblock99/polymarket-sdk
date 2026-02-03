package websocket

import (
	"context"
	"encoding/json"
	"math/rand"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/polymarket/go-sdk/pkg/logger"
)

// WSClient WebSocket客户端（单连接）
type WSClient struct {
	mu sync.RWMutex

	id          string      // 客户端唯一标识
	endpoint    string      // WebSocket端点
	channelType ChannelType // 通道类型
	tokenIDs    []string    // 订阅的token列表 (Market Channel)
	markets     []string    // 订阅的市场列表 (User Channel)
	config      *Config

	// User Channel 认证
	authPayload *WSAuthPayload

	conn  *websocket.Conn
	state ConnectionState

	// 消息处理回调
	onMessage func([]byte)
	// 状态变更回调
	onStateChange func(ConnectionState)

	// 控制通道
	ctx       context.Context
	cancel    context.CancelFunc
	writeChan chan []byte
	closeChan chan struct{}
	closeOnce sync.Once

	// goroutine 生命周期控制
	loopCtx    context.Context
	loopCancel context.CancelFunc
	loopWg     sync.WaitGroup

	// 重连控制
	reconnectAttempts int32
	reconnecting      int32 // 原子标记，防止多次触发重连

	// 心跳控制
	lastPong time.Time
}

// NewWSClient 创建新的 Market Channel WebSocket客户端
func NewWSClient(id string, endpoint string, tokenIDs []string, config *Config) *WSClient {
	ctx, cancel := context.WithCancel(context.Background())

	return &WSClient{
		id:          id,
		endpoint:    endpoint,
		channelType: ChannelTypeMarket,
		tokenIDs:    tokenIDs,
		config:      config,
		state:       StateDisconnected,
		ctx:         ctx,
		cancel:      cancel,
		writeChan:   make(chan []byte, config.MessageBufferSize),
		closeChan:   make(chan struct{}),
		lastPong:    time.Now(),
	}
}

// NewWSClientForUser 创建新的 User Channel WebSocket客户端
func NewWSClientForUser(id string, endpoint string, markets []string, config *Config, auth *WSAuthPayload) *WSClient {
	ctx, cancel := context.WithCancel(context.Background())

	return &WSClient{
		id:          id,
		endpoint:    endpoint,
		channelType: ChannelTypeUser,
		markets:     markets,
		authPayload: auth,
		config:      config,
		state:       StateDisconnected,
		ctx:         ctx,
		cancel:      cancel,
		writeChan:   make(chan []byte, config.MessageBufferSize),
		closeChan:   make(chan struct{}),
		lastPong:    time.Now(),
	}
}

// SetMessageHandler 设置消息处理回调
func (c *WSClient) SetMessageHandler(handler func([]byte)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onMessage = handler
}

// SetStateChangeHandler 设置状态变更回调
func (c *WSClient) SetStateChangeHandler(handler func(ConnectionState)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onStateChange = handler
}

// GetState 获取当前连接状态
func (c *WSClient) GetState() ConnectionState {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state
}

// setState 设置连接状态（内部调用）
func (c *WSClient) setState(state ConnectionState) {
	c.mu.Lock()
	oldState := c.state
	c.state = state
	handler := c.onStateChange
	c.mu.Unlock()

	if oldState != state && handler != nil {
		handler(state)
	}
}

// Connect 建立连接
func (c *WSClient) Connect() error {
	// 先停止旧的 goroutine
	c.stopLoops()

	c.setState(StateConnecting)

	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}

	conn, _, err := dialer.DialContext(c.ctx, c.endpoint, nil)
	if err != nil {
		c.setState(StateDisconnected)
		return err
	}

	// 创建新的 loop context
	c.mu.Lock()
	c.conn = conn
	c.lastPong = time.Now()
	c.loopCtx, c.loopCancel = context.WithCancel(c.ctx)
	c.mu.Unlock()

	c.setState(StateConnected)

	// 设置pong处理
	conn.SetPongHandler(func(appData string) error {
		c.mu.Lock()
		c.lastPong = time.Now()
		c.mu.Unlock()
		return nil
	})

	// 启动goroutines
	c.loopWg.Add(3)
	go c.readLoop()
	go c.writeLoop()
	go c.heartbeatLoop()

	// 发送订阅请求
	if err := c.subscribe(); err != nil {
		c.stopLoops()
		c.closeConnection()
		return err
	}

	return nil
}

// stopLoops 停止所有循环 goroutine
func (c *WSClient) stopLoops() {
	c.mu.Lock()
	if c.loopCancel != nil {
		c.loopCancel()
	}
	c.mu.Unlock()

	// 等待所有 goroutine 退出
	c.loopWg.Wait()
}

// subscribe 发送订阅请求
// 根据官方文档订阅格式：
// - User Channel: {"auth": {...}, "markets": ["condition_id_1", ...], "type": "user"}
// - Market Channel: {"assets_ids": ["token_id_1", ...], "type": "market"}
func (c *WSClient) subscribe() error {
	c.setState(StateSubscribing)

	var data []byte
	var err error

	if c.channelType == ChannelTypeUser {
		// User Channel: 订阅 markets (condition_id)，需要 API Key 认证
		req := UserSubscribeRequest{
			Auth:    c.authPayload,
			Markets: c.markets,
			Type:    string(ChannelTypeUser),
		}
		data, err = json.Marshal(req)
	} else {
		// Market Channel: 订阅 assets_ids (token_id)，无需认证
		req := MarketSubscribeRequest{
			AssetsIDs: c.tokenIDs,
			Type:      string(ChannelTypeMarket),
		}
		data, err = json.Marshal(req)
	}

	if err != nil {
		return err
	}

	c.mu.RLock()
	loopCtx := c.loopCtx
	c.mu.RUnlock()

	select {
	case c.writeChan <- data:
		c.setState(StateActive)
		atomic.StoreInt32(&c.reconnectAttempts, 0)
		atomic.StoreInt32(&c.reconnecting, 0)
		return nil
	case <-c.ctx.Done():
		return c.ctx.Err()
	case <-loopCtx.Done():
		return loopCtx.Err()
	case <-time.After(5 * time.Second):
		return context.DeadlineExceeded
	}
}

// readLoop 读取消息循环
func (c *WSClient) readLoop() {
	defer c.loopWg.Done()
	defer c.triggerReconnect()

	c.mu.RLock()
	loopCtx := c.loopCtx
	c.mu.RUnlock()

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.closeChan:
			return
		case <-loopCtx.Done():
			return
		default:
		}

		c.mu.RLock()
		conn := c.conn
		c.mu.RUnlock()

		if conn == nil {
			return
		}

		// 不设置读取超时，依靠 heartbeatLoop 检测死连接
		// 如果设置读取超时，当市场空闲（无交易）时会导致不必要的重连
		conn.SetReadDeadline(time.Time{})

		_, message, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				logger.WS("[WSClient] read error", "client", c.id, "error", err)
			}
			return
		}

		c.mu.RLock()
		handler := c.onMessage
		c.mu.RUnlock()

		if handler != nil {
			handler(message)
		}
	}
}

// writeLoop 写入消息循环
func (c *WSClient) writeLoop() {
	defer c.loopWg.Done()

	c.mu.RLock()
	loopCtx := c.loopCtx
	c.mu.RUnlock()

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.closeChan:
			return
		case <-loopCtx.Done():
			return
		case data := <-c.writeChan:
			c.mu.RLock()
			conn := c.conn
			c.mu.RUnlock()

			if conn == nil {
				continue
			}

			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
				logger.WS("[WSClient] write error", "client", c.id, "error", err)
				return
			}
		}
	}
}

// heartbeatLoop 心跳循环
func (c *WSClient) heartbeatLoop() {
	defer c.loopWg.Done()

	ticker := time.NewTicker(time.Duration(c.config.PingInterval) * time.Second)
	defer ticker.Stop()

	c.mu.RLock()
	loopCtx := c.loopCtx
	c.mu.RUnlock()

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.closeChan:
			return
		case <-loopCtx.Done():
			return
		case <-ticker.C:
			c.mu.RLock()
			conn := c.conn
			lastPong := c.lastPong
			c.mu.RUnlock()

			if conn == nil {
				return
			}

			// 检查pong超时
			if time.Since(lastPong) > time.Duration(c.config.PingInterval+c.config.PongTimeout)*time.Second {
				logger.WS("[WSClient] pong timeout, reconnecting...", "client", c.id)
				return
			}

			// 发送ping
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				logger.WS("[WSClient] ping error", "client", c.id, "error", err)
				return
			}
		}
	}
}

// triggerReconnect 触发重连（确保只触发一次）
func (c *WSClient) triggerReconnect() {
	// 检查是否已关闭
	select {
	case <-c.closeChan:
		return
	case <-c.ctx.Done():
		return
	default:
	}

	c.mu.RLock()
	currentState := c.state
	c.mu.RUnlock()

	if currentState == StateClosed {
		return
	}

	// 使用 CAS 确保只有一个 goroutine 触发重连
	if !atomic.CompareAndSwapInt32(&c.reconnecting, 0, 1) {
		return
	}

	// 取消 loopCtx，通知所有 loop goroutine 退出
	c.mu.Lock()
	if c.loopCancel != nil {
		c.loopCancel()
	}
	c.mu.Unlock()

	c.closeConnection()
	c.setState(StateReconnecting)

	// 启动重连（在新 goroutine 中，因为当前 goroutine 要退出）
	go c.reconnect()
}

// closeConnection 关闭当前连接（不触发重连）
func (c *WSClient) closeConnection() {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.mu.Unlock()

	if conn != nil {
		conn.Close()
	}
}

// reconnect 重连逻辑
func (c *WSClient) reconnect() {
	// 等待旧的 goroutine 退出
	c.loopWg.Wait()

	// 清空 writeChan 中的旧消息
	c.drainWriteChan()

	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.closeChan:
			return
		default:
		}

		attempts := atomic.AddInt32(&c.reconnectAttempts, 1)

		// 检查最大重连次数
		if c.config.ReconnectMaxAttempts > 0 && int(attempts) > c.config.ReconnectMaxAttempts {
			logger.WS("[WSClient] max reconnect attempts reached", "client", c.id)
			c.setState(StateDisconnected)
			atomic.StoreInt32(&c.reconnecting, 0)
			return
		}

		// 计算退避时间（指数退避 + 抖动）
		backoff := c.calculateBackoff(int(attempts))
		logger.WS("[WSClient] reconnecting", "client", c.id, "backoff", backoff, "attempt", attempts)

		select {
		case <-time.After(backoff):
		case <-c.ctx.Done():
			return
		case <-c.closeChan:
			return
		}

		// 尝试重连
		if err := c.Connect(); err != nil {
			logger.WS("[WSClient] reconnect failed", "client", c.id, "error", err)
			continue
		}

		logger.WS("[WSClient] reconnected successfully", "client", c.id)
		return
	}
}

// drainWriteChan 清空写入通道中的旧消息
func (c *WSClient) drainWriteChan() {
	for {
		select {
		case <-c.writeChan:
		default:
			return
		}
	}
}

// calculateBackoff 计算退避时间
func (c *WSClient) calculateBackoff(attempts int) time.Duration {
	minInterval := time.Duration(c.config.ReconnectMinInterval) * time.Millisecond
	maxInterval := time.Duration(c.config.ReconnectMaxInterval) * time.Millisecond

	// 指数退避
	backoff := minInterval * time.Duration(1<<uint(attempts-1))
	if backoff > maxInterval {
		backoff = maxInterval
	}

	// 添加抖动（±20%）
	jitter := time.Duration(rand.Float64()*0.4-0.2) * backoff
	backoff += jitter

	if backoff < minInterval {
		backoff = minInterval
	}

	return backoff
}

// Close 关闭客户端
func (c *WSClient) Close() {
	c.closeOnce.Do(func() {
		// 1. 先取消 context 和关闭 channel，通知 goroutine 退出
		c.cancel()
		close(c.closeChan)

		// 2. 先关闭 WebSocket 连接，使 readLoop 的 ReadMessage 立即返回
		// 注意：必须在 stopLoops 之前关闭连接，否则 readLoop 会阻塞在 ReadMessage 上
		// 导致 stopLoops 的 Wait() 无限等待（因为 ReadMessage 没有设置超时）
		c.closeConnection()

		// 3. 等待所有 goroutine 退出
		c.stopLoops()

		// 4. 最后设置状态为 Closed
		c.setState(StateClosed)
	})
}

// ID 获取客户端ID
func (c *WSClient) ID() string {
	return c.id
}

// TokenIDs 获取订阅的token列表 (Market Channel)
func (c *WSClient) TokenIDs() []string {
	return c.tokenIDs
}

// Markets 获取订阅的市场列表 (User Channel)
func (c *WSClient) Markets() []string {
	return c.markets
}

// ChannelType 获取通道类型
func (c *WSClient) GetChannelType() ChannelType {
	return c.channelType
}
