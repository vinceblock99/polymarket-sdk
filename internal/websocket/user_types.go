package websocket

// UserEventType User Channel 事件类型
type UserEventType string

const (
	UserEventOrder UserEventType = "order"
	UserEventTrade UserEventType = "trade"
)

// OrderActionType 订单操作类型
type OrderActionType string

const (
	OrderActionPlacement    OrderActionType = "PLACEMENT"
	OrderActionUpdate       OrderActionType = "UPDATE"
	OrderActionCancellation OrderActionType = "CANCELLATION"
)

// TradeStatus 成交状态
type TradeStatus string

const (
	TradeStatusMatched   TradeStatus = "MATCHED"
	TradeStatusMined     TradeStatus = "MINED"
	TradeStatusConfirmed TradeStatus = "CONFIRMED"
	TradeStatusRetrying  TradeStatus = "RETRYING"
	TradeStatusFailed    TradeStatus = "FAILED"
)

// UserSubscribeRequest User Channel 订阅请求
type UserSubscribeRequest struct {
	Auth    *WSAuthPayload `json:"auth"`
	Markets []string       `json:"markets"`
	Type    string         `json:"type"`
}

// WSAuthPayload WebSocket 认证载荷
type WSAuthPayload struct {
	APIKey     string `json:"apiKey"`
	Secret     string `json:"secret"`
	Passphrase string `json:"passphrase"`
}

// OrderMessage 订单消息（User Channel）
type OrderMessage struct {
	EventType       UserEventType   `json:"event_type"`
	Type            OrderActionType `json:"type"`
	ID              string          `json:"id"`
	Market          string          `json:"market"`
	AssetID         string          `json:"asset_id"`
	Outcome         string          `json:"outcome"`
	Price           string          `json:"price"`
	SizeMatched     string          `json:"size_matched"`
	OriginalSize    string          `json:"original_size"`
	Timestamp       string          `json:"timestamp"`
	AssociateTrades []string        `json:"associate_trades,omitempty"`
	Owner           string          `json:"owner,omitempty"`
}

// TradeMessage 成交消息（User Channel）
type TradeMessage struct {
	EventType    UserEventType    `json:"event_type"`
	ID           string           `json:"id"`
	Status       TradeStatus      `json:"status"`
	TakerOrderID string           `json:"taker_order_id"`
	MakerOrders  []MakerOrderInfo `json:"maker_orders"`
	Market       string           `json:"market"`
	AssetID      string           `json:"asset_id"`
	Outcome      string           `json:"outcome"`
	Price        string           `json:"price"`
	Size         string           `json:"size"`
	Side         Side             `json:"side"`
	Timestamp    string           `json:"timestamp"`
	LastUpdate   string           `json:"last_update,omitempty"`
	Owner        string           `json:"owner,omitempty"`
	Trader       string           `json:"trader,omitempty"`
}

// MakerOrderInfo Maker 订单信息
type MakerOrderInfo struct {
	OrderID       string `json:"order_id"`
	MatchedAmount string `json:"matched_amount"`
}

// UserChannelUpdate User Channel 更新事件
type UserChannelUpdate struct {
	EventType UserEventType
	Order     *OrderMessage
	Trade     *TradeMessage
	Timestamp int64
}

// UserRawMessage 用于判断 User Channel 消息类型
type UserRawMessage struct {
	EventType UserEventType `json:"event_type"`
}
