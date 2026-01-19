package order

import (
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

// GenerateLadderOrders builds laddered order requests.
func GenerateLadderOrders(levels []config.LadderLevel, side trading.OrderSide, tokenID string) []*trading.CreateOrderRequest {
	orders := make([]*trading.CreateOrderRequest, 0, len(levels))
	for _, level := range levels {
		orders = append(orders, &trading.CreateOrderRequest{
			TokenID:  tokenID,
			Side:     side,
			Price:    decimal.NewFromFloat(level.Price),
			Size:     decimal.NewFromInt(level.Size),
			Type:     trading.OrderTypeGTC,
			PostOnly: true,
		})
	}
	return orders
}

// GenerateHedgeOrders builds hedge orders based on a max price and time progress.
// progress: 0 -> most conservative (lower price), 1 -> most aggressive (max price).
func GenerateHedgeOrders(levels []config.LadderLevel, maxPrice decimal.Decimal, progress float64, side trading.OrderSide, tokenID string) []*trading.CreateOrderRequest {
	if len(levels) == 0 {
		return nil
	}
	highest := decimal.NewFromFloat(levels[0].Price)
	if highest.LessThanOrEqual(decimal.Zero) {
		highest = decimal.NewFromFloat(1)
	}

	if progress < 0 {
		progress = 0
	}
	if progress > 1 {
		progress = 1
	}

	orders := make([]*trading.CreateOrderRequest, 0, len(levels))
	for _, level := range levels {
		ratio := decimal.NewFromFloat(level.Price).Div(highest)
		if ratio.GreaterThan(decimal.NewFromInt(1)) {
			ratio = decimal.NewFromInt(1)
		}
		base := maxPrice.Mul(ratio)
		aggressive := maxPrice.Mul(decimal.NewFromFloat(progress))
		price := base.Add(aggressive.Mul(decimal.NewFromFloat(1).Sub(ratio)))
		if price.GreaterThan(maxPrice) {
			price = maxPrice
		}
		if price.LessThan(decimal.Zero) {
			price = decimal.Zero
		}

		orders = append(orders, &trading.CreateOrderRequest{
			TokenID:  tokenID,
			Side:     side,
			Price:    price,
			Size:     decimal.NewFromInt(level.Size),
			Type:     trading.OrderTypeGTC,
			PostOnly: true,
		})
	}
	return orders
}
