package pricing

import (
	"time"

	"github.com/shopspring/decimal"
)

// CalculateProgress 计算 Progress 值（多元线性回归）
//
// 模型公式: Progress = a₁·x₁ + a₂·x₂ + a₃·x₃ + a₄·x₄
//
// 参数:
//   - factors: 归一化后的因子值
//   - weights: 回归权重
//
// 返回值: [0, 1]，值越大表示越需要激进对冲（跟随市场价）
func CalculateProgress(factors ProgressFactors, weights ProgressWeights) float64 {
	progress := weights.Time*factors.Time +
		weights.Exposure*factors.Exposure +
		weights.Timeout*factors.Timeout +
		weights.Deviation*factors.Deviation

	// 限制在 [0, 1]，允许权重总和 > 1.0 导致的叠加
	return clamp(progress, 0, 1)
}

// CalculateAllFactors 计算所有因子（便捷函数）
//
// 参数:
//   - remaining: 剩余时间
//   - total: 总时间
//   - closeWindow: 收盘窗口
//   - netPosition: 净仓位
//   - singleSideGridSize: 单边铺单总量
//   - hedgeDuration: 对冲持续时间
//   - targetPrice: 目标价格
//   - marketPrice: 市场参考价
//   - config: Progress 配置
//
// 返回值: ProgressFactors 结构体
func CalculateAllFactors(
	remaining, total, closeWindow time.Duration,
	netPosition, singleSideGridSize int64,
	hedgeDuration time.Duration,
	targetPrice, marketPrice decimal.Decimal,
	config ProgressConfig,
) ProgressFactors {
	return ProgressFactors{
		Time:      CalculateTimeFactor(remaining, total, closeWindow),
		Exposure:  CalculateExposureFactor(netPosition, singleSideGridSize),
		Timeout:   CalculateTimeoutFactor(hedgeDuration, config.TimeoutFactor),
		Deviation: CalculateDeviationFactor(targetPrice, marketPrice, config.DeviationFactor),
	}
}

// CalculateProgressFromParams 从参数直接计算 Progress（端到端便捷函数）
//
// 参数: 同 CalculateAllFactors
//
// 返回值: Progress 值 [0, 1]
func CalculateProgressFromParams(
	remaining, total, closeWindow time.Duration,
	netPosition, singleSideGridSize int64,
	hedgeDuration time.Duration,
	targetPrice, marketPrice decimal.Decimal,
	config ProgressConfig,
) float64 {
	factors := CalculateAllFactors(
		remaining, total, closeWindow,
		netPosition, singleSideGridSize,
		hedgeDuration,
		targetPrice, marketPrice,
		config,
	)

	return CalculateProgress(factors, config.Weights)
}
