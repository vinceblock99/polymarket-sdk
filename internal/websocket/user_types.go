package websocket

// ============================================================================
// 官方文档: https://docs.polymarket.com/developers/CLOB/websocket/user-channel
// ============================================================================

// UserClientAPI User Channel 客户端接口
type UserClientAPI interface {
	// 生命周期
	Subscribe(markets []string) error
	Resubscribe(markets []string) error
	Close()

	// 状态
	GetConnectionStatus() ConnectionState
	IsHealthy() bool

	// 事件通道
	OrderUpdates() <-chan *OrderMessage
	TradeUpdates() <-chan *TradeMessage
	AllUpdates() <-chan *UserChannelUpdate

	// 回调注册
	OnOrder(callback func(*OrderMessage))
	OnTrade(callback func(*TradeMessage))
}

// ----------------------------------------------------------------------------
// User Channel Types
// Event Types & Constants
// ----------------------------------------------------------------------------

// UserEventType User Channel 事件类型
type UserEventType string

const (
	UserEventOrder UserEventType = "order"
	UserEventTrade UserEventType = "trade"
)

// OrderActionType 订单操作类型
type OrderActionType string

const (
	OrderActionPlacement    OrderActionType = "PLACEMENT"    // 订单创建
	OrderActionUpdate       OrderActionType = "UPDATE"       // 订单更新（部分成交）
	OrderActionCancellation OrderActionType = "CANCELLATION" // 订单取消
)

// TradeStatus 成交状态
type TradeStatus string

const (
	TradeStatusMatched   TradeStatus = "MATCHED"   // 已匹配
	TradeStatusMined     TradeStatus = "MINED"     // 已上链（可忽略）
	TradeStatusConfirmed TradeStatus = "CONFIRMED" // 已确认
	TradeStatusRetrying  TradeStatus = "RETRYING"  // 重试中
	TradeStatusFailed    TradeStatus = "FAILED"    // 失败
)

// ----------------------------------------------------------------------------
// Order Message
// ----------------------------------------------------------------------------

// OrderMessage 订单消息
//
// 触发时机:
//   - PLACEMENT: 订单创建
//   - UPDATE: 订单部分成交后更新
//   - CANCELLATION: 订单取消
//
// 使用建议:
//   - Maker 单成交信息从 Order UPDATE 获取（price/size_matched/side 准确）
//   - Taker 单无 Order 消息，从 Trade MATCHED 获取
type OrderMessage struct {
	// 基础字段
	EventType UserEventType   `json:"event_type"` // "order"
	Type      OrderActionType `json:"type"`       // PLACEMENT/UPDATE/CANCELLATION
	ID        string          `json:"id"`         // order id
	Timestamp string          `json:"timestamp"`  // event time

	// 市场信息
	Market  string `json:"market"`   // condition id
	AssetID string `json:"asset_id"` // token id
	Outcome string `json:"outcome"`  // outcome (e.g., "Up", "Down")

	// 订单信息
	Side         Side   `json:"side"`          // BUY/SELL
	Price        string `json:"price"`         // 下单价格（真实价格）
	OriginalSize string `json:"original_size"` // 原始数量
	SizeMatched  string `json:"size_matched"`  // 已成交数量

	// 关联信息
	AssociateTrades []string `json:"associate_trades,omitempty"` // 关联的 trade ids
	Owner           string   `json:"owner,omitempty"`            // api key owner
	OrderOwner      string   `json:"order_owner,omitempty"`      // order owner
}

// ----------------------------------------------------------------------------
// Trade Message
// ----------------------------------------------------------------------------

// TradeMessage 成交消息
//
// 重要警告（已验证）:
//  1. Maker 单的 Price 字段是互补价格（对手方视角），例如下单 0.53 会显示 0.47
//  2. Maker 单的 Size 字段也不准确，不是实际成交数量
//  3. Taker 单的 Price/Size 是真实成交信息
//  4. MINED 状态消息通常可忽略（极少上链失败）
//
// 使用建议:
//   - Maker 单: 必须从 Order UPDATE 获取成交信息（price/size_matched 准确）
//   - Taker 单: 从 Trade MATCHED 获取成交信息
type TradeMessage struct {
	// 基础字段
	EventType UserEventType `json:"event_type"`          // "trade"
	Type      string        `json:"type,omitempty"`      // "TRADE"
	ID        string        `json:"id"`                  // trade id
	Status    TradeStatus   `json:"status"`              // MATCHED/MINED/CONFIRMED/RETRYING/FAILED
	Timestamp string        `json:"timestamp"`           // event time
	MatchTime string        `json:"matchtime,omitempty"` // match time

	// 市场信息
	Market  string `json:"market"`   // condition id
	AssetID string `json:"asset_id"` // token id
	Outcome string `json:"outcome"`  // outcome

	// 成交信息（警告: Maker 单数据不准确！）
	Side  Side   `json:"side"`  // BUY/SELL
	Price string `json:"price"` // 价格（Maker 单是互补价格，不可用！）
	Size  string `json:"size"`  // 数量（Maker 单不准确，不可用！）

	// 订单关联
	TakerOrderID string           `json:"taker_order_id"` // taker order id
	MakerOrders  []MakerOrderInfo `json:"maker_orders"`   // maker order details

	// Owner 信息
	Owner      string `json:"owner,omitempty"`       // api key of event owner
	TradeOwner string `json:"trade_owner,omitempty"` // api key of trade owner
	LastUpdate string `json:"last_update,omitempty"` // last update time
}

// MakerOrderInfo Maker 订单信息（Trade 消息中的嵌套结构）
type MakerOrderInfo struct {
	OrderID       string `json:"order_id"`       // maker order id
	Price         string `json:"price"`          // 真实成交价格
	MatchedAmount string `json:"matched_amount"` // 成交数量
	AssetID       string `json:"asset_id"`       // token id
	Outcome       string `json:"outcome"`        // outcome
	Owner         string `json:"owner"`          // owner of maker order
}

// ----------------------------------------------------------------------------
// Internal Types
// ----------------------------------------------------------------------------

// UserChannelUpdate User Channel 更新事件（内部使用）
type UserChannelUpdate struct {
	EventType UserEventType
	Order     *OrderMessage
	Trade     *TradeMessage
	Timestamp int64
}

// UserRawMessage 用于判断消息类型（内部使用）
type UserRawMessage struct {
	EventType UserEventType `json:"event_type"`
}
