package websocket

import "github.com/polymarket/go-sdk/internal/config"

// =============================================================================
// WebSocket 模块共用类型
// User Channel 和 Market Channel 共用的基础类型定义
// =============================================================================

// ChannelType WebSocket 通道类型
type ChannelType string

const (
	// ChannelTypeMarket Market Channel（公开）
	// 订阅格式: {"assets_ids": ["token_id_1", ...], "type": "market"}
	// 无需认证，用于订阅实时订单簿数据
	ChannelTypeMarket ChannelType = "market"

	// ChannelTypeUser User Channel（私有）
	// 订阅格式: {"auth": {...}, "markets": ["condition_id_1", ...], "type": "user"}
	// 需要 API Key 认证，用于订阅订单和成交事件
	ChannelTypeUser ChannelType = "user"
)

// ConnectionState WebSocket 连接状态
type ConnectionState int

const (
	StateDisconnected ConnectionState = iota
	StateConnecting
	StateConnected
	StateSubscribing
	StateActive
	StateReconnecting
	StateClosed
)

func (s ConnectionState) String() string {
	switch s {
	case StateDisconnected:
		return "Disconnected"
	case StateConnecting:
		return "Connecting"
	case StateConnected:
		return "Connected"
	case StateSubscribing:
		return "Subscribing"
	case StateActive:
		return "Active"
	case StateReconnecting:
		return "Reconnecting"
	case StateClosed:
		return "Closed"
	default:
		return "Unknown"
	}
}

// Side 买卖方向（User/Market Channel 共用）
type Side string

const (
	SideBuy  Side = "BUY"
	SideSell Side = "SELL"
)

// ----------------------------------------------------------------------------
// Request Types
// ----------------------------------------------------------------------------

// UserSubscribeRequest User Channel 订阅请求
type UserSubscribeRequest struct {
	Auth    *WSAuthPayload `json:"auth"`
	Markets []string       `json:"markets"` // condition ids
	Type    string         `json:"type"`    // "user"
}

// WSAuthPayload WebSocket 认证载荷
type WSAuthPayload struct {
	APIKey     string `json:"apiKey"`
	Secret     string `json:"secret"`
	Passphrase string `json:"passphrase"`
}

// =============================================================================
// WebSocket 配置
// =============================================================================

// Config WebSocket 模块配置
type Config struct {
	// Market Channel 端点
	// 订阅实时订单簿数据（公开，无需认证）
	WSEndpoint string

	// User Channel 端点
	// 订阅订单和成交事件（私有，需要 API Key 认证）
	UserWSEndpoint string

	// 每个连接最大订阅数量
	MaxTokensPerConn int

	// 重连配置
	ReconnectMinInterval int // 最小重连间隔（毫秒）
	ReconnectMaxInterval int // 最大重连间隔（毫秒）
	ReconnectMaxAttempts int // 最大重连次数，0 表示无限

	// 心跳配置
	PingInterval int // ping 间隔（秒）
	PongTimeout  int // pong 超时（秒）

	// 缓冲区配置
	MessageBufferSize int // 消息缓冲区大小
	UpdateChannelSize int // 更新通知 channel 大小
}

// DefaultConfig 默认配置
func DefaultConfig() *Config {
	return &Config{
		WSEndpoint:           config.WSEndpoint,
		UserWSEndpoint:       config.UserWSEndpoint,
		MaxTokensPerConn:     50,
		ReconnectMinInterval: 1000,
		ReconnectMaxInterval: 30000,
		ReconnectMaxAttempts: 0,
		PingInterval:         30,
		PongTimeout:          10,
		MessageBufferSize:    1000,
		UpdateChannelSize:    1000,
	}
}
