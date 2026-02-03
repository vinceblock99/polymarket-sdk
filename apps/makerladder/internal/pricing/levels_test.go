package pricing

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func TestGenerateOrderLevels_ThreeLevels(t *testing.T) {
	// hedgeSize > 25，应该生成 3 档
	input := OrderLevelsInput{
		HedgeSize:   40,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.80"),
		Progress:    0.5, // Progress ≤ 0.8，使用 3 档
	}

	levels := GenerateOrderLevels(input)

	// 验证档位数量
	assert.Len(t, levels, 3, "应该生成 3 个档位")

	// 验证总数量
	assert.Equal(t, int64(40), levels.TotalSize(), "总数量应该等于 hedgeSize")

	// 验证数量分配（从高到低：高 50% / 中 30% / 低 20%）
	assert.Equal(t, int64(20), levels[0].Size, "第1档（高价）应为 50%") // 40 * 0.5 = 20
	assert.Equal(t, int64(12), levels[1].Size, "第2档（中价）应为 30%") // 40 * 0.3 = 12
	assert.Equal(t, int64(8), levels[2].Size, "第3档（低价）应为 20%")  // 40 * 0.2 = 8

	// 验证价格梯度（从高到低）
	assert.True(t, levels[0].Price.GreaterThan(levels[1].Price),
		"第1档（高价）应大于第2档（中价）")
	assert.True(t, levels[1].Price.GreaterThan(levels[2].Price),
		"第2档（中价）应大于第3档（低价）")

	// 验证价格在目标价和市场价之间
	for i, level := range levels {
		assert.True(t, level.Price.GreaterThanOrEqual(input.TargetPrice),
			"第%d档价格应 >= 目标价", i+1)
		assert.True(t, level.Price.LessThanOrEqual(input.MarketPrice),
			"第%d档价格应 <= 市场价", i+1)
	}
}

func TestGenerateOrderLevels_TwoLevels(t *testing.T) {
	// 15 < hedgeSize ≤ 25，应该生成 2 档
	input := OrderLevelsInput{
		HedgeSize:   20,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.80"),
		Progress:    0.5,
	}

	levels := GenerateOrderLevels(input)

	// 验证档位数量
	assert.Len(t, levels, 2, "应该生成 2 个档位")

	// 验证总数量
	assert.Equal(t, int64(20), levels.TotalSize(), "总数量应该等于 hedgeSize")

	// 验证数量分配（从高到低：高 66.7% / 中 33.3%）
	// 第2档: 20 * 0.333 = 6.66 → 6
	// 第1档: 20 - 6 = 14 (包含尾差)
	assert.Equal(t, int64(14), levels[0].Size, "第1档（高价）应约为 66.7%，含尾差")
	assert.Equal(t, int64(6), levels[1].Size, "第2档（中价）应约为 33.3%")

	// 验证价格梯度（从高到低）
	assert.True(t, levels[0].Price.GreaterThan(levels[1].Price),
		"第1档（高价）应大于第2档（中价）")
}

func TestGenerateOrderLevels_OneLevel(t *testing.T) {
	// hedgeSize ≤ 15，应该生成 1 档
	input := OrderLevelsInput{
		HedgeSize:   10,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.80"),
		Progress:    0.5,
	}

	levels := GenerateOrderLevels(input)

	// 验证档位数量
	assert.Len(t, levels, 1, "应该生成 1 个档位")

	// 验证总数量
	assert.Equal(t, int64(10), levels.TotalSize(), "总数量应该等于 hedgeSize")
	assert.Equal(t, int64(10), levels[0].Size, "单档数量应为 100%")
}

func TestGenerateOrderLevels_ProgressAdaptive_ThreeToTwo(t *testing.T) {
	// Progress > 0.8，3档 → 2档
	input := OrderLevelsInput{
		HedgeSize:   40,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.80"),
		Progress:    0.9, // > 0.8，触发自适应
	}

	levels := GenerateOrderLevels(input)

	// 验证档位数量（从 3 档降为 2 档）
	assert.Len(t, levels, 2, "Progress > 0.8 时，3档应降为 2档")

	// 验证总数量
	assert.Equal(t, int64(40), levels.TotalSize(), "总数量应该等于 hedgeSize")

	// 验证数量分配（从高到低：高 70% / 中 30%）
	assert.Equal(t, int64(28), levels[0].Size, "第1档（高价）应为 70%") // 40 * 0.7 = 28
	assert.Equal(t, int64(12), levels[1].Size, "第2档（中价）应为 30%") // 40 * 0.3 = 12

	// 验证价格梯度（从高到低）
	assert.True(t, levels[0].Price.GreaterThan(levels[1].Price),
		"第1档（高价）应大于第2档（中价）")
}

func TestGenerateOrderLevels_ProgressAdaptive_TwoToOne(t *testing.T) {
	// Progress > 0.8，2档 → 1档
	input := OrderLevelsInput{
		HedgeSize:   20,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.80"),
		Progress:    0.95, // > 0.8，触发自适应
	}

	levels := GenerateOrderLevels(input)

	// 验证档位数量（从 2 档降为 1 档）
	assert.Len(t, levels, 1, "Progress > 0.8 时，2档应降为 1档")

	// 验证总数量
	assert.Equal(t, int64(20), levels.TotalSize(), "总数量应该等于 hedgeSize")
	assert.Equal(t, int64(20), levels[0].Size, "单档数量应为 100%")

	// 验证价格（高 Progress 应接近市场价）
	// Progress = 0.95, multiplier = 1.0
	// hedgePrice ≈ 0.40 * 0.05 + 0.80 * 0.95 = 0.78
	assert.InDelta(t, 0.78, levels[0].Price.InexactFloat64(), 0.02,
		"高 Progress 时价格应接近市场价")
}

func TestGenerateOrderLevels_ProgressBoundary(t *testing.T) {
	tests := []struct {
		name      string
		hedgeSize int64
		progress  float64
		wantCount int
	}{
		{
			name:      "Progress = 0.8 (边界，不触发)",
			hedgeSize: 40,
			progress:  0.8,
			wantCount: 3, // 应该保持 3 档
		},
		{
			name:      "Progress = 0.801 (触发)",
			hedgeSize: 40,
			progress:  0.801,
			wantCount: 2, // 应该降为 2 档
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := OrderLevelsInput{
				HedgeSize:   tt.hedgeSize,
				TargetPrice: decimal.RequireFromString("0.40"),
				MarketPrice: decimal.RequireFromString("0.80"),
				Progress:    tt.progress,
			}

			levels := GenerateOrderLevels(input)
			assert.Len(t, levels, tt.wantCount)
		})
	}
}

func TestGenerateOrderLevels_PriceGradient(t *testing.T) {
	// 验证价格梯度机制：高价档使用原始 hedgePrice，中低价档递减
	input := OrderLevelsInput{
		HedgeSize:   40,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.80"),
		Progress:    0.5, // 50% 混合
	}

	levels := GenerateOrderLevels(input)

	// 理论计算：
	// 原始 hedgePrice = 0.40 * 0.5 + 0.80 * 0.5 = 0.60
	//
	// 高价档 (multiplier 1.0): Progress = 0.5 * 1.0 = 0.50
	//   price = 0.40 * 0.50 + 0.80 * 0.50 = 0.60
	//
	// 中价档 (multiplier 0.95): Progress = 0.5 * 0.95 = 0.475
	//   price = 0.40 * 0.525 + 0.80 * 0.475 = 0.21 + 0.38 = 0.59
	//
	// 低价档 (multiplier 0.90): Progress = 0.5 * 0.90 = 0.45
	//   price = 0.40 * 0.55 + 0.80 * 0.45 = 0.22 + 0.36 = 0.58

	assert.Len(t, levels, 3)

	// 验证价格梯度（从高到低）
	assert.InDelta(t, 0.60, levels[0].Price.InexactFloat64(), 0.01, "高价档")
	assert.InDelta(t, 0.59, levels[1].Price.InexactFloat64(), 0.01, "中价档")
	assert.InDelta(t, 0.58, levels[2].Price.InexactFloat64(), 0.01, "低价档")
}

func TestGenerateOrderLevels_EdgeCases(t *testing.T) {
	t.Run("目标价等于市场价", func(t *testing.T) {
		input := OrderLevelsInput{
			HedgeSize:   30,
			TargetPrice: decimal.RequireFromString("0.70"),
			MarketPrice: decimal.RequireFromString("0.70"),
			Progress:    0.5,
		}

		levels := GenerateOrderLevels(input)

		// 所有档位价格应该相同
		for _, level := range levels {
			assert.True(t, level.Price.Equal(decimal.RequireFromString("0.70")),
				"目标价=市场价时，所有档位价格应相同")
		}
	})

	t.Run("Progress = 0 (100% 目标价)", func(t *testing.T) {
		input := OrderLevelsInput{
			HedgeSize:   30,
			TargetPrice: decimal.RequireFromString("0.40"),
			MarketPrice: decimal.RequireFromString("0.80"),
			Progress:    0.0,
		}

		levels := GenerateOrderLevels(input)

		// 所有档位价格应该接近目标价（multiplier 会略有影响，但 Progress=0 时影响很小）
		for _, level := range levels {
			// Progress * multiplier 还是接近 0，所以价格应该接近目标价
			assert.InDelta(t, 0.40, level.Price.InexactFloat64(), 0.05,
				"Progress=0 时，价格应接近目标价")
		}
	})

	t.Run("Progress = 1.0 (100% 市场价)", func(t *testing.T) {
		input := OrderLevelsInput{
			HedgeSize:   30,
			TargetPrice: decimal.RequireFromString("0.40"),
			MarketPrice: decimal.RequireFromString("0.80"),
			Progress:    1.0,
		}

		levels := GenerateOrderLevels(input)

		// Progress = 1.0 > 0.8，会触发自适应，3档 → 2档
		assert.Len(t, levels, 2)

		// 2档的 multipliers 是 [1.0, 0.95]（从高到低）
		// 高价档: Progress * 1.0 = 1.0 → 0.80
		assert.InDelta(t, 0.80, levels[0].Price.InexactFloat64(), 0.01,
			"高价档应等于市场价")

		// 中价档: Progress * 0.95 = 0.95 → 0.40*0.05 + 0.80*0.95 = 0.02 + 0.76 = 0.78
		assert.InDelta(t, 0.78, levels[1].Price.InexactFloat64(), 0.01,
			"中价档即使 Progress=1.0 也会因 multiplier 而略低于市场价")
	})
}

func TestGenerateOrderLevels_SizeDistribution(t *testing.T) {
	// 验证不同 hedgeSize 下的数量分配（从高到低）
	tests := []struct {
		name      string
		hedgeSize int64
		progress  float64
		wantSizes []int64
	}{
		{
			name:      "40 size, 3档 (高50%/中30%/低20%)",
			hedgeSize: 40,
			progress:  0.5,
			wantSizes: []int64{20, 12, 8},
		},
		{
			name:      "30 size, 3档",
			hedgeSize: 30,
			progress:  0.5,
			wantSizes: []int64{15, 9, 6},
		},
		{
			name:      "20 size, 2档 (高66.7%/中33.3%)",
			hedgeSize: 20,
			progress:  0.5,
			wantSizes: []int64{14, 6}, // 中价档: 6.66→6, 高价档: 20-6=14 (含尾差)
		},
		{
			name:      "16 size, 2档",
			hedgeSize: 16,
			progress:  0.5,
			wantSizes: []int64{11, 5}, // 中价档: 5.328→5, 高价档: 16-5=11 (含尾差)
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := OrderLevelsInput{
				HedgeSize:   tt.hedgeSize,
				TargetPrice: decimal.RequireFromString("0.40"),
				MarketPrice: decimal.RequireFromString("0.80"),
				Progress:    tt.progress,
			}

			levels := GenerateOrderLevels(input)

			// 验证数量
			assert.Len(t, levels, len(tt.wantSizes))
			for i, wantSize := range tt.wantSizes {
				assert.Equal(t, wantSize, levels[i].Size,
					"第%d档数量不匹配", i+1)
			}

			// 验证总和
			assert.Equal(t, tt.hedgeSize, levels.TotalSize())
		})
	}
}
