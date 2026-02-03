package pricing

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// ============================================================================
// 订单档位类型
// ============================================================================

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
	HedgeSize   int64           // 需要对冲的数量（整数，简化档位计算）
	TargetPrice decimal.Decimal // 目标价格
	MarketPrice decimal.Decimal // 市场参考价（买一价）
	Progress    float64         // Progress 值 [0, 1]
	TickSize    decimal.Decimal // 价格最小变动单位（用于 tick 对齐）
}

// ============================================================================
// Progress 因子类型
// ============================================================================

// ProgressFactors Progress 计算因子（归一化后的计算结果，范围 [0, 1]）
type ProgressFactors struct {
	Time      float64 // x₁: 时间因子 - 市场时间进度
	Exposure  float64 // x₂: 敞口因子 - 净敞口比例
	Timeout   float64 // x₃: 超时因子 - 对冲超时程度
	Deviation float64 // x₄: 偏离因子 - 市场价偏离目标价程度
}

// ============================================================================
// Progress 配置类型
// ============================================================================

// ProgressWeights Progress 回归权重配置（可配置）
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

// ProgressConfig Progress 计算总配置
type ProgressConfig struct {
	Weights         ProgressWeights       // 回归权重配置
	TimeoutFactor   TimeoutFactorConfig   // 超时因子配置
	DeviationFactor DeviationFactorConfig // 偏离因子配置
}

// ============================================================================
// 定价输入类型
// ============================================================================

// MixedPriceInput 混合定价输入参数
type MixedPriceInput struct {
	TargetPrice decimal.Decimal // 目标价格（基于利润的期望买入价）
	MarketPrice decimal.Decimal // 市场参考价（Best Bid for Running, Best Ask for End）
	Progress    float64         // Progress 值 [0, 1]
}

// ============================================================================
// 工厂函数
// ============================================================================

// NewProgressConfig 创建并验证 ProgressConfig
//
// 参数:
//   - weights: Progress 回归权重配置
//   - timeoutThreshold: 超时阈值（如 3 分钟）
//   - timeoutMaxOvertime: 最大超时（如 5 分钟）
//   - deviationThreshold: 偏离阈值（如 0.15，即 15%）
//   - deviationMaxDeviation: 最大偏离（如 0.50，即 50%）
func NewProgressConfig(
	weights ProgressWeights,
	timeoutThreshold, timeoutMaxOvertime time.Duration,
	deviationThreshold, deviationMaxDeviation float64,
) (ProgressConfig, error) {
	cfg := ProgressConfig{
		Weights: weights,
		TimeoutFactor: TimeoutFactorConfig{
			Threshold:   timeoutThreshold,
			MaxOvertime: timeoutMaxOvertime,
		},
		DeviationFactor: DeviationFactorConfig{
			Threshold:    deviationThreshold,
			MaxDeviation: deviationMaxDeviation,
		},
	}

	// 验证配置
	if err := cfg.Validate(); err != nil {
		return ProgressConfig{}, err
	}

	return cfg, nil
}

// NewProgressConfigFromStrings 从字符串格式的超时配置创建 ProgressConfig
func NewProgressConfigFromStrings(
	timeWeight, exposureWeight, timeoutWeight, deviationWeight float64,
	timeoutThresholdStr, timeoutMaxOvertimeStr string,
	deviationThreshold, deviationMaxDeviation float64,
) (ProgressConfig, error) {
	// 解析超时阈值
	threshold, err := time.ParseDuration(timeoutThresholdStr)
	if err != nil {
		return ProgressConfig{}, fmt.Errorf("parse timeout threshold failed: %w", err)
	}

	// 解析最大超时
	maxOvertime, err := time.ParseDuration(timeoutMaxOvertimeStr)
	if err != nil {
		return ProgressConfig{}, fmt.Errorf("parse timeout max_overtime failed: %w", err)
	}

	// 构建 weights 并调用基础构造函数
	weights := ProgressWeights{
		Time:      timeWeight,
		Exposure:  exposureWeight,
		Timeout:   timeoutWeight,
		Deviation: deviationWeight,
	}
	return NewProgressConfig(weights, threshold, maxOvertime, deviationThreshold, deviationMaxDeviation)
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
