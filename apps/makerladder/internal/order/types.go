package order

import (
	"time"

	"github.com/shopspring/decimal"
)

// Purpose indicates why an order exists.
type Purpose string

const (
	PurposeGrid  Purpose = "grid"
	PurposeHedge Purpose = "hedge"
)

// ActiveOrder tracks a live order.
type ActiveOrder struct {
	OrderID      string
	TokenID      string
	Side         string
	Price        decimal.Decimal
	OriginalSize decimal.Decimal // 原始下单数量 (创建后不变)
	Size         decimal.Decimal // 当前剩余挂单数量 (= OriginalSize - SizeMatched)
	SizeMatched  decimal.Decimal // 累计成交数量
	Status       string
	Purpose      Purpose
	CreatedAt    time.Time
}

// PendingOrder tracks a submitted order request and response.
type PendingOrder struct {
	Request  any
	Response *ActiveOrder
	Error    error
}
