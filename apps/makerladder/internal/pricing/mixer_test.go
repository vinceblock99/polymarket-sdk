package pricing

import (
	"testing"

	tick2 "github.com/polymarket/go-sdk/pkg/tick"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func TestCalculateTargetPrice(t *testing.T) {
	tests := []struct {
		name        string
		entryPrice  string
		maxPrice    string
		profitRatio float64
		want        string
	}{
		{
			name:        "profitRatio = 0.3 (70% 利润空间)",
			entryPrice:  "0.30",
			maxPrice:    "0.60",
			profitRatio: 0.3,
			want:        "0.39", // 0.30 + (0.60-0.30)*0.3 = 0.39
		},
		{
			name:        "profitRatio = 0.5 (50% 利润空间)",
			entryPrice:  "0.30",
			maxPrice:    "0.60",
			profitRatio: 0.5,
			want:        "0.45", // 0.30 + (0.60-0.30)*0.5 = 0.45
		},
		{
			name:        "profitRatio = 0.0 (最大利润空间)",
			entryPrice:  "0.30",
			maxPrice:    "0.60",
			profitRatio: 0.0,
			want:        "0.30", // 0.30 + (0.60-0.30)*0.0 = 0.30
		},
		{
			name:        "profitRatio = 1.0 (无利润空间)",
			entryPrice:  "0.30",
			maxPrice:    "0.60",
			profitRatio: 1.0,
			want:        "0.60", // 0.30 + (0.60-0.30)*1.0 = 0.60
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entryPrice := decimal.RequireFromString(tt.entryPrice)
			maxPrice := decimal.RequireFromString(tt.maxPrice)
			want := decimal.RequireFromString(tt.want)

			got := CalculateTargetPrice(entryPrice, maxPrice, tt.profitRatio)
			assert.True(t, got.Equal(want), "TargetPrice 计算错误: got %s, want %s", got, want)
		})
	}
}

func TestCalculateMixedPrice(t *testing.T) {
	tests := []struct {
		name        string
		targetPrice string
		marketPrice string
		progress    float64
		want        string
	}{
		{
			name:        "Progress = 0 (100% 目标价)",
			targetPrice: "0.39",
			marketPrice: "0.88",
			progress:    0.0,
			want:        "0.39",
		},
		{
			name:        "Progress = 0.5 (50% 目标价 + 50% 市场价)",
			targetPrice: "0.39",
			marketPrice: "0.88",
			progress:    0.5,
			want:        "0.635", // 0.39*0.5 + 0.88*0.5 = 0.635
		},
		{
			name:        "Progress = 1.0 (100% 市场价)",
			targetPrice: "0.39",
			marketPrice: "0.88",
			progress:    1.0,
			want:        "0.88",
		},
		{
			name:        "Progress = 0.29 (文档示例)",
			targetPrice: "0.65",
			marketPrice: "0.70",
			progress:    0.29,
			want:        "0.6645", // 0.65*0.71 + 0.70*0.29 = 0.6645
		},
		{
			name:        "市场价无效时返回目标价",
			targetPrice: "0.39",
			marketPrice: "0.00",
			progress:    0.5,
			want:        "0.39",
		},
		{
			name:        "市场价为负时返回目标价",
			targetPrice: "0.39",
			marketPrice: "-0.10",
			progress:    0.5,
			want:        "0.39",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := MixedPriceInput{
				TargetPrice: decimal.RequireFromString(tt.targetPrice),
				MarketPrice: decimal.RequireFromString(tt.marketPrice),
				Progress:    tt.progress,
			}
			want := decimal.RequireFromString(tt.want)

			got := CalculateMixedPrice(input)
			assert.InDelta(t, want.InexactFloat64(), got.InexactFloat64(), 0.0001,
				"MixedPrice 计算错误: got %s, want %s", got, want)
		})
	}
}

func TestCalculateMixedPrice_NoCapping(t *testing.T) {
	// 测试极端情况：hedgePrice 超过 maxPrice，不应该被限制
	input := MixedPriceInput{
		TargetPrice: decimal.RequireFromString("0.389"),
		MarketPrice: decimal.RequireFromString("0.88"),
		Progress:    1.0,
	}

	got := CalculateMixedPrice(input)

	// hedgePrice = 0.88，即使超过 maxPrice (假设为 0.60)，也不应该被限制
	assert.True(t, got.Equal(decimal.RequireFromString("0.88")),
		"hedgePrice 不应该被 maxPrice 限制")
}

func TestCalculateMixedPrice_EdgeCases(t *testing.T) {
	tests := []struct {
		name        string
		targetPrice string
		marketPrice string
		progress    float64
		expectFunc  func(*testing.T, decimal.Decimal)
	}{
		{
			name:        "Progress 接近 0",
			targetPrice: "0.50",
			marketPrice: "0.80",
			progress:    0.001,
			expectFunc: func(t *testing.T, got decimal.Decimal) {
				// 应该非常接近 targetPrice
				assert.InDelta(t, 0.50, got.InexactFloat64(), 0.01)
			},
		},
		{
			name:        "Progress 接近 1",
			targetPrice: "0.50",
			marketPrice: "0.80",
			progress:    0.999,
			expectFunc: func(t *testing.T, got decimal.Decimal) {
				// 应该非常接近 marketPrice
				assert.InDelta(t, 0.80, got.InexactFloat64(), 0.01)
			},
		},
		{
			name:        "目标价高于市场价（不正常情况）",
			targetPrice: "0.90",
			marketPrice: "0.70",
			progress:    0.5,
			expectFunc: func(t *testing.T, got decimal.Decimal) {
				// 混合价应该在两者中间
				assert.InDelta(t, 0.80, got.InexactFloat64(), 0.01)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := MixedPriceInput{
				TargetPrice: decimal.RequireFromString(tt.targetPrice),
				MarketPrice: decimal.RequireFromString(tt.marketPrice),
				Progress:    tt.progress,
			}

			got := CalculateMixedPrice(input)
			tt.expectFunc(t, got)
		})
	}
}

func TestAlignToTick(t *testing.T) {
	tests := []struct {
		name     string
		price    string
		tick     string
		expected string
	}{
		{
			name:     "标准 tick 0.01 - 长小数",
			price:    "0.7199999999",
			tick:     "0.01",
			expected: "0.71",
		},
		{
			name:     "标准 tick 0.01 - 向下取整",
			price:    "0.7201",
			tick:     "0.01",
			expected: "0.72",
		},
		{
			name:     "标准 tick 0.01 - 刚好在边界",
			price:    "0.72",
			tick:     "0.01",
			expected: "0.72",
		},
		{
			name:     "tick 0.001 - 三位小数",
			price:    "0.7123456",
			tick:     "0.001",
			expected: "0.712",
		},
		{
			name:     "tick 0.1 - 一位小数",
			price:    "0.76",
			tick:     "0.1",
			expected: "0.7",
		},
		{
			name:     "tick 为零 - 返回原价格",
			price:    "0.7199999999",
			tick:     "0",
			expected: "0.7199999999",
		},
		{
			name:     "tick 为负 - 返回原价格",
			price:    "0.7199999999",
			tick:     "-0.01",
			expected: "0.7199999999",
		},
		{
			name:     "price 接近下一个 tick - 向下取整",
			price:    "0.7199",
			tick:     "0.01",
			expected: "0.71",
		},
		{
			name:     "price 精确对齐 - 不变",
			price:    "0.50",
			tick:     "0.01",
			expected: "0.50",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			price := decimal.RequireFromString(tt.price)
			tick := decimal.RequireFromString(tt.tick)
			expected := decimal.RequireFromString(tt.expected)

			got := tick2.AlignToTick(price, tick)

			assert.True(t, got.Equal(expected),
				"AlignToTick(%s, %s) = %s, want %s", tt.price, tt.tick, got, expected)
		})
	}
}
