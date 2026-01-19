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
	OrderID   string
	TokenID   string
	Side      string
	Price     decimal.Decimal
	Size      decimal.Decimal
	Status    string
	Purpose   Purpose
	CreatedAt time.Time
}

// PendingOrder tracks a submitted order request and response.
type PendingOrder struct {
	Request  any
	Response *ActiveOrder
	Error    error
}
