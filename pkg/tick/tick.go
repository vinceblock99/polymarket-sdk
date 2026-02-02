package tick

import "github.com/shopspring/decimal"

// AlignToTick 将价格对齐到 tick（向下取整）
//
// 例如：
//   - price=0.7199999, tick=0.01 → 0.71
//   - price=0.7201, tick=0.01 → 0.72
//
// 向下取整的原因：
//   - 金融交易的保守原则
//   - 避免下单时价格超出预期
//   - 与交易所的 tick 对齐行为一致
//
// 当 tick 为零或负数时，返回原价格
func AlignToTick(price, tick decimal.Decimal) decimal.Decimal {
	if tick.IsZero() || tick.IsNegative() {
		return price // tick 无效，返回原价格
	}

	// 向下取整对齐：price = floor(price / tick) * tick
	return price.Div(tick).Floor().Mul(tick)
}
