package websocket

import (
	"errors"
	"sync"

	"github.com/polymarket/go-sdk/internal/auth"
)

// UserClient User Channel 客户端实现
type UserClient struct {
	mu sync.RWMutex

	config      *Config
	authPayload *WSAuthPayload
	manager     *UserManager

	started   bool
	closeChan chan struct{}
	closeOnce sync.Once
}

// 确保实现接口
var _ UserClientAPI = (*UserClient)(nil)

// NewUserClient 创建 User Channel 客户端
func NewUserClient(config *Config, creds *auth.Credentials) (*UserClient, error) {
	if creds == nil {
		return nil, errors.New("credentials required for user channel")
	}

	if config == nil {
		config = DefaultConfig()
	}

	authPayload := &WSAuthPayload{
		APIKey:     creds.APIKey,
		Secret:     creds.Secret,
		Passphrase: creds.Passphrase,
	}

	return &UserClient{
		config:      config,
		authPayload: authPayload,
		closeChan:   make(chan struct{}),
	}, nil
}

// Subscribe 订阅市场列表
// 使用方式：Subscribe([]string{"market_conditionID_1", "market_conditionID_2"})
func (c *UserClient) Subscribe(markets []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.started {
		return ErrAlreadyStarted
	}

	if len(markets) == 0 {
		return errors.New("markets cannot be empty")
	}

	c.manager = NewUserManager(c.config, c.authPayload)
	if err := c.manager.Subscribe(markets); err != nil {
		c.manager = nil
		return err
	}

	c.started = true
	return nil
}

// Resubscribe 重新订阅新的市场列表
// 可用于切换到新市场而无需重建客户端
func (c *UserClient) Resubscribe(markets []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.started || c.manager == nil {
		return errors.New("client not started, call Subscribe first")
	}

	if len(markets) == 0 {
		return errors.New("markets cannot be empty")
	}

	return c.manager.Resubscribe(markets)
}

// Close 关闭客户端
func (c *UserClient) Close() {
	c.closeOnce.Do(func() {
		close(c.closeChan)

		c.mu.Lock()
		if c.manager != nil {
			c.manager.Close()
			c.manager = nil
		}
		c.started = false
		c.mu.Unlock()
	})
}

// GetConnectionStatus 获取连接状态
func (c *UserClient) GetConnectionStatus() ConnectionState {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.manager == nil {
		return StateDisconnected
	}
	return c.manager.GetConnectionStatus()
}

// IsHealthy 检查客户端是否健康
// 健康条件：已启动且连接处于 Active 状态
func (c *UserClient) IsHealthy() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if !c.started || c.manager == nil {
		return false
	}
	return c.manager.GetConnectionStatus() == StateActive
}

// OrderUpdates 获取订单更新通道
func (c *UserClient) OrderUpdates() <-chan *OrderMessage {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.manager == nil {
		return nil
	}
	return c.manager.OrderUpdates()
}

// TradeUpdates 获取成交更新通道
func (c *UserClient) TradeUpdates() <-chan *TradeMessage {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.manager == nil {
		return nil
	}
	return c.manager.TradeUpdates()
}

// AllUpdates 获取所有更新通道
func (c *UserClient) AllUpdates() <-chan *UserChannelUpdate {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.manager == nil {
		return nil
	}
	return c.manager.AllUpdates()
}

// OnOrder 设置订单回调
func (c *UserClient) OnOrder(callback func(*OrderMessage)) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.manager != nil {
		c.manager.OnOrder(callback)
	}
}

// OnTrade 设置成交回调
func (c *UserClient) OnTrade(callback func(*TradeMessage)) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.manager != nil {
		c.manager.OnTrade(callback)
	}
}
