package trading

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/polymarket/go-sdk/auth"
	"github.com/shopspring/decimal"
)

// Client 定义 CLOB trading 客户端接口
type Client interface {
	// 基础方法
	GetAddress() string
	GetCredentials() *auth.Credentials
	SetCredentials(creds *auth.Credentials)
	CreateOrDeriveAPICredentials(ctx context.Context) (*auth.Credentials, error)
	DeriveAPICredentials(ctx context.Context, nonce int64) (*auth.Credentials, error)
	GetConfig() *Config
	GetL1Signer() *auth.L1Signer
	GetOrderSigner() *OrderSigner
	Close()

	// 订单相关
	CreateOrder(ctx context.Context, req *CreateOrderRequest) (*OrderResponse, error)
	CreateOrders(ctx context.Context, reqs []*CreateOrderRequest) ([]*OrderResponse, error)
	GetOrder(ctx context.Context, orderID string) (*Order, error)
	GetOrders(ctx context.Context, params *OrdersQueryParams) ([]*Order, error)
	GetOpenOrders(ctx context.Context) ([]*Order, error)
	CancelOrder(ctx context.Context, orderID string) error
	CancelOrders(ctx context.Context, orderIDs []string) (*CancelResponse, error)
	CancelOrdersByMarket(ctx context.Context, marketID string) (*CancelResponse, error)
	CancelOrdersByAsset(ctx context.Context, assetID string) (*CancelResponse, error)
	CancelAllOrders(ctx context.Context) error

	// 交易相关
	GetTrades(ctx context.Context, params *TradesQueryParams) ([]*Trade, error)
	GetTradesByMarket(ctx context.Context, marketID string, limit int) ([]*Trade, error)
	GetTradesByAsset(ctx context.Context, assetID string, limit int) ([]*Trade, error)
	GetRecentTrades(ctx context.Context, limit int) ([]*Trade, error)
	GetTradesByTimeRange(ctx context.Context, after, before string, limit int) ([]*Trade, error)

	// 账户与市场数据
	GetBalanceAllowance(ctx context.Context, params *BalanceAllowanceParams) (*BalanceAllowance, error)
	GetCollateralBalance(ctx context.Context) (*BalanceAllowance, error)
	GetConditionalBalance(ctx context.Context, tokenID string) (*BalanceAllowance, error)
	GetTickSize(ctx context.Context, tokenID string) (*TickSize, error)
	GetFeeRateBps(ctx context.Context, tokenID string) (int, error)
	GetNegRisk(ctx context.Context, tokenID string) (bool, error)
	GetPrice(ctx context.Context, tokenID string, side OrderSide) (*PriceInfo, error)
	GetPrices(ctx context.Context, tokenIDs []string) ([]*PriceInfo, error)
}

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

// ToInt 转换为整数
func (s OrderSide) ToInt() int {
	if s == OrderSideBuy {
		return 0
	}
	return 1
}

// OrderStatus 订单状态
type OrderStatus string

const (
	// OrderStatusLive 活跃
	OrderStatusLive OrderStatus = "LIVE"
	// OrderStatusMatched 已匹配
	OrderStatusMatched OrderStatus = "MATCHED"
	// OrderStatusCanceled 已取消
	OrderStatusCanceled OrderStatus = "CANCELED"
	// OrderStatusDelayed 延迟处理
	OrderStatusDelayed OrderStatus = "DELAYED"
)

// Order 订单
type Order struct {
	ID           string          `json:"id"`
	OrderID      string          `json:"order_id,omitempty"`
	Market       string          `json:"market"`
	AssetID      string          `json:"asset_id"`
	Side         OrderSide       `json:"side"`
	Type         OrderType       `json:"type,omitempty"`
	Price        decimal.Decimal `json:"price"`
	OriginalSize decimal.Decimal `json:"original_size"`
	SizeMatched  decimal.Decimal `json:"size_matched"`
	Status       OrderStatus     `json:"status"`
	Owner        string          `json:"owner"`
	Outcome      string          `json:"outcome,omitempty"`

	// 合约相关
	MakerAddress string `json:"maker_address,omitempty"`
	Salt         string `json:"salt,omitempty"`
	Signature    string `json:"signature,omitempty"`

	// 时间
	CreatedAt *FlexibleTime `json:"created_at,omitempty"`
	ExpiresAt *FlexibleTime `json:"expiration,omitempty"`

	// 费率
	FeeRateBps int `json:"fee_rate_bps,omitempty"`
}

// GetRemainingSize 获取剩余数量
func (o *Order) GetRemainingSize() decimal.Decimal {
	return o.OriginalSize.Sub(o.SizeMatched)
}

// IsFilled 是否已完全成交
func (o *Order) IsFilled() bool {
	return o.SizeMatched.GreaterThanOrEqual(o.OriginalSize)
}

// IsActive 是否活跃
func (o *Order) IsActive() bool {
	return o.Status == OrderStatusLive || o.Status == OrderStatusDelayed
}

// CreateOrderRequest 创建订单请求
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
	// SignatureType 指定签名类型（内部使用）
	SignatureType auth.SignatureType `json:"-"`
}

// SignedOrder 已签名订单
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

// NumericString marshals numeric strings as JSON numbers.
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

// FlexibleTime parses RFC3339 or unix timestamps, and tolerates "0"/null.
type FlexibleTime struct {
	time.Time
	Valid bool
}

func (t *FlexibleTime) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	if text == "" || text == "null" || text == "0" {
		*t = FlexibleTime{}
		return nil
	}
	if len(text) >= 2 && text[0] == '"' && text[len(text)-1] == '"' {
		text = strings.Trim(text, "\"")
	}
	if text == "" || text == "0" {
		*t = FlexibleTime{}
		return nil
	}
	if ts, err := strconv.ParseInt(text, 10, 64); err == nil {
		if len(text) > 10 {
			ts = ts / 1000
		}
		t.Time = time.Unix(ts, 0).UTC()
		t.Valid = true
		return nil
	}
	if parsed, err := time.Parse(time.RFC3339, text); err == nil {
		t.Time = parsed
		t.Valid = true
		return nil
	}
	*t = FlexibleTime{}
	return nil
}

func (t FlexibleTime) MarshalJSON() ([]byte, error) {
	if !t.Valid || t.Time.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + t.Time.UTC().Format(time.RFC3339) + `"`), nil
}

// PostOrderRequest 提交订单请求
type PostOrderRequest struct {
	Order     *SignedOrder `json:"order"`
	Owner     string       `json:"owner"`
	OrderType OrderType    `json:"orderType"`
	// PostOnly 为 true 时订单仅作为 Maker 挂单，不会立即成交；若价格会跨越价差则订单被拒绝
	// 仅支持 GTC/GTD 类型，不可与 FOK/FAK 一起使用
	// 适用于 Maker 阶梯做市策略，确保赚取 Maker 返佣并避免 Taker 费用（默认 false）
	PostOnly bool `json:"postOnly,omitempty"`
}

// OrdersQueryParams 订单查询参数
type OrdersQueryParams struct {
	Market     string `url:"market,omitempty"`
	AssetID    string `url:"asset_id,omitempty"`
	Side       string `url:"side,omitempty"`
	Status     string `url:"status,omitempty"`
	Limit      int    `url:"limit,omitempty"`
	Offset     int    `url:"offset,omitempty"`
	NextCursor string `url:"next_cursor,omitempty"`
}

// OrdersResponse 订单查询响应（分页）
type OrdersResponse struct {
	Data       []*Order `json:"data"`
	NextCursor string   `json:"next_cursor"`
}

// OrderResponse 订单响应
type OrderResponse struct {
	Success  bool   `json:"success"`
	OrderID  string `json:"orderID,omitempty"`
	Status   string `json:"status,omitempty"`
	ErrorMsg string `json:"errorMsg,omitempty"`
}

// MakerOrder Maker 订单信息（Trade 中包含的匹配订单）
type MakerOrder struct {
	AssetID       string `json:"asset_id"`
	FeeRateBps    string `json:"fee_rate_bps"`
	MakerAddress  string `json:"maker_address"`
	MatchedAmount string `json:"matched_amount"` // 使用字符串，因为可能有小数
	OrderID       string `json:"order_id"`
	Outcome       string `json:"outcome"` // "Up" 或 "Down"
	Owner         string `json:"owner"`
	Price         string `json:"price"` // API 返回字符串格式的价格
	Side          string `json:"side"`  // "BUY" 或 "SELL"
}

// Trade 成交记录（仅包含 API 实际返回的字段）
type Trade struct {
	// 基础信息
	ID         string `json:"id"`
	Market     string `json:"market"`
	AssetID    string `json:"asset_id"`
	Side       string `json:"side"`         // "BUY" 或 "SELL"
	Price      string `json:"price"`        // 价格（字符串）
	Size       string `json:"size"`         // 数量（字符串）
	Outcome    string `json:"outcome"`      // "Up" 或 "Down"
	Status     string `json:"status"`       // "MINED", "CONFIRMED"
	Owner      string `json:"owner"`        // 所有者 UUID
	TraderSide string `json:"trader_side"`  // "MAKER" 或 "TAKER"
	FeeRateBps string `json:"fee_rate_bps"` // 费率（basis points，字符串）

	// 订单和交易信息
	MakerAddress    string        `json:"maker_address"`    // Maker 地址
	TakerOrderID    string        `json:"taker_order_id"`   // Taker 订单 ID
	TransactionHash string        `json:"transaction_hash"` // 链上交易哈希
	MakerOrders     []*MakerOrder `json:"maker_orders"`     // 匹配的 Maker 订单列表

	// 时间和索引
	MatchTime   string `json:"match_time"`   // 匹配时间戳（Unix 时间戳字符串）
	LastUpdate  string `json:"last_update"`  // 最后更新时间戳（Unix 时间戳字符串）
	BucketIndex int    `json:"bucket_index"` // 桶索引
}

// TradesQueryParams 交易查询参数
type TradesQueryParams struct {
	Market  string `url:"market,omitempty"`
	AssetID string `url:"asset_id,omitempty"`
	Maker   string `url:"maker,omitempty"`
	Before  string `url:"before,omitempty"`
	After   string `url:"after,omitempty"`
	Limit   int    `url:"limit,omitempty"`
}

// TradesResponse 交易查询响应（分页）
type TradesResponse struct {
	Count      int      `json:"count"`       // 总记录数
	Data       []*Trade `json:"data"`        // 交易记录数组
	Limit      int      `json:"limit"`       // 返回限制
	NextCursor string   `json:"next_cursor"` // 下一页游标
}

// BalanceAllowance 余额和授权
type BalanceAllowance struct {
	Balance   decimal.Decimal `json:"balance"`
	Allowance decimal.Decimal `json:"allowance"`
}

// AssetType 资产类型
type AssetType string

const (
	// AssetTypeCollateral 抵押品 (USDC)
	AssetTypeCollateral AssetType = "COLLATERAL"
	// AssetTypeConditional 条件代币
	AssetTypeConditional AssetType = "CONDITIONAL"
)

// BalanceAllowanceParams 余额查询参数
type BalanceAllowanceParams struct {
	AssetType AssetType `url:"asset_type"`
	TokenID   string    `url:"token_id,omitempty"`
}

// Position 持仓
type Position struct {
	TokenID  string          `json:"token_id"`
	MarketID string          `json:"market_id,omitempty"`
	Outcome  string          `json:"outcome"` // "Yes" 或 "No"
	Size     decimal.Decimal `json:"size"`
	AvgPrice decimal.Decimal `json:"avg_price,omitempty"`
	Value    decimal.Decimal `json:"value,omitempty"`
}

// CancelOrderRequest 取消订单请求
type CancelOrderRequest struct {
	OrderID string `json:"orderID"`
}

// BatchCancelRequest 批量取消请求
type BatchCancelRequest struct {
	OrderIDs []string `json:"orderIDs,omitempty"`
	Market   string   `json:"market,omitempty"`
	AssetID  string   `json:"asset_id,omitempty"`
}

// CancelResponse 取消订单响应
type CancelResponse struct {
	Canceled    []string `json:"canceled,omitempty"`
	NotCanceled []string `json:"not_canceled,omitempty"`
}

// TickSize 价格最小变动单位
type TickSize struct {
	TickSize decimal.Decimal `json:"minimum_tick_size"`
}

// PriceInfo 价格信息
type PriceInfo struct {
	TokenID string          `json:"token_id"`
	Price   decimal.Decimal `json:"price"`
}

// Decimal6 USDC 精度 (6 位小数)
const Decimal6 = 1000000
