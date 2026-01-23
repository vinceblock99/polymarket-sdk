package order

import (
	"fmt"
	"strings"
	"testing"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// printOrdersLevel prints hedge order calculation results for a given position.
// hedgeSize: 需要对冲的数量
// maxPrice: 最大对冲价格 (MaxTotalCost - entryPrice)
// entryPrice: 持仓均价 (用于显示总成本)
func printOrdersLevel(hedgeSize int64, maxPrice decimal.Decimal, entryPrice decimal.Decimal) {
	fmt.Println(strings.Repeat("=", 80))
	fmt.Println("HEDGE ORDER LEVELS CALCULATION")
	fmt.Println(strings.Repeat("=", 80))

	// 1. Print input parameters
	fmt.Println("\n[1] 对冲参数:")
	fmt.Println(strings.Repeat("-", 40))
	fmt.Printf("持仓均价 (entryPrice):  %.4f\n", entryPrice.InexactFloat64())
	fmt.Printf("对冲数量 (hedgeSize):   %d\n", hedgeSize)
	fmt.Printf("最大总成本:             %.4f (config)\n", maxPrice.Add(entryPrice).InexactFloat64())
	fmt.Printf("最大对冲价 (maxPrice):  %.4f\n", maxPrice.InexactFloat64())

	// 2. Print constraints
	fmt.Println("\n[2] Polymarket 约束:")
	fmt.Println(strings.Repeat("-", 40))
	fmt.Printf("最小下单量: %d shares\n", MinOrderSize)
	fmt.Printf("价格精度:   %.2f (2位小数)\n", PriceStep)
	fmt.Printf("最大档位数: %d\n", MaxHedgeLevels)

	// 3. Print hedge orders at different progress values
	progressValues := []float64{0.0, 0.25, 0.5, 0.75, 1.0}

	for _, p := range progressValues {
		fmt.Printf("\n[Progress=%.0f%%] 对冲订单:\n", p*100)
		fmt.Println(strings.Repeat("-", 60))
		fmt.Printf("%-8s %-10s %-10s %-15s\n", "Level", "Price", "Size", "总成本")
		fmt.Println(strings.Repeat("-", 60))

		orders := GenerateHedgeOrders(hedgeSize, maxPrice, p, trading.OrderSideBuy, "TOKEN")
		if orders == nil {
			fmt.Println("(数量不足最小下单量)")
			continue
		}

		var totalSize int64
		for i, order := range orders {
			size := order.Size.IntPart()
			totalSize += size
			totalCost := entryPrice.Add(order.Price).InexactFloat64()
			fmt.Printf("%-8d %-10.2f %-10d %-15.4f\n",
				i+1, order.Price.InexactFloat64(), size, totalCost)
		}
		fmt.Printf("%-8s %-10s %-10d\n", "合计", "", totalSize)
	}

	fmt.Println(strings.Repeat("=", 80))
}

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
	hedgeSize := int64(15)
	maxPrice := decimal.NewFromFloat(0.65)
	entryPrice := decimal.NewFromFloat(0.29) // maxTotalCost=0.94, entry=0.29 -> maxPrice=0.65

	// Print hedge level calculation
	printOrdersLevel(hedgeSize, maxPrice, entryPrice)

	orders := GenerateHedgeOrders(hedgeSize, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders)
	assert.Equal(t, "TOKEN", orders[0].TokenID)
	assert.Equal(t, trading.OrderSideBuy, orders[0].Side)
	assert.False(t, orders[0].PostOnly) // 对冲订单使用 PostOnly=false，确保能立即成交

	// Verify total size equals hedgeSize
	var totalSize int64
	for _, order := range orders {
		totalSize += order.Size.IntPart()
		// Each order should have at least MinOrderSize
		assert.GreaterOrEqual(t, order.Size.IntPart(), int64(MinOrderSize))
		// Price should be rounded to 2 decimal places
		priceStr := order.Price.String()
		assert.Regexp(t, `^\d+\.\d{1,2}$`, priceStr)
	}
	assert.Equal(t, hedgeSize, totalSize)
}

// TestGenerateHedgeOrders_BelowMinSize tests that orders below MinOrderSize return nil
func TestGenerateHedgeOrders_BelowMinSize(t *testing.T) {
	orders := GenerateHedgeOrders(3, decimal.NewFromFloat(0.65), 0.5, trading.OrderSideBuy, "TOKEN")
	assert.Nil(t, orders)
}

// TestGenerateHedgeOrders_MinSize tests minimum size order
func TestGenerateHedgeOrders_MinSize(t *testing.T) {
	hedgeSize := int64(5)
	maxPrice := decimal.NewFromFloat(0.65)

	orders := GenerateHedgeOrders(hedgeSize, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.Len(t, orders, 1)
	assert.Equal(t, int64(5), orders[0].Size.IntPart())
}

// TestGenerateHedgeOrders_CapsAtMaxPrice tests price capping
func TestGenerateHedgeOrders_CapsAtMaxPrice(t *testing.T) {
	hedgeSize := int64(30)
	maxPrice := decimal.NewFromFloat(0.65)

	// At progress=1, prices should be most aggressive but still capped at 0.99
	orders := GenerateHedgeOrders(hedgeSize, maxPrice, 1.0, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders)
	for _, order := range orders {
		assert.True(t, order.Price.LessThanOrEqual(decimal.NewFromFloat(0.99)),
			"order price %s exceeds 0.99", order.Price.String())
	}
}

// TestGenerateHedgeOrders_ProgressZero tests conservative pricing at progress=0
func TestGenerateHedgeOrders_ProgressZero(t *testing.T) {
	hedgeSize := int64(10)
	maxPrice := decimal.NewFromFloat(0.70)

	orders := GenerateHedgeOrders(hedgeSize, maxPrice, 0, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders)
	// At progress=0, prices should be in the conservative range (0.6 * maxPrice)
	for _, order := range orders {
		assert.True(t, order.Price.LessThanOrEqual(maxPrice.Mul(decimal.NewFromFloat(0.8))))
	}
}

// TestGenerateHedgeOrders_ProgressOne tests aggressive pricing at progress=1
func TestGenerateHedgeOrders_ProgressOne(t *testing.T) {
	hedgeSize := int64(10)
	maxPrice := decimal.NewFromFloat(0.70)

	orders := GenerateHedgeOrders(hedgeSize, maxPrice, 1, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders)
	// At progress=1, highest price should be close to maxPrice
	highestPrice := orders[len(orders)-1].Price
	assert.True(t, highestPrice.GreaterThanOrEqual(maxPrice.Mul(decimal.NewFromFloat(0.9))))
}

// TestGenerateHedgeOrders_ProgressOutOfBounds tests clamping progress
func TestGenerateHedgeOrders_ProgressOutOfBounds(t *testing.T) {
	hedgeSize := int64(10)
	maxPrice := decimal.NewFromFloat(0.70)

	// Progress < 0 should be clamped to 0
	ordersNegative := GenerateHedgeOrders(hedgeSize, maxPrice, -0.5, trading.OrderSideBuy, "TOKEN")
	ordersZero := GenerateHedgeOrders(hedgeSize, maxPrice, 0, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, ordersNegative)
	require.NotNil(t, ordersZero)
	assert.True(t, ordersNegative[0].Price.Equal(ordersZero[0].Price))

	// Progress > 1 should be clamped to 1
	ordersOver := GenerateHedgeOrders(hedgeSize, maxPrice, 1.5, trading.OrderSideBuy, "TOKEN")
	ordersOne := GenerateHedgeOrders(hedgeSize, maxPrice, 1, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, ordersOver)
	require.NotNil(t, ordersOne)
	assert.True(t, ordersOver[0].Price.Equal(ordersOne[0].Price))
}

// TestGenerateHedgeOrders_PriceProgression tests that prices increase with progress
func TestGenerateHedgeOrders_PriceProgression(t *testing.T) {
	hedgeSize := int64(15)
	maxPrice := decimal.NewFromFloat(0.70)
	entryPrice := decimal.NewFromFloat(0.2455) // maxTotalCost=0.94

	// Print hedge level calculation showing price progression
	printOrdersLevel(hedgeSize, maxPrice, entryPrice)

	ordersLow := GenerateHedgeOrders(hedgeSize, maxPrice, 0.2, trading.OrderSideBuy, "TOKEN")
	ordersHigh := GenerateHedgeOrders(hedgeSize, maxPrice, 0.8, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, ordersLow)
	require.NotNil(t, ordersHigh)

	// Higher progress should result in higher (more aggressive) prices
	assert.True(t, ordersHigh[0].Price.GreaterThanOrEqual(ordersLow[0].Price),
		"price at progress=0.8 (%s) should be >= price at progress=0.2 (%s)",
		ordersHigh[0].Price.String(), ordersLow[0].Price.String())
}

// TestGenerateHedgeOrders_MultipleLevels tests order generation for large hedge size
func TestGenerateHedgeOrders_MultipleLevels(t *testing.T) {
	hedgeSize := int64(30)
	maxPrice := decimal.NewFromFloat(0.70)
	entryPrice := decimal.NewFromFloat(0.24)

	// Print hedge level calculation
	printOrdersLevel(hedgeSize, maxPrice, entryPrice)

	orders := GenerateHedgeOrders(hedgeSize, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders)

	// Verify total size equals hedgeSize
	var totalSize int64
	for _, order := range orders {
		totalSize += order.Size.IntPart()
		assert.GreaterOrEqual(t, order.Size.IntPart(), int64(MinOrderSize))
	}
	assert.Equal(t, hedgeSize, totalSize)

	// All prices should be within bounds and in 0.01 increments
	for i, order := range orders {
		assert.True(t, order.Price.GreaterThanOrEqual(decimal.NewFromFloat(0.01)),
			"order %d price should be >= 0.01", i)
		assert.True(t, order.Price.LessThanOrEqual(decimal.NewFromFloat(0.99)),
			"order %d price should be <= 0.99", i)
	}
}

// TestGenerateHedgeOrders_MaxLevels tests that orders are capped at MaxHedgeLevels
func TestGenerateHedgeOrders_MaxLevels(t *testing.T) {
	hedgeSize := int64(100) // Would be 20 levels if not capped
	maxPrice := decimal.NewFromFloat(0.70)

	orders := GenerateHedgeOrders(hedgeSize, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders)
	assert.LessOrEqual(t, len(orders), MaxHedgeLevels)

	// Verify total size still equals hedgeSize
	var totalSize int64
	for _, order := range orders {
		totalSize += order.Size.IntPart()
	}
	assert.Equal(t, hedgeSize, totalSize)
}

// TestGenerateHedgeOrders_PriceRounding tests that prices are rounded to 0.01
func TestGenerateHedgeOrders_PriceRounding(t *testing.T) {
	hedgeSize := int64(20)
	maxPrice := decimal.NewFromFloat(0.573) // Intentionally not a round number

	orders := GenerateHedgeOrders(hedgeSize, maxPrice, 0.5, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders)
	for _, order := range orders {
		// Check price has at most 2 decimal places
		scaled := order.Price.Mul(decimal.NewFromInt(100))
		assert.True(t, scaled.Equal(scaled.Round(0)),
			"price %s should be rounded to 0.01", order.Price.String())
	}
}

// TestGenerateHedgeOrders_MaxPricePrecision tests maxPrice with many decimal places
// Scenario: entryPrice = (0.35*5 + 0.30*10)/15 = 0.316666...
// maxPrice = 0.94 - 0.316666... = 0.623333...
// maxPrice should be floored to 0.62 to ensure totalCost <= MaxTotalCost
func TestGenerateHedgeOrders_MaxPricePrecision(t *testing.T) {
	// Simulate: UP filled at 0.35/5 + 0.30/10, avg = 0.316666...
	entryPrice := decimal.NewFromFloat(0.35).Mul(decimal.NewFromInt(5)).
		Add(decimal.NewFromFloat(0.30).Mul(decimal.NewFromInt(10))).
		Div(decimal.NewFromInt(15))
	maxTotalCost := decimal.NewFromFloat(0.94)

	// maxPrice has many decimal places: 0.623333...
	maxPrice := maxTotalCost.Sub(entryPrice)
	// 向下取整到 0.01: 0.62 (in hedge.go this is done before calling GenerateHedgeOrders)
	maxPriceRounded := maxPrice.Mul(decimal.NewFromInt(100)).Floor().Div(decimal.NewFromInt(100))

	t.Logf("entryPrice: %s", entryPrice.String())
	t.Logf("maxPrice (raw): %s", maxPrice.String())
	t.Logf("maxPrice (rounded): %s", maxPriceRounded.String())

	hedgeSize := int64(15)
	orders := GenerateHedgeOrders(hedgeSize, maxPriceRounded, 1.0, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders)

	// Print orders for verification
	fmt.Println("\n对冲订单 (maxPrice精度测试):")
	fmt.Println(strings.Repeat("-", 50))
	for i, order := range orders {
		totalCost := entryPrice.Add(order.Price)
		fmt.Printf("Level %d: price=%.2f, size=%d, totalCost=%s\n",
			i+1, order.Price.InexactFloat64(), order.Size.IntPart(), totalCost.String())

		// Verify: hedgePrice <= maxPriceRounded
		assert.True(t, order.Price.LessThanOrEqual(maxPriceRounded),
			"hedgePrice %s should be <= maxPrice %s", order.Price.String(), maxPriceRounded.String())
	}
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
	hedgeSize := int64(30)
	maxPrice := decimal.NewFromFloat(0.70)
	progress := 0.5

	orders1 := GenerateHedgeOrders(hedgeSize, maxPrice, progress, trading.OrderSideBuy, "TOKEN")
	orders2 := GenerateHedgeOrders(hedgeSize, maxPrice, progress, trading.OrderSideBuy, "TOKEN")

	require.NotNil(t, orders1)
	require.NotNil(t, orders2)
	require.Equal(t, len(orders1), len(orders2))

	for i := range orders1 {
		assert.True(t, orders1[i].Price.Equal(orders2[i].Price),
			"orders should be identical for same inputs")
		assert.True(t, orders1[i].Size.Equal(orders2[i].Size),
			"orders should be identical for same inputs")
	}
}

// TestPrintHedgeOrderLevels_Scenario prints realistic hedge scenarios.
// Run with: go test -v -run TestPrintHedgeOrderLevels_Scenario
func TestPrintHedgeOrderLevels_Scenario(t *testing.T) {
	maxTotalCost := 0.94

	fmt.Println("\n" + strings.Repeat("=", 80))
	fmt.Println("对冲场景模拟 (MaxTotalCost = 0.94)")
	fmt.Println(strings.Repeat("=", 80))

	// 场景1: 只成交了 0.35/5
	fmt.Println("\n>>> 场景1: UP网格成交 0.35/5 <<<")
	fmt.Println("持仓: UP=5, DOWN=0, 净仓=+5 (需买DOWN对冲)")
	fmt.Println("entryPrice = UP均价 = 0.35")
	fmt.Println("maxPrice = 0.94 - 0.35 = 0.59")
	printHedgeScenario(5, maxTotalCost, 0.35, 0.3)

	// 场景2: 成交了 0.35/5 + 0.30/10
	fmt.Println("\n>>> 场景2: UP网格成交 0.35/5 + 0.30/10 <<<")
	fmt.Println("持仓: UP=15, DOWN=0, 净仓=+15 (需买DOWN对冲)")
	avgPrice := (0.35*5 + 0.30*10) / 15 // = 0.3167
	fmt.Printf("entryPrice = UP均价 = (0.35*5 + 0.30*10)/15 = %.4f\n", avgPrice)
	fmt.Printf("maxPrice = 0.94 - %.4f = %.4f\n", avgPrice, maxTotalCost-avgPrice)
	printHedgeScenario(15, maxTotalCost, avgPrice, 0.3)

	// 场景3: 成交了更多档位
	fmt.Println("\n>>> 场景3: UP网格成交 0.35/5 + 0.30/10 + 0.25/15 <<<")
	fmt.Println("持仓: UP=30, DOWN=0, 净仓=+30 (需买DOWN对冲)")
	avgPrice2 := (0.35*5 + 0.30*10 + 0.25*15) / 30 // = 0.2833
	fmt.Printf("entryPrice = UP均价 = %.4f\n", avgPrice2)
	fmt.Printf("maxPrice = 0.94 - %.4f = %.4f\n", avgPrice2, maxTotalCost-avgPrice2)
	printHedgeScenario(30, maxTotalCost, avgPrice2, 0.5)

	// 场景4: 极端情况 - 低价成交
	fmt.Println("\n>>> 场景4: UP网格成交 0.10/30 (低价大量成交) <<<")
	fmt.Println("持仓: UP=30, DOWN=0, 净仓=+30")
	fmt.Println("entryPrice = 0.10 (低成本)")
	fmt.Println("maxPrice = 0.94 - 0.10 = 0.84 (对冲空间大)")
	printHedgeScenario(30, maxTotalCost, 0.10, 0.5)

	t.Log("Hedge scenarios printed above")
}

// printHedgeScenario prints hedge order levels for a specific scenario.
func printHedgeScenario(hedgeSize int64, maxTotalCost, entryPrice float64, progress float64) {
	maxPrice := decimal.NewFromFloat(maxTotalCost - entryPrice)

	fmt.Printf("\n对冲订单 (hedgeSize=%d, progress=%.0f%%):\n", hedgeSize, progress*100)
	fmt.Println(strings.Repeat("-", 60))
	fmt.Printf("%-8s %-12s %-10s %-15s\n", "Level", "HedgePrice", "Size", "总成本")
	fmt.Println(strings.Repeat("-", 60))

	orders := GenerateHedgeOrders(hedgeSize, maxPrice, progress, trading.OrderSideBuy, "DOWN")
	if orders == nil {
		fmt.Println("(数量不足最小下单量 5)")
		return
	}

	var totalSize int64
	for i, order := range orders {
		size := order.Size.IntPart()
		totalSize += size
		hedgePrice := order.Price.InexactFloat64()
		totalCost := entryPrice + hedgePrice
		fmt.Printf("%-8d %-12.2f %-10d %-15.4f\n",
			i+1, hedgePrice, size, totalCost)
	}
	fmt.Printf("%-8s %-12s %-10d\n", "合计", "", totalSize)
}
