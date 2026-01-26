package strategy

import (
	"testing"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

// ============================================================================
// Test: calcProgress - 进度计算
// ============================================================================

func TestCalcProgressLinear(t *testing.T) {
	total := 10 * time.Second
	remaining := 5 * time.Second
	closeWindow := 0 * time.Second
	progress := calcProgress("linear", remaining, total, closeWindow)
	if progress < 0.49 || progress > 0.51 {
		t.Fatalf("expected ~0.5, got %f", progress)
	}
}

func TestCalcProgressExponential(t *testing.T) {
	total := 10 * time.Second
	remaining := 5 * time.Second
	closeWindow := 0 * time.Second
	linear := calcProgress("linear", remaining, total, closeWindow)
	expo := calcProgress("exponential", remaining, total, closeWindow)
	if expo <= linear {
		t.Fatalf("expected exponential progress > linear, got %f <= %f", expo, linear)
	}
}

func TestCalcProgressWithCloseWindow(t *testing.T) {
	// 测试 closeWindow 参数的效果
	// 当 remaining = closeWindow 时，progress 应该 = 1
	total := 15 * time.Minute
	closeWindow := 2 * time.Minute

	tests := []struct {
		name      string
		remaining time.Duration
		wantMin   float64
		wantMax   float64
	}{
		{
			name:      "刚开始: remaining=15m, effectiveRemaining=13m",
			remaining: 15 * time.Minute,
			wantMin:   0.0,
			wantMax:   0.01,
		},
		{
			name:      "中间: remaining=8.5m, effectiveRemaining=6.5m",
			remaining: 8*time.Minute + 30*time.Second,
			wantMin:   0.49,
			wantMax:   0.51,
		},
		{
			name:      "接近收盘窗口: remaining=3m, effectiveRemaining=1m",
			remaining: 3 * time.Minute,
			wantMin:   0.90,
			wantMax:   0.95,
		},
		{
			name:      "到达收盘窗口边界: remaining=2m, effectiveRemaining=0",
			remaining: 2 * time.Minute,
			wantMin:   1.0,
			wantMax:   1.0,
		},
		{
			name:      "超过收盘窗口: remaining=1m (进入 EndGame)",
			remaining: 1 * time.Minute,
			wantMin:   1.0,
			wantMax:   1.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			progress := calcProgress("linear", tt.remaining, total, closeWindow)

			if progress < tt.wantMin || progress > tt.wantMax {
				t.Errorf("progress = %.4f, want [%.4f, %.4f]", progress, tt.wantMin, tt.wantMax)
			}

			t.Logf("remaining=%v, closeWindow=%v -> progress=%.4f",
				tt.remaining, closeWindow, progress)
		})
	}
}

// ============================================================================
// Test: hedgeParams - 对冲参数计算
// ============================================================================

func TestHedgeParams(t *testing.T) {
	tests := []struct {
		name           string
		upSize         int64
		downSize       int64
		upAvg          decimal.Decimal
		downAvg        decimal.Decimal
		maxPosSize     int64
		wantOutcome    string
		wantTokenID    string // "up" or "down"
		wantEntryPrice decimal.Decimal
		wantSize       int64
	}{
		{
			name:           "net>0 (多UP) → 买DOWN",
			upSize:         100,
			downSize:       60,
			upAvg:          decimal.NewFromFloat(0.32),
			downAvg:        decimal.NewFromFloat(0.30),
			maxPosSize:     0,
			wantOutcome:    "DOWN",
			wantTokenID:    "down",
			wantEntryPrice: decimal.NewFromFloat(0.32),
			wantSize:       40,
		},
		{
			name:           "net<0 (多DOWN) → 买UP",
			upSize:         30,
			downSize:       80,
			upAvg:          decimal.NewFromFloat(0.30),
			downAvg:        decimal.NewFromFloat(0.31),
			maxPosSize:     0,
			wantOutcome:    "UP",
			wantTokenID:    "up",
			wantEntryPrice: decimal.NewFromFloat(0.31),
			wantSize:       50,
		},
		{
			name:           "对冲数量受 maxPosSize 限制",
			upSize:         200,
			downSize:       50,
			upAvg:          decimal.NewFromFloat(0.33),
			downAvg:        decimal.NewFromFloat(0.28),
			maxPosSize:     100,
			wantOutcome:    "DOWN",
			wantTokenID:    "down",
			wantEntryPrice: decimal.NewFromFloat(0.33),
			wantSize:       100,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pos := position.NewTracker()
			if tt.upSize > 0 {
				pos.ApplyTrade("UP", "BUY", tt.upSize, tt.upAvg)
			}
			if tt.downSize > 0 {
				pos.ApplyTrade("DOWN", "BUY", tt.downSize, tt.downAvg)
			}

			market := &types.MarketInfo{
				UpTokenID:   "up-token-123",
				DownTokenID: "down-token-456",
			}

			h := &HedgeManager{
				cfg:      &config.HedgeConfig{MaxPositionSize: tt.maxPosSize},
				market:   market,
				position: pos,
			}

			net := pos.GetNetPosition()
			if net == 0 {
				t.Skip("net position is 0")
				return
			}

			tokenID, outcome, entryPrice, size := h.hedgeParams(net)

			if outcome != tt.wantOutcome {
				t.Errorf("outcome = %s, want %s", outcome, tt.wantOutcome)
			}

			wantToken := market.DownTokenID
			if tt.wantTokenID == "up" {
				wantToken = market.UpTokenID
			}
			if tokenID != wantToken {
				t.Errorf("tokenID = %s, want %s", tokenID, wantToken)
			}

			if !entryPrice.Equal(tt.wantEntryPrice) {
				t.Errorf("entryPrice = %s, want %s", entryPrice, tt.wantEntryPrice)
			}

			if size != tt.wantSize {
				t.Errorf("size = %d, want %d", size, tt.wantSize)
			}
		})
	}
}

// ============================================================================
// Test: maxPrice 计算
// ============================================================================

func TestMaxPriceCalculation(t *testing.T) {
	tests := []struct {
		name         string
		maxTotalCost float64
		entryPrice   decimal.Decimal
		wantMaxPrice decimal.Decimal
		wantError    bool
	}{
		{
			name:         "典型场景: 0.95 - 0.32 = 0.63",
			maxTotalCost: 0.95,
			entryPrice:   decimal.NewFromFloat(0.32),
			wantMaxPrice: decimal.NewFromFloat(0.63),
		},
		{
			name:         "精度场景: 0.95 - 0.327 = 0.62 (向下取整)",
			maxTotalCost: 0.95,
			entryPrice:   decimal.NewFromFloat(0.327),
			wantMaxPrice: decimal.NewFromFloat(0.62),
		},
		{
			name:         "边界场景: entryPrice >= maxTotalCost",
			maxTotalCost: 0.95,
			entryPrice:   decimal.NewFromFloat(0.96),
			wantMaxPrice: decimal.Zero,
			wantError:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			maxPrice := decimal.NewFromFloat(tt.maxTotalCost).Sub(tt.entryPrice)
			maxPrice = maxPrice.Mul(decimal.NewFromInt(100)).Floor().Div(decimal.NewFromInt(100))

			if tt.wantError {
				if maxPrice.GreaterThan(decimal.Zero) {
					t.Errorf("expected maxPrice <= 0, got %s", maxPrice)
				}
				return
			}

			if !maxPrice.Equal(tt.wantMaxPrice) {
				t.Errorf("maxPrice = %s, want %s", maxPrice, tt.wantMaxPrice)
			}

			t.Logf("maxTotalCost=%.2f, entryPrice=%s -> maxPrice=%s",
				tt.maxTotalCost, tt.entryPrice, maxPrice)
		})
	}
}

// ============================================================================
// Test: GenerateHedgeOrders - 对冲订单生成
// ============================================================================

func TestGenerateHedgeOrders(t *testing.T) {
	tests := []struct {
		name        string
		hedgeSize   int64
		maxPrice    decimal.Decimal
		progress    float64
		wantCount   int
		wantMinSize int64
	}{
		{
			name:        "小额对冲 (5 shares)",
			hedgeSize:   5,
			maxPrice:    decimal.NewFromFloat(0.50),
			progress:    0.5,
			wantCount:   1,
			wantMinSize: 5,
		},
		{
			name:        "中等对冲 (30 shares)",
			hedgeSize:   30,
			maxPrice:    decimal.NewFromFloat(0.50),
			progress:    0.5,
			wantCount:   6,
			wantMinSize: 5,
		},
		{
			name:        "大额对冲超过6档",
			hedgeSize:   100,
			maxPrice:    decimal.NewFromFloat(0.50),
			progress:    0.5,
			wantCount:   6,
			wantMinSize: 5,
		},
		{
			name:        "数量不足最小下单量",
			hedgeSize:   3,
			maxPrice:    decimal.NewFromFloat(0.50),
			progress:    0.5,
			wantCount:   0,
			wantMinSize: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orders := order.GenerateHedgeOrders(
				tt.hedgeSize,
				tt.maxPrice,
				tt.progress,
				trading.OrderSideBuy,
				"token-123",
			)

			if len(orders) != tt.wantCount {
				t.Errorf("order count = %d, want %d", len(orders), tt.wantCount)
				return
			}

			if len(orders) == 0 {
				return
			}

			// 检查每单大小
			var totalSize int64
			for i, o := range orders {
				size := o.Size.IntPart()
				if size < tt.wantMinSize {
					t.Errorf("order[%d] size = %d, want >= %d", i, size, tt.wantMinSize)
				}
				totalSize += size
			}

			// 验证价格是递增的
			for i := 1; i < len(orders); i++ {
				if orders[i].Price.LessThan(orders[i-1].Price) {
					t.Errorf("price not ascending: orders[%d]=%s < orders[%d]=%s",
						i, orders[i].Price, i-1, orders[i-1].Price)
				}
			}

			t.Logf("Orders generated: count=%d, totalSize=%d", len(orders), totalSize)
		})
	}
}

func TestHedgeOrderPriceRangeByProgress(t *testing.T) {
	maxPrice := decimal.NewFromFloat(0.50)

	tests := []struct {
		progress       float64
		wantMinPrcLow  float64
		wantMinPrcHigh float64
		wantMaxPrcLow  float64
		wantMaxPrcHigh float64
	}{
		{
			// progress=0: [0.6, 0.8] * maxPrice
			progress:       0.0,
			wantMinPrcLow:  0.28,
			wantMinPrcHigh: 0.32,
			wantMaxPrcLow:  0.38,
			wantMaxPrcHigh: 0.42,
		},
		{
			// progress=0.5: [0.75, 0.9] * maxPrice
			progress:       0.5,
			wantMinPrcLow:  0.36,
			wantMinPrcHigh: 0.40,
			wantMaxPrcLow:  0.43,
			wantMaxPrcHigh: 0.47,
		},
		{
			// progress=1: [0.9, 1.0] * maxPrice
			progress:       1.0,
			wantMinPrcLow:  0.43,
			wantMinPrcHigh: 0.47,
			wantMaxPrcLow:  0.48,
			wantMaxPrcHigh: 0.52,
		},
	}

	for _, tt := range tests {
		t.Run("progress="+decimal.NewFromFloat(tt.progress).String(), func(t *testing.T) {
			orders := order.GenerateHedgeOrders(30, maxPrice, tt.progress, trading.OrderSideBuy, "token")

			if len(orders) == 0 {
				t.Fatal("no orders generated")
			}

			firstPrice := orders[0].Price.InexactFloat64()
			lastPrice := orders[len(orders)-1].Price.InexactFloat64()

			if firstPrice < tt.wantMinPrcLow || firstPrice > tt.wantMinPrcHigh {
				t.Errorf("first price = %.4f, want [%.4f, %.4f]",
					firstPrice, tt.wantMinPrcLow, tt.wantMinPrcHigh)
			}

			if lastPrice < tt.wantMaxPrcLow || lastPrice > tt.wantMaxPrcHigh {
				t.Errorf("last price = %.4f, want [%.4f, %.4f]",
					lastPrice, tt.wantMaxPrcLow, tt.wantMaxPrcHigh)
			}

			t.Logf("progress=%.2f -> priceRange=[%.4f, %.4f]", tt.progress, firstPrice, lastPrice)
		})
	}
}

// ============================================================================
// Test: 验证测试
// ============================================================================

func TestHedgeOrdersNotPostOnly(t *testing.T) {
	orders := order.GenerateHedgeOrders(
		30,
		decimal.NewFromFloat(0.50),
		0.5,
		trading.OrderSideBuy,
		"token-123",
	)

	if len(orders) == 0 {
		t.Skip("no orders generated")
	}

	for i, o := range orders {
		if o.PostOnly {
			t.Errorf("order[%d] PostOnly=true, hedge orders should use PostOnly=false", i)
		}
	}
}

func TestHedgeOrdersTotalSizeConsistency(t *testing.T) {
	tests := []int64{5, 10, 15, 30, 50, 100}

	for _, hedgeSize := range tests {
		orders := order.GenerateHedgeOrders(
			hedgeSize,
			decimal.NewFromFloat(0.50),
			0.5,
			trading.OrderSideBuy,
			"token",
		)

		var totalSize int64
		for _, o := range orders {
			totalSize += o.Size.IntPart()
		}

		if totalSize != hedgeSize {
			t.Errorf("hedgeSize=%d: totalSize=%d (diff=%d)",
				hedgeSize, totalSize, totalSize-hedgeSize)
		}
	}
}

func TestHedgeThrottleLogic(t *testing.T) {
	retryInterval := 60 * time.Second

	tests := []struct {
		name           string
		hasHedge       bool
		timeSinceLast  time.Duration
		shouldThrottle bool
	}{
		{"无对冲单，不节流", false, 30 * time.Second, false},
		{"有对冲单，未到重试间隔，节流", true, 30 * time.Second, true},
		{"有对冲单，已到重试间隔，不节流", true, 90 * time.Second, false},
		{"有对冲单，刚好到达重试间隔边界，不节流", true, 60 * time.Second, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shouldThrottle := tt.hasHedge && tt.timeSinceLast < retryInterval

			if shouldThrottle != tt.shouldThrottle {
				t.Errorf("shouldThrottle = %v, want %v", shouldThrottle, tt.shouldThrottle)
			}
		})
	}
}

// ============================================================================
// Test: 综合场景 - 不同剩余时间的对冲订单
// ============================================================================

// TestHedgeOrdersAtDifferentRemainingTimes 测试不同剩余时间下的对冲订单
//
// 场景: UP 网格单成交了 3 个档位
//   - price: 0.30, size: 5  (成本: 1.50 USDC)
//   - price: 0.26, size: 7  (成本: 1.82 USDC)
//   - price: 0.22, size: 11 (成本: 2.42 USDC)
//
// 计算:
//   - 总成交: 5 + 7 + 11 = 23 shares
//   - 平均成本: (1.50 + 1.82 + 2.42) / 23 = 0.2496
//   - 净仓位: +23 (多UP) → 买 DOWN 对冲
//   - maxPrice = 0.99 - 0.2496 = 0.74 (向下取整到 0.01)
func TestHedgeOrdersAtDifferentRemainingTimes(t *testing.T) {
	// 网格成交配置
	filledLevels := []struct {
		price float64
		size  int64
	}{
		{0.30, 5},
		{0.26, 7},
		{0.22, 11},
	}

	// 计算总成交和平均成本
	var totalSize int64
	var totalCost float64
	for _, level := range filledLevels {
		totalSize += level.size
		totalCost += level.price * float64(level.size)
	}
	entryPrice := decimal.NewFromFloat(totalCost / float64(totalSize))

	t.Log("=== 网格成交情况 ===")
	for _, level := range filledLevels {
		cost := level.price * float64(level.size)
		t.Logf("  价格: %.2f, 数量: %d, 成本: %.2f USDC", level.price, level.size, cost)
	}
	t.Logf("\n总成交: %d shares", totalSize)
	t.Logf("总成本: %.2f USDC", totalCost)
	t.Logf("平均成本 (entryPrice): %s", entryPrice.Round(4))
	t.Logf("净仓位: +%d (多UP) → 需要买 DOWN 对冲", totalSize)

	// 对冲参数
	maxTotalCost := decimal.NewFromFloat(0.99)
	maxPrice := maxTotalCost.Sub(entryPrice)
	maxPrice = maxPrice.Mul(decimal.NewFromInt(100)).Floor().Div(decimal.NewFromInt(100))
	t.Logf("\nmaxTotalCost: %s", maxTotalCost)
	t.Logf("maxPrice = maxTotalCost - entryPrice = %s", maxPrice)

	// 市场时间参数
	total := 15 * time.Minute
	closeWindow := 2 * time.Minute

	t.Logf("\n市场总时长: %v", total)
	t.Logf("收盘窗口: %v", closeWindow)
	t.Logf("有效对冲时间: %v", total-closeWindow)

	// 测试不同剩余时间
	remainingTimes := []time.Duration{
		15 * time.Minute, // 市场刚开始
		13 * time.Minute, // 有效对冲时间刚开始
		10 * time.Minute, // 中间
		5 * time.Minute,  // 后半段
		3 * time.Minute,  // 接近收盘窗口
		2 * time.Minute,  // 收盘窗口边界
	}

	t.Log("\n=== 不同剩余时间的对冲订单 ===")
	t.Log("")

	for _, remaining := range remainingTimes {
		progress := calcProgress("exponential", remaining, total, closeWindow)

		t.Logf("--- remaining=%v, progress=%.4f ---", remaining, progress)

		orders := order.GenerateHedgeOrders(totalSize, maxPrice, progress, trading.OrderSideBuy, "DOWN-TOKEN")
		if orders == nil {
			t.Log("  (无订单生成)")
			continue
		}

		var minOrderPrice, maxOrderPrice decimal.Decimal
		for i, o := range orders {
			if i == 0 {
				minOrderPrice = o.Price
				maxOrderPrice = o.Price
			} else {
				if o.Price.LessThan(minOrderPrice) {
					minOrderPrice = o.Price
				}
				if o.Price.GreaterThan(maxOrderPrice) {
					maxOrderPrice = o.Price
				}
			}
			t.Logf("  订单[%d]: price=%s, size=%s", i, o.Price, o.Size)
		}
		t.Logf("  价格区间: [%s, %s]", minOrderPrice, maxOrderPrice)
		t.Logf("  总成本上限: entryPrice + maxOrderPrice = %s + %s = %s",
			entryPrice.Round(2), maxOrderPrice, entryPrice.Add(maxOrderPrice).Round(2))
		t.Log("")
	}
}
