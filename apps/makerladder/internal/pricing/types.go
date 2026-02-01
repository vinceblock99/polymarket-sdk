package pricing

import (
	"time"

	"github.com/shopspring/decimal"
)

// ProgressFactors Progress 计算因子（归一化后，范围 [0, 1]）
type ProgressFactors struct {
	Time      float64 // x₁: 时间因子 - 市场时间进度
	Exposure  float64 // x₂: 敞口因子 - 净敞口比例
	Timeout   float64 // x₃: 超时因子 - 对冲超时程度
	Deviation float64 // x₄: 偏离因子 - 市场价偏离目标价程度
}

// ProgressWeights Progress 回归权重（可配置）
type ProgressWeights struct {
	Time      float64 // a₁: 时间因子权重
	Exposure  float64 // a₂: 敞口因子权重
	Timeout   float64 // a₃: 超时因子权重
	Deviation float64 // a₄: 偏离因子权重
}

// TimeoutFactorConfig 超时因子配置
type TimeoutFactorConfig struct {
	Threshold   time.Duration // 超时阈值（如 3 分钟）
	MaxOvertime time.Duration // 最大超时（如 5 分钟）
}

// DeviationFactorConfig 偏离因子配置
type DeviationFactorConfig struct {
	Threshold    float64 // 偏离阈值（如 0.15，即 15%）
	MaxDeviation float64 // 最大偏离（如 0.50，即 50%）
}

// ProgressConfig Progress 计算配置
type ProgressConfig struct {
	Weights         ProgressWeights       // 回归权重
	TimeoutFactor   TimeoutFactorConfig   // 超时因子配置
	DeviationFactor DeviationFactorConfig // 偏离因子配置
}

// MixedPriceInput 混合定价输入参数
type MixedPriceInput struct {
	TargetPrice decimal.Decimal // 目标价格（基于利润的期望买入价）
	MarketPrice decimal.Decimal // 市场参考价（Best Bid for Running, Best Ask for End）
	Progress    float64         // Progress 值 [0, 1]
}
