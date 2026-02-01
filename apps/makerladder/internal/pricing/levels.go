package pricing

import (
	"github.com/shopspring/decimal"
)

// OrderLevel 表示一个订单档位
type OrderLevel struct {
	Price  decimal.Decimal // 档位价格
	Size   int64           // 档位数量
	Weight float64         // 档位比例（调试用）
}

// OrderLevels 表示完整的订单档位列表
type OrderLevels []OrderLevel

// OrderLevelsInput 订单档位生成输入
type OrderLevelsInput struct {
	HedgeSize   int64           // 需要对冲的数量
	TargetPrice decimal.Decimal // 目标价格
	MarketPrice decimal.Decimal // 市场参考价（买一价）
	Progress    float64         // Progress 值 [0, 1]
}

// GenerateOrderLevels 生成订单档位
//
// 核心理念:
//   - 高价档（档位1）: 使用原始 hedgePrice (Progress × 1.00)，必须保证成交
//   - 中价档（档位2）: 价格略低 (Progress × 0.95)，尝试更好的成交价格
//   - 低价档（档位3）: 价格更低 (Progress × 0.90)，尝试利润空间
//
// 档位规则:
//   - hedgeSize > 25: 3档 (高 50% / 中 30% / 低 20%)
//   - 15 < hedgeSize ≤ 25: 2档 (高 66.7% / 中 33.3%)
//   - hedgeSize ≤ 15: 1档 (高 100%)
//
// Progress 自适应:
//   - Progress > 0.8: 取消低价档，集中高价成交
//   - 3档 → 2档 (高 70% / 中 30%)
//   - 2档 → 1档 (高 100%)
//
// 返回值: 订单档位列表，从高价到低价排序（levels[0] 是高价档）
func GenerateOrderLevels(input OrderLevelsInput) OrderLevels {
	// 1. 决定档位数量和比例
	levelCount, weights := decideLevelCountAndWeights(input.HedgeSize, input.Progress)

	// 2. 计算每档的数量
	sizes := calculateLevelSizes(input.HedgeSize, weights)

	// 3. 为每档生成价格（高价档 → 中价档 → 低价档）
	levels := make(OrderLevels, levelCount)
	progressMultipliers := getProgressMultipliers(levelCount)

	for i := 0; i < levelCount; i++ {
		adjustedProgress := clamp(input.Progress*progressMultipliers[i], 0, 1)
		price := CalculateMixedPrice(MixedPriceInput{
			TargetPrice: input.TargetPrice,
			MarketPrice: input.MarketPrice,
			Progress:    adjustedProgress,
		})

		levels[i] = OrderLevel{
			Price:  price,
			Size:   sizes[i],
			Weight: weights[i],
		}
	}

	return levels
}

// decideLevelCountAndWeights 决定档位数量和比例
//
// 返回值:
//   - levelCount: 档位数量
//   - weights: 每档比例（从高到低：高价档 / 中价档 / 低价档，总和为 1.0）
func decideLevelCountAndWeights(hedgeSize int64, progress float64) (int, []float64) {
	// 基础档位规则（从高到低）
	var baseLevelCount int
	var baseWeights []float64

	if hedgeSize > 25 {
		// 3档: 高 50% / 中 30% / 低 20%
		baseLevelCount = 3
		baseWeights = []float64{0.50, 0.30, 0.20}
	} else if hedgeSize > 15 {
		// 2档: 高 66.7% / 中 33.3%
		baseLevelCount = 2
		baseWeights = []float64{0.667, 0.333}
	} else {
		// 1档: 高 100%
		baseLevelCount = 1
		baseWeights = []float64{1.0}
	}

	// Progress 自适应: Progress > 0.8 时取消低价档
	if progress > 0.8 {
		if baseLevelCount == 3 {
			// 3档 → 2档: 取消低价档（20%），高价档从 50% 提升到 70%
			return 2, []float64{0.70, 0.30}
		} else if baseLevelCount == 2 {
			// 2档 → 1档: 只保留高价档
			return 1, []float64{1.0}
		}
		// baseLevelCount == 1 时不变
	}

	return baseLevelCount, baseWeights
}

// calculateLevelSizes 计算每档的数量
//
// 确保:
//   - 每档至少 5 size (如果总量允许)
//   - 总和等于 hedgeSize
//   - 尾差分配到第一档（高价档），保证成交档位获得最多数量
func calculateLevelSizes(hedgeSize int64, weights []float64) []int64 {
	levelCount := len(weights)
	sizes := make([]int64, levelCount)

	// 从第二档开始按比例分配
	var allocated int64
	for i := 1; i < levelCount; i++ {
		sizes[i] = int64(float64(hedgeSize) * weights[i])
		allocated += sizes[i]
	}

	// 第一档（高价档）分配剩余，包含尾差
	sizes[0] = hedgeSize - allocated

	return sizes
}

// getProgressMultipliers 获取每档的 Progress 调整系数
//
// 目的: 形成价格梯度，从高到低
//   - 高价档（档位1）: 系数 = 1.0，使用原始 hedgePrice (Progress × 1.0)
//   - 中价档（档位2）: 系数 = 0.95，价格略低
//   - 低价档（档位3）: 系数 = 0.90，价格更低
//
// 返回值: multipliers 数组（从高到低：高价 / 中价 / 低价）
func getProgressMultipliers(levelCount int) []float64 {
	switch levelCount {
	case 3:
		// 高 / 中 / 低
		return []float64{1.0, 0.95, 0.90}
	case 2:
		// 高 / 中
		return []float64{1.0, 0.95}
	case 1:
		// 单档：高价档
		return []float64{1.0}
	default:
		// 兜底：全部使用原始 Progress
		multipliers := make([]float64, levelCount)
		for i := range multipliers {
			multipliers[i] = 1.0
		}
		return multipliers
	}
}

// TotalSize 返回所有档位的总数量
func (levels OrderLevels) TotalSize() int64 {
	var total int64
	for _, level := range levels {
		total += level.Size
	}
	return total
}

// String 返回档位列表的字符串表示（调试用）
func (levels OrderLevels) String() string {
	if len(levels) == 0 {
		return "[]"
	}

	result := "["
	for i, level := range levels {
		if i > 0 {
			result += ", "
		}
		result += "{Price: " + level.Price.String() +
			", Size: " + decimal.NewFromInt(level.Size).String() +
			", Weight: " + decimal.NewFromFloat(level.Weight).StringFixed(3) + "}"
	}
	result += "]"
	return result
}
