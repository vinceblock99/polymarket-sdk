package trading

import (
	"strings"

	"github.com/shopspring/decimal"
)

// =============================================================================
// 基础枚举类型
// =============================================================================

// OrderType 订单类型
type OrderType string

const (
	// OrderTypeGTC Good Till Cancelled - 持续有效直到成交或取消
	OrderTypeGTC OrderType = "GTC"
	// OrderTypeGTD Good Till Date - 有效至指定时间
	OrderTypeGTD OrderType = "GTD"
	// OrderTypeFOK Fill Or Kill - 必须完全成交否则取消
	OrderTypeFOK OrderType = "FOK"
	// OrderTypeFAK Fill And Kill - 立即成交可成交部分，余额取消
	OrderTypeFAK OrderType = "FAK"
)

// OrderSide 订单方向
type OrderSide string

const (
	// OrderSideBuy 买入
	OrderSideBuy OrderSide = "BUY"
	// OrderSideSell 卖出
	OrderSideSell OrderSide = "SELL"
)

// ToInt 转换为整数（BUY=0, SELL=1）
func (s OrderSide) ToInt() int {
	if s == OrderSideBuy {
		return 0
	}
	return 1
}

// OrderStatus 订单状态
type OrderStatus string

const (
	// OrderStatusMatched order placed and matched with an existing resting order
	OrderStatusMatched OrderStatus = "MATCHED"
	// OrderStatusLive order placed and resting on the book
	OrderStatusLive OrderStatus = "LIVE"
	// OrderStatusDelayed order marketable, but subject to matching delay
	OrderStatusDelayed OrderStatus = "DELAYED"
	// OrderStatusUnmatched order marketable, but failure delaying, placement successful
	OrderStatusUnmatched OrderStatus = "UNMATCHED"
	// OrderStatusCanceled 已取消
	OrderStatusCanceled OrderStatus = "CANCELED"
)

// =============================================================================
// 下单相关
// =============================================================================

// InsertStatus 下单响应状态（订单插入结果）
type InsertStatus string

const (
	// InsertStatusMatched order placed and matched with an existing resting order
	InsertStatusMatched InsertStatus = "matched"
	// InsertStatusLive order placed and resting on the book
	InsertStatusLive InsertStatus = "live"
	// InsertStatusDelayed order marketable, but subject to matching delay
	InsertStatusDelayed InsertStatus = "delayed"
	// InsertStatusUnmatched order marketable, but failure delaying, placement successful
	InsertStatusUnmatched InsertStatus = "unmatched"
)

// CreateOrderRequest 创建订单请求（用户层）
type CreateOrderRequest struct {
	TokenID    string          `json:"tokenID"`
	Side       OrderSide       `json:"side"`
	Price      decimal.Decimal `json:"price"`
	Size       decimal.Decimal `json:"size"`
	Type       OrderType       `json:"type,omitempty"`
	ExpiresAt  int64           `json:"expiration,omitempty"` // GTD 订单的过期时间戳
	FeeRateBps int             `json:"feeRateBps,omitempty"`
	Nonce      string          `json:"nonce,omitempty"`
	Taker      string          `json:"taker,omitempty"`
	Funder     string          `json:"funder,omitempty"`

	// PostOnly 为 true 时订单仅作为 Maker 挂单，不会立即成交
	// 仅支持 GTC/GTD 类型，不可与 FOK/FAK 一起使用
	// 适用于 Maker 阶梯做市策略，确保赚取 Maker 返佣并避免 Taker 费用
	PostOnly bool `json:"-"`

	// NegRisk 标识（内部使用）
	IsNegRisk bool `json:"-"`
	// TickSize 用于价格/数量舍入（内部使用）
	TickSize decimal.Decimal `json:"-"`
}

// SignedOrder 已签名订单（提交到 CLOB API）
type SignedOrder struct {
	Salt          NumericString `json:"salt"`
	Maker         string        `json:"maker"`
	Signer        string        `json:"signer"`
	Taker         string        `json:"taker"`
	TokenId       string        `json:"tokenId"`
	MakerAmount   string        `json:"makerAmount"`
	TakerAmount   string        `json:"takerAmount"`
	Expiration    string        `json:"expiration"`
	Nonce         string        `json:"nonce"`
	FeeRateBps    string        `json:"feeRateBps"`
	Side          string        `json:"side"` // "BUY" or "SELL"
	SignatureType int           `json:"signatureType"`
	Signature     string        `json:"signature"`
}

// PostOrderRequest 提交订单请求（API 层）
type PostOrderRequest struct {
	Order     *SignedOrder `json:"order"`
	Owner     string       `json:"owner"`
	OrderType OrderType    `json:"orderType"`
	// PostOnly 为 true 时订单仅作为 Maker 挂单，不会立即成交；若价格会跨越价差则订单被拒绝
	// 仅支持 GTC/GTD 类型，不可与 FOK/FAK 一起使用
	// 适用于 Maker 阶梯做市策略，确保赚取 Maker 返佣并避免 Taker 费用（默认 false）
	PostOnly bool `json:"postOnly,omitempty"`
}

// PostOrderResponse 下单响应
type PostOrderResponse struct {
	Success  bool         `json:"success"`
	OrderID  string       `json:"orderID,omitempty"`
	Status   InsertStatus `json:"status,omitempty"` // 下单结果状态
	ErrorMsg string       `json:"errorMsg,omitempty"`
}

// NumericString marshals numeric strings as JSON numbers
type NumericString string

func (n NumericString) MarshalJSON() ([]byte, error) {
	if n == "" {
		return []byte("0"), nil
	}
	return []byte(n), nil
}

func (n *NumericString) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "" || text == "null" {
		*n = ""
		return nil
	}
	if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
		text = strings.Trim(text, "\"")
	}
	*n = NumericString(text)
	return nil
}

// =============================================================================
// 撤单相关
// =============================================================================

// CancelOrderRequest 取消单个订单请求
type CancelOrderRequest struct {
	OrderID string `json:"orderID"`
}

// BatchCancelRequest 批量取消订单请求
type BatchCancelRequest struct {
	OrderIDs []string `json:"orderIDs,omitempty"` // 指定订单ID列表
	Market   string   `json:"market,omitempty"`   // 按市场取消
	AssetID  string   `json:"asset_id,omitempty"` // 按资产取消
}

// CancelResponse 取消订单响应
type CancelResponse struct {
	Canceled []string `json:"canceled,omitempty"`
	// NotCanceled: order id -> reason map that explains why that order couldn't be canceled
	NotCanceled map[string]string `json:"not_canceled,omitempty"`
}

// =============================================================================
// 查询订单相关
// =============================================================================

// OrdersQueryParams 订单列表查询参数
type OrdersQueryParams struct {
	Market     string `url:"market,omitempty"`
	AssetID    string `url:"asset_id,omitempty"`
	Side       string `url:"side,omitempty"`
	Status     string `url:"status,omitempty"`
	Limit      int    `url:"limit,omitempty"`
	Offset     int    `url:"offset,omitempty"`
	NextCursor string `url:"next_cursor,omitempty"`
}

// OrdersQueryResponse 订单列表查询响应（分页）
type OrdersQueryResponse struct {
	Data       []*OrderQuery `json:"data"`
	NextCursor string        `json:"next_cursor"`
}

// OrderQuery 订单详情
type OrderQuery struct {
	ID     string      `json:"id"`
	Type   OrderType   `json:"type,omitempty"`
	Status OrderStatus `json:"status"`

	Market  string `json:"market"`
	AssetID string `json:"asset_id"`

	Side         OrderSide       `json:"side"`
	Price        decimal.Decimal `json:"price"`
	OriginalSize decimal.Decimal `json:"original_size"`
	SizeMatched  decimal.Decimal `json:"size_matched"`
	Outcome      string          `json:"outcome,omitempty"`

	Owner        string `json:"owner"`
	MakerAddress string `json:"maker_address,omitempty"` // funder
}

// GetRemainingSize 获取剩余未成交数量
func (o *OrderQuery) GetRemainingSize() decimal.Decimal {
	return o.OriginalSize.Sub(o.SizeMatched)
}

// IsFilled 是否已完全成交
func (o *OrderQuery) IsFilled() bool {
	return o.SizeMatched.GreaterThanOrEqual(o.OriginalSize)
}

// IsActive 是否活跃（可撤单）
func (o *OrderQuery) IsActive() bool {
	return o.Status == OrderStatusLive || o.Status == OrderStatusDelayed
}

// MakerOrder Maker 订单信息（Trade 中包含的匹配订单）
type MakerOrder struct {
	OrderID       string `json:"order_id"`
	AssetID       string `json:"asset_id"`
	Side          string `json:"side"`  // "BUY" 或 "SELL"
	Price         string `json:"price"` // API 返回字符串格式的价格
	MatchedAmount string `json:"matched_amount"`
	Outcome       string `json:"outcome"` // "Up" 或 "Down"
	Owner         string `json:"owner"`
	MakerAddress  string `json:"maker_address"`
	FeeRateBps    string `json:"fee_rate_bps"`
}
