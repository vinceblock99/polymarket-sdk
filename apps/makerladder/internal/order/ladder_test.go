package order

import (
	"testing"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

func TestGenerateLadderOrders(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
		{Price: 0.20, Size: 20},
	}
	orders := GenerateLadderOrders(levels, trading.OrderSideBuy, "TOKEN")

	if len(orders) != 2 {
		t.Fatalf("expected 2 orders, got %d", len(orders))
	}
	if !orders[0].Price.Equal(decimal.NewFromFloat(0.30)) {
		t.Fatalf("unexpected price %s", orders[0].Price.String())
	}
	if !orders[1].Size.Equal(decimal.NewFromInt(20)) {
		t.Fatalf("unexpected size %s", orders[1].Size.String())
	}
	if !orders[0].PostOnly {
		t.Fatalf("expected post-only orders")
	}
}

func TestGenerateHedgeOrdersCapsAtMax(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
		{Price: 0.20, Size: 20},
	}
	maxPrice := decimal.NewFromFloat(0.65)
	orders := GenerateHedgeOrders(levels, maxPrice, 1, trading.OrderSideBuy, "TOKEN")

	if len(orders) != 2 {
		t.Fatalf("expected 2 orders, got %d", len(orders))
	}
	for _, ord := range orders {
		if ord.Price.GreaterThan(maxPrice) {
			t.Fatalf("order price exceeds max: %s > %s", ord.Price.String(), maxPrice.String())
		}
	}
}
