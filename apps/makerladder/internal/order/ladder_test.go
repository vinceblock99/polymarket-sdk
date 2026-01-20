package order

import (
	"testing"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGenerateLadderOrders_Basic tests basic ladder order generation
func TestGenerateLadderOrders_Basic(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
		{Price: 0.20, Size: 20},
	}

	orders := GenerateLadderOrders(levels, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 2)

	// First order
	assert.Equal(t, "TOKEN", orders[0].TokenID)
	assert.Equal(t, trading.OrderSideBuy, orders[0].Side)
	assert.True(t, orders[0].Price.Equal(decimal.NewFromFloat(0.30)))
	assert.True(t, orders[0].Size.Equal(decimal.NewFromInt(10)))
	assert.Equal(t, trading.OrderTypeGTC, orders[0].Type)
	assert.True(t, orders[0].PostOnly)

	// Second order
	assert.True(t, orders[1].Price.Equal(decimal.NewFromFloat(0.20)))
	assert.True(t, orders[1].Size.Equal(decimal.NewFromInt(20)))
}

// TestGenerateLadderOrders_EmptyLevels tests empty input
func TestGenerateLadderOrders_EmptyLevels(t *testing.T) {
	orders := GenerateLadderOrders([]config.LadderLevel{}, trading.OrderSideBuy, "TOKEN")
	assert.Empty(t, orders)
}

// TestGenerateLadderOrders_SellSide tests sell side orders
func TestGenerateLadderOrders_SellSide(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.50, Size: 10},
	}

	orders := GenerateLadderOrders(levels, trading.OrderSideSell, "TOKEN")

	require.Len(t, orders, 1)
	assert.Equal(t, trading.OrderSideSell, orders[0].Side)
}

// TestGenerateLadderOrders_MultipleTokens tests different token IDs
func TestGenerateLadderOrders_MultipleTokens(t *testing.T) {
	levels := []config.LadderLevel{{Price: 0.30, Size: 10}}

	upOrders := GenerateLadderOrders(levels, trading.OrderSideBuy, "UP_TOKEN")
	downOrders := GenerateLadderOrders(levels, trading.OrderSideBuy, "DOWN_TOKEN")

	assert.Equal(t, "UP_TOKEN", upOrders[0].TokenID)
	assert.Equal(t, "DOWN_TOKEN", downOrders[0].TokenID)
}

// TestGenerateHedgeOrders_Basic tests basic hedge order generation
func TestGenerateHedgeOrders_Basic(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
		{Price: 0.20, Size: 20},
	}
	maxPrice := decimal.NewFromFloat(0.65)

	orders := GenerateHedgeOrders(levels, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 2)
	assert.Equal(t, "TOKEN", orders[0].TokenID)
	assert.Equal(t, trading.OrderSideBuy, orders[0].Side)
	assert.True(t, orders[0].PostOnly)
}

// TestGenerateHedgeOrders_EmptyLevels tests empty input
func TestGenerateHedgeOrders_EmptyLevels(t *testing.T) {
	orders := GenerateHedgeOrders([]config.LadderLevel{}, decimal.NewFromFloat(0.65), 0.5, trading.OrderSideBuy, "TOKEN")
	assert.Nil(t, orders)
}

// TestGenerateHedgeOrders_CapsAtMaxPrice tests price capping
func TestGenerateHedgeOrders_CapsAtMaxPrice(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
		{Price: 0.20, Size: 20},
	}
	maxPrice := decimal.NewFromFloat(0.65)

	// At progress=1, prices should be most aggressive but still capped
	orders := GenerateHedgeOrders(levels, maxPrice, 1.0, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 2)
	for _, order := range orders {
		assert.True(t, order.Price.LessThanOrEqual(maxPrice),
			"order price %s exceeds max %s", order.Price.String(), maxPrice.String())
	}
}

// TestGenerateHedgeOrders_ProgressZero tests conservative pricing at progress=0
func TestGenerateHedgeOrders_ProgressZero(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
	}
	maxPrice := decimal.NewFromFloat(0.70)

	orders := GenerateHedgeOrders(levels, maxPrice, 0, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 1)
	// At progress=0, price should be lower (more conservative)
	assert.True(t, orders[0].Price.LessThanOrEqual(maxPrice))
}

// TestGenerateHedgeOrders_ProgressOne tests aggressive pricing at progress=1
func TestGenerateHedgeOrders_ProgressOne(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
	}
	maxPrice := decimal.NewFromFloat(0.70)

	orders := GenerateHedgeOrders(levels, maxPrice, 1, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 1)
	// At progress=1, price should be at or near max
	assert.True(t, orders[0].Price.LessThanOrEqual(maxPrice))
}

// TestGenerateHedgeOrders_ProgressOutOfBounds tests clamping progress
func TestGenerateHedgeOrders_ProgressOutOfBounds(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
	}
	maxPrice := decimal.NewFromFloat(0.70)

	// Progress < 0 should be clamped to 0
	ordersNegative := GenerateHedgeOrders(levels, maxPrice, -0.5, trading.OrderSideBuy, "TOKEN")
	ordersZero := GenerateHedgeOrders(levels, maxPrice, 0, trading.OrderSideBuy, "TOKEN")

	require.Len(t, ordersNegative, 1)
	require.Len(t, ordersZero, 1)
	assert.True(t, ordersNegative[0].Price.Equal(ordersZero[0].Price))

	// Progress > 1 should be clamped to 1
	ordersOver := GenerateHedgeOrders(levels, maxPrice, 1.5, trading.OrderSideBuy, "TOKEN")
	ordersOne := GenerateHedgeOrders(levels, maxPrice, 1, trading.OrderSideBuy, "TOKEN")

	require.Len(t, ordersOver, 1)
	require.Len(t, ordersOne, 1)
	assert.True(t, ordersOver[0].Price.Equal(ordersOne[0].Price))
}

// TestGenerateHedgeOrders_ZeroHighestPrice tests handling zero/negative highest price
func TestGenerateHedgeOrders_ZeroHighestPrice(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0, Size: 10},
		{Price: -0.1, Size: 20},
	}
	maxPrice := decimal.NewFromFloat(0.65)

	orders := GenerateHedgeOrders(levels, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 2)
	for _, order := range orders {
		assert.True(t, order.Price.GreaterThanOrEqual(decimal.Zero),
			"price should not be negative: %s", order.Price.String())
		assert.True(t, order.Price.LessThanOrEqual(maxPrice),
			"price should not exceed max: %s", order.Price.String())
	}
}

// TestGenerateHedgeOrders_PriceProgression tests that prices increase with progress
func TestGenerateHedgeOrders_PriceProgression(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
	}
	maxPrice := decimal.NewFromFloat(0.70)

	ordersLow := GenerateHedgeOrders(levels, maxPrice, 0.2, trading.OrderSideBuy, "TOKEN")
	ordersHigh := GenerateHedgeOrders(levels, maxPrice, 0.8, trading.OrderSideBuy, "TOKEN")

	require.Len(t, ordersLow, 1)
	require.Len(t, ordersHigh, 1)

	// Higher progress should result in higher (more aggressive) prices
	assert.True(t, ordersHigh[0].Price.GreaterThanOrEqual(ordersLow[0].Price),
		"price at progress=0.8 (%s) should be >= price at progress=0.2 (%s)",
		ordersHigh[0].Price.String(), ordersLow[0].Price.String())
}

// TestGenerateHedgeOrders_MultipleLevels tests order generation for multiple ladder levels
func TestGenerateHedgeOrders_MultipleLevels(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
		{Price: 0.25, Size: 20},
		{Price: 0.20, Size: 30},
		{Price: 0.15, Size: 40},
	}
	maxPrice := decimal.NewFromFloat(0.70)

	orders := GenerateHedgeOrders(levels, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 4)

	// Check sizes are preserved
	assert.True(t, orders[0].Size.Equal(decimal.NewFromInt(10)))
	assert.True(t, orders[1].Size.Equal(decimal.NewFromInt(20)))
	assert.True(t, orders[2].Size.Equal(decimal.NewFromInt(30)))
	assert.True(t, orders[3].Size.Equal(decimal.NewFromInt(40)))

	// All prices should be within bounds
	for i, order := range orders {
		assert.True(t, order.Price.GreaterThanOrEqual(decimal.Zero),
			"order %d price should be >= 0", i)
		assert.True(t, order.Price.LessThanOrEqual(maxPrice),
			"order %d price should be <= max", i)
	}
}

// TestGenerateHedgeOrders_RatioCalculation tests ratio-based pricing
func TestGenerateHedgeOrders_RatioCalculation(t *testing.T) {
	// All same price levels - should have same ratios
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
		{Price: 0.30, Size: 20},
	}
	maxPrice := decimal.NewFromFloat(0.70)

	orders := GenerateHedgeOrders(levels, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 2)
	// Same input prices should result in same output prices
	assert.True(t, orders[0].Price.Equal(orders[1].Price),
		"orders with same input price should have same output price")
}

// TestGenerateLadderOrders_LargeSize tests with large size values
func TestGenerateLadderOrders_LargeSize(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 1000000},
	}

	orders := GenerateLadderOrders(levels, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 1)
	assert.True(t, orders[0].Size.Equal(decimal.NewFromInt(1000000)))
}

// TestGenerateLadderOrders_SmallPrice tests with small price values
func TestGenerateLadderOrders_SmallPrice(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.001, Size: 10},
	}

	orders := GenerateLadderOrders(levels, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 1)
	assert.True(t, orders[0].Price.Equal(decimal.NewFromFloat(0.001)))
}

// TestGenerateHedgeOrders_Idempotent tests that same inputs produce same outputs
func TestGenerateHedgeOrders_Idempotent(t *testing.T) {
	levels := []config.LadderLevel{
		{Price: 0.30, Size: 10},
		{Price: 0.20, Size: 20},
	}
	maxPrice := decimal.NewFromFloat(0.70)
	progress := 0.5

	orders1 := GenerateHedgeOrders(levels, maxPrice, progress, trading.OrderSideBuy, "TOKEN")
	orders2 := GenerateHedgeOrders(levels, maxPrice, progress, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders1, 2)
	require.Len(t, orders2, 2)

	for i := range orders1 {
		assert.True(t, orders1[i].Price.Equal(orders2[i].Price),
			"orders should be identical for same inputs")
		assert.True(t, orders1[i].Size.Equal(orders2[i].Size),
			"orders should be identical for same inputs")
	}
}
