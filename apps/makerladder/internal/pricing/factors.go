package pricing

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// CalculateTimeFactor 计算时间因子 x₁
//
// 物理含义: 市场从开始到收盘的时间进度
// 公式: x₁ = (effectiveTotal - effectiveRemaining) / effectiveTotal
//
// 参数:
//   - remaining: 剩余时间
//   - total: 总时间
//   - closeWindow: 收盘窗口（End 阶段不再对冲）
//
// 返回值: [0, 1]，值越大表示越接近收盘
func CalculateTimeFactor(remaining, total, closeWindow time.Duration) float64 {
	// 有效对冲时间 = 总时间 - 收盘窗口
	effectiveTotal := total - closeWindow
	effectiveRemaining := remaining - closeWindow

	// 边界处理
	if effectiveTotal <= 0 || effectiveRemaining <= 0 {
		return 1.0 // 没有有效对冲时间或已到收盘窗口
	}

	// 已过去的时间比例
	elapsed := effectiveTotal - effectiveRemaining
	x1 := float64(elapsed) / float64(effectiveTotal)

	return clamp(x1, 0, 1)
}

// CalculateExposureFactor 计算敞口因子 x₂
//
// 物理含义: 当前净敞口占单边铺单量的比例
// 公式: x₂ = abs(netPosition) / singleSideGridSize
//
// 参数:
//   - netPosition: 净仓位（正数表示持有 UP，负数表示持有 DOWN）
//   - singleSideGridSize: 单边铺单总量（UP 或 DOWN 一侧的总量）
//
// 返回值: [0, 1]，值越大表示风险敞口越大
func CalculateExposureFactor(netPosition int64, singleSideGridSize int64) float64 {
	if singleSideGridSize <= 0 {
		return 0.0 // 无铺单，无风险
	}

	x2 := float64(abs(netPosition)) / float64(singleSideGridSize)

	return clamp(x2, 0, 1)
}

// CalculateTimeoutFactor 计算超时因子 x₃
//
// 物理含义: 对冲单未成交的超时程度
// 公式:
//   - duration ≤ threshold: x₃ = 0
//   - duration > threshold: x₃ = (duration - threshold) / maxOvertime
//
// 参数:
//   - hedgeDuration: 对冲持续时间（从首次下对冲单到现在）
//   - config: 超时因子配置
//
// 返回值: [0, 1]，值越大表示超时越严重
func CalculateTimeoutFactor(hedgeDuration time.Duration, config TimeoutFactorConfig) float64 {
	// 未超过阈值，返回 0
	if hedgeDuration <= config.Threshold {
		return 0.0
	}

	// 超时时长
	overtime := hedgeDuration - config.Threshold

	// 归一化到 [0, 1]
	x3 := float64(overtime) / float64(config.MaxOvertime)

	return clamp(x3, 0, 1)
}

// CalculateDeviationFactor 计算偏离因子 x₄
//
// 物理含义: 市场价格高于目标价格的偏离程度
// 核心逻辑: 策略是 BUY，期望低价买入。当市场价 >> 目标价时，说明单边市场，需要提价跟随
//
// 公式:
//   - deviation = (marketPrice - targetPrice) / targetPrice
//   - deviation ≤ threshold: x₄ = 0
//   - deviation > threshold: x₄ = (deviation - threshold) / (maxDeviation - threshold)
//
// 参数:
//   - targetPrice: 目标价格（基于利润的期望买入价）
//   - marketPrice: 市场参考价（Best Bid for Running）
//   - config: 偏离因子配置
//
// 返回值: [0, 1]，值越大表示市场价偏离目标价越严重（单边市场）
func CalculateDeviationFactor(targetPrice, marketPrice decimal.Decimal, config DeviationFactorConfig) float64 {
	// 盘口不可用
	if marketPrice.IsZero() || marketPrice.IsNegative() {
		return 0.0
	}

	// 目标价无效
	if targetPrice.IsZero() || targetPrice.IsNegative() {
		return 0.0
	}

	// 计算偏离率 (市场价相对目标价的溢价比例)
	deviation := marketPrice.Sub(targetPrice).Div(targetPrice).InexactFloat64()

	// 偏离不大或市场价低于目标价，无需调整
	if deviation <= config.Threshold {
		return 0.0
	}

	// 市场价明显高于目标价，需要提价跟随
	overDeviation := deviation - config.Threshold
	maxOverDeviation := config.MaxDeviation - config.Threshold

	x4 := overDeviation / maxOverDeviation

	return clamp(x4, 0, 1)
}

// clamp 将值限制在 [min, max] 范围内
func clamp(val, min, max float64) float64 {
	if val < min {
		return min
	}
	if val > max {
		return max
	}
	return val
}

// abs 返回绝对值
func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// Validate 验证 ProgressConfig 配置是否合法
func (c *ProgressConfig) Validate() error {
	// 验证权重
	if c.Weights.Time < 0 || c.Weights.Exposure < 0 || c.Weights.Timeout < 0 || c.Weights.Deviation < 0 {
		return fmt.Errorf("progress weights must be non-negative")
	}

	// 验证超时因子配置
	if c.TimeoutFactor.Threshold <= 0 {
		return fmt.Errorf("timeout threshold must be positive")
	}
	if c.TimeoutFactor.MaxOvertime <= 0 {
		return fmt.Errorf("timeout max_overtime must be positive")
	}
	if c.TimeoutFactor.Threshold >= c.TimeoutFactor.MaxOvertime {
		return fmt.Errorf("timeout threshold must < max_overtime")
	}

	// 验证偏离因子配置
	if c.DeviationFactor.Threshold < 0 {
		return fmt.Errorf("deviation threshold must be non-negative")
	}
	if c.DeviationFactor.MaxDeviation <= 0 {
		return fmt.Errorf("deviation max_deviation must be positive")
	}
	if c.DeviationFactor.Threshold >= c.DeviationFactor.MaxDeviation {
		return fmt.Errorf("deviation threshold must < max_deviation")
	}

	return nil
}
