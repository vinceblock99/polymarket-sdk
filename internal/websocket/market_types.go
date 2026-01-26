package websocket

import (
	"github.com/shopspring/decimal"
)

// =============================================================================
// Market Channel 类型定义
// 用于订阅实时订单簿数据（公开，无需认证）
// 订阅时使用 assets_ids（token_id 列表）
// =============================================================================

// MarketClientAPI Market Channel 客户端接口
type MarketClientAPI interface {
	// 生命周期
	Subscribe(tokenIDs []string) error   // 订阅 token 列表（使用 token_id）
	Resubscribe(tokenIDs []string) error // 重新订阅新的 token 列表
	Updates() <-chan OrderBookUpdate
	Close()

	// 状态
	IsInitialized(tokenID string) bool
	IsAllInitialized() bool
	IsHealthy() bool
	GetConnectionStatus() map[string]ConnectionState

	// 报价
	GetBestBid(tokenID string) (*BestPrice, error)
	GetBestAsk(tokenID string) (*BestPrice, error)
	GetBBO(tokenID string) (*BBO, error)
	GetMidPrice(tokenID string) (decimal.Decimal, error)
	GetSpread(tokenID string) (decimal.Decimal, error)

	// 深度
	GetDepth(tokenID string, depth int) ([]OrderSummary, []OrderSummary, error)
	GetAllAsks(tokenID string) ([]OrderSummary, error)
	GetAllBids(tokenID string) ([]OrderSummary, error)

	// 聚合/扫描
	GetTotalBidSize(tokenID string) (decimal.Decimal, error)
	GetTotalAskSize(tokenID string) (decimal.Decimal, error)
	ScanAsksBelow(tokenID string, maxPrice decimal.Decimal) (*ScanResult, error)
	ScanBidsAbove(tokenID string, minPrice decimal.Decimal) (*ScanResult, error)
	SimulateBuyAsks(tokenID string, requiredSize decimal.Decimal) (*FillResult, error)

	// 元数据
	GetOrderBookTimestamp(tokenID string) (int64, error)
	GetOrderBookHash(tokenID string) (string, error)
}

// =============================================================================
// Market Channel 事件类型
// =============================================================================

// EventType Market Channel 消息事件类型
type EventType string

const (
	EventTypeBook           EventType = "book"             // 订单簿完整快照
	EventTypePriceChange    EventType = "price_change"     // 价格变动增量
	EventTypeTickSizeChange EventType = "tick_size_change" // tick size 变更
	EventTypeLastTradePrice EventType = "last_trade_price" // 最后成交价
)

// =============================================================================
// Market Channel 订阅请求
// =============================================================================

// MarketSubscribeRequest Market Channel 订阅请求
// 订阅格式: {"assets_ids": ["token_id_1", "token_id_2"], "type": "market"}
type MarketSubscribeRequest struct {
	AssetsIDs []string `json:"assets_ids"` // token_id 列表
	Type      string   `json:"type"`       // 固定为 "market"
}

// =============================================================================
// Market Channel 消息类型
// =============================================================================

// RawMessage 原始消息（用于判断 event_type）
type RawMessage struct {
	EventType EventType `json:"event_type"`
}

// BookMessage 订单簿完整快照消息
type BookMessage struct {
	EventType EventType         `json:"event_type"`
	AssetID   string            `json:"asset_id"`
	Market    string            `json:"market"`
	Timestamp string            `json:"timestamp"`
	Hash      string            `json:"hash"`
	Bids      []RawOrderSummary `json:"bids"`
	Asks      []RawOrderSummary `json:"asks"`
}

// PriceChange 单个价格档位变动
type PriceChange struct {
	AssetID string `json:"asset_id"`
	Price   string `json:"price"`
	Size    string `json:"size"` // size=0 表示该档位被删除
	Side    Side   `json:"side"`
	Hash    string `json:"hash"`
	BestBid string `json:"best_bid"`
	BestAsk string `json:"best_ask"`
}

// PriceChangeMessage 价格变动消息（包含多个变动）
type PriceChangeMessage struct {
	EventType    EventType     `json:"event_type"`
	Market       string        `json:"market"`
	PriceChanges []PriceChange `json:"price_changes"`
	Timestamp    string        `json:"timestamp"`
}

// TickSizeChangeMessage tick size 变更消息
type TickSizeChangeMessage struct {
	EventType   EventType `json:"event_type"`
	AssetID     string    `json:"asset_id"`
	Market      string    `json:"market"`
	OldTickSize string    `json:"old_tick_size"`
	NewTickSize string    `json:"new_tick_size"`
	Timestamp   string    `json:"timestamp"`
}

// LastTradePriceMessage 最后成交价消息
type LastTradePriceMessage struct {
	EventType  EventType `json:"event_type"`
	AssetID    string    `json:"asset_id"`
	Market     string    `json:"market"`
	Price      string    `json:"price"`
	Side       Side      `json:"side"`
	Size       string    `json:"size"`
	FeeRateBps string    `json:"fee_rate_bps"`
	Timestamp  string    `json:"timestamp"`
}

// =============================================================================
// Market Channel 数据结构
// =============================================================================

// RawOrderSummary 原始订单摘要（JSON 字符串格式）
type RawOrderSummary struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

// OrderSummary 订单摘要（价格档位）
type OrderSummary struct {
	Price decimal.Decimal
	Size  decimal.Decimal
}

// OrderBookUpdate 订单簿更新事件
type OrderBookUpdate struct {
	TokenID   string
	EventType EventType
	Timestamp int64
}

// BestPrice 最优价格
type BestPrice struct {
	Price     decimal.Decimal
	Size      decimal.Decimal
	Timestamp int64
}

// BBO 最优买卖价（Best Bid and Offer）
type BBO struct {
	BestBid *BestPrice
	BestAsk *BestPrice
}

// ScanResult 扫描结果
type ScanResult struct {
	Orders    []OrderSummary
	TotalSize decimal.Decimal
	AvgPrice  decimal.Decimal
}

// FillResult 模拟成交结果
type FillResult struct {
	Orders     []OrderSummary
	FilledSize decimal.Decimal
	TotalCost  decimal.Decimal
	AvgPrice   decimal.Decimal
	IsFullFill bool
	RemainSize decimal.Decimal
}
