package pricing

import (
	"github.com/shopspring/decimal"
)

// CalculateMixedPrice 计算混合定价（Running 阶段）
//
// 公式: HedgePrice = TargetPrice × (1 - Progress) + MarketPrice × Progress
//
// 物理含义:
//   - Progress = 0: 100% 使用目标价格（低价买入，争取利润）
//   - Progress = 0.5: 50% 目标价 + 50% 市场价（平衡）
//   - Progress = 1: 100% 使用市场价格（跟随市场，确保成交）
//
// 参数:
//   - input: 混合定价输入参数（targetPrice, marketPrice, progress）
//
// 返回值: 对冲价格（不做 maxPrice 限制，允许成本超支）
func CalculateMixedPrice(input MixedPriceInput) decimal.Decimal {
	// 盘口不可用，使用目标价格
	if input.MarketPrice.IsZero() || input.MarketPrice.IsNegative() {
		return input.TargetPrice
	}

	// 混合定价
	// HedgePrice = TargetPrice × (1 - Progress) + MarketPrice × Progress
	targetWeight := 1.0 - input.Progress
	marketWeight := input.Progress

	targetPart := input.TargetPrice.Mul(decimal.NewFromFloat(targetWeight))
	marketPart := input.MarketPrice.Mul(decimal.NewFromFloat(marketWeight))

	hedgePrice := targetPart.Add(marketPart)

	// 注意: 不对 hedgePrice 做 maxPrice 限制
	// 极端情况下允许超出成本上限，接受成本超支以确保对冲成交，避免 panic sell
	return hedgePrice
}

// CalculateTargetPrice 计算目标价格（基于利润的期望买入价）
//
// 公式: targetPrice = entryPrice + (maxPrice - entryPrice) × profitRatio
//
// 参数:
//   - entryPrice: 已持有头寸的平均成本价
//   - maxPrice: 对冲价格上限（max_total_cost - entryPrice）
//   - profitRatio: 定价进度系数（越小利润空间越大，建议 0.3-0.5）
//
// 返回值: 目标价格
func CalculateTargetPrice(entryPrice, maxPrice decimal.Decimal, profitRatio float64) decimal.Decimal {
	priceRange := maxPrice.Sub(entryPrice)
	targetPrice := entryPrice.Add(priceRange.Mul(decimal.NewFromFloat(profitRatio)))
	return targetPrice
}
