package tracker

import (
	"time"

	"github.com/shopspring/decimal"
)

// Fill 统一的成交记录
// 无论是 Maker 还是 Taker 成交，都转换为此结构
type Fill struct {
	// ID 唯一标识，Maker 使用 orderID，Taker 使用 tradeID
	ID string

	// OrderID 关联的订单 ID
	OrderID string

	// TradeID 关联的交易 ID (Taker 成交时有值)
	TradeID string

	// Outcome 成交标的: "UP" 或 "DOWN"
	Outcome string

	// Side 成交方向: "BUY" 或 "SELL"
	Side string

	// Price 成交价格 (准确值)
	Price decimal.Decimal

	// Size 成交数量 (本次成交的增量，不是累计值)
	// 使用 decimal.Decimal 保留完整精度，避免截断导致的仓位统计错误
	Size decimal.Decimal

	// IsMaker 是否为 Maker 成交
	IsMaker bool

	// Timestamp 成交时间
	Timestamp time.Time
}

// WatcherConfig Watcher 配置
type WatcherConfig struct {
	// MaxReconnectRetries 最大重连次数，默认 5
	MaxReconnectRetries int

	// ReconnectInterval 重连基础间隔，使用指数退避
	ReconnectInterval time.Duration
}

// DefaultWatcherConfig 返回默认配置
func DefaultWatcherConfig() *WatcherConfig {
	return &WatcherConfig{
		MaxReconnectRetries: 5,
		ReconnectInterval:   5 * time.Second,
	}
}

// FillCallback 成交回调函数类型
type FillCallback func(fill Fill)

// DisconnectCallback 断连回调函数类型
type DisconnectCallback func()

// OrderEventCallback 订单事件回调函数类型 (用于 OrderManager)
type OrderEventCallback func(orderID string, eventType string, originalSize, sizeMatched int64)

// MinedCallback 交易上链回调函数类型 (用于 Position Tracker 更新 mined 仓位)
// outcome: "UP" 或 "DOWN"
// side: "BUY" 或 "SELL"
// size: 成交数量 (使用 decimal.Decimal 保留完整精度)
type MinedCallback func(outcome string, side string, size decimal.Decimal)
