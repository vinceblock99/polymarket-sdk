package pricing_test

import (
	"fmt"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/pricing"
	"github.com/shopspring/decimal"
	"time"
)

// Example_pricingFlow 演示完整的定价流程
func Example_pricingFlow() {
	// 1. 配置 Progress 模型
	config := pricing.ProgressConfig{
		Weights: pricing.ProgressWeights{
			Time:      0.4,
			Exposure:  0.3,
			Timeout:   0.4,
			Deviation: 0.5,
		},
		TimeoutFactor: pricing.TimeoutFactorConfig{
			Threshold:   3 * time.Minute,
			MaxOvertime: 5 * time.Minute,
		},
		DeviationFactor: pricing.DeviationFactorConfig{
			Threshold:    0.15,
			MaxDeviation: 0.50,
		},
	}

	// 2. 市场状态参数
	remaining := 9 * time.Minute
	total := 15 * time.Minute
	closeWindow := 3 * time.Minute
	netPosition := int64(20)
	singleSideGridSize := int64(40)
	hedgeDuration := 5 * time.Minute

	// 3. 价格参数
	entryPrice := decimal.RequireFromString("0.30")
	maxPrice := decimal.RequireFromString("0.60")
	marketPrice := decimal.RequireFromString("0.70")
	profitRatio := 0.3

	// 4. 计算目标价格
	targetPrice := pricing.CalculateTargetPrice(entryPrice, maxPrice, profitRatio)

	// 5. 计算 Progress
	progress := pricing.CalculateProgressFromParams(
		remaining, total, closeWindow,
		netPosition, singleSideGridSize,
		hedgeDuration,
		targetPrice, marketPrice,
		config,
	)

	// 6. 生成订单档位
	hedgeSize := int64(40)
	levels := pricing.GenerateOrderLevels(pricing.OrderLevelsInput{
		HedgeSize:   hedgeSize,
		TargetPrice: targetPrice,
		MarketPrice: marketPrice,
		Progress:    progress,
	})

	// 输出结果
	fmt.Printf("目标价格: %s\n", targetPrice)
	fmt.Printf("Progress: %.2f\n", progress)
	fmt.Printf("档位数量: %d\n", len(levels))
	fmt.Println()

	for i, level := range levels {
		levelName := []string{"高价档", "中价档", "低价档"}
		if i < len(levelName) {
			fmt.Printf("档位%d (%s): 价格=%.4f, 数量=%d\n",
				i+1, levelName[i],
				level.Price.InexactFloat64(),
				level.Size)
		}
	}

	// Output:
	// 目标价格: 0.39
	// Progress: 1.00
	// 档位数量: 2
	//
	// 档位1 (高价档): 价格=0.7000, 数量=28
	// 档位2 (中价档): 价格=0.6845, 数量=12
}

// Example_normalMarket 演示震荡市场（Progress 低）
func Example_normalMarket() {
	input := pricing.OrderLevelsInput{
		HedgeSize:   40,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.80"),
		Progress:    0.5,
	}

	levels := pricing.GenerateOrderLevels(input)

	fmt.Printf("震荡市场 (Progress=%.2f)\n", input.Progress)
	fmt.Printf("档位数量: %d\n", len(levels))
	fmt.Println()

	for i, level := range levels {
		levelName := []string{"高价档", "中价档", "低价档"}[i]
		fmt.Printf("%s: 价格=%.4f, 数量=%d (%.0f%%)\n",
			levelName,
			level.Price.InexactFloat64(),
			level.Size,
			level.Weight*100)
	}

	// Output:
	// 震荡市场 (Progress=0.50)
	// 档位数量: 3
	//
	// 高价档: 价格=0.6000, 数量=20 (50%)
	// 中价档: 价格=0.5900, 数量=12 (30%)
	// 低价档: 价格=0.5800, 数量=8 (20%)
}

// Example_uniDirectionalMarket 演示单边市场（Progress 高）
func Example_uniDirectionalMarket() {
	input := pricing.OrderLevelsInput{
		HedgeSize:   40,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.88"),
		Progress:    0.95,
	}

	levels := pricing.GenerateOrderLevels(input)

	fmt.Printf("单边市场 (Progress=%.2f > 0.8)\n", input.Progress)
	fmt.Printf("档位数量: %d (取消低价档)\n", len(levels))
	fmt.Println()

	for i, level := range levels {
		levelName := []string{"高价档", "中价档"}[i]
		fmt.Printf("%s: 价格=%.4f, 数量=%d (%.0f%%)\n",
			levelName,
			level.Price.InexactFloat64(),
			level.Size,
			level.Weight*100)
	}

	// Output:
	// 单边市场 (Progress=0.95 > 0.8)
	// 档位数量: 2 (取消低价档)
	//
	// 高价档: 价格=0.8560, 数量=28 (70%)
	// 中价档: 价格=0.8332, 数量=12 (30%)
}

// Example_tailDifference 演示尾差分配
func Example_tailDifference() {
	input := pricing.OrderLevelsInput{
		HedgeSize:   20,
		TargetPrice: decimal.RequireFromString("0.40"),
		MarketPrice: decimal.RequireFromString("0.80"),
		Progress:    0.5,
	}

	levels := pricing.GenerateOrderLevels(input)

	fmt.Printf("尾差分配示例 (hedgeSize=%d)\n", input.HedgeSize)
	fmt.Printf("理论分配: 高66.7%%(13.34) / 中33.3%%(6.66)\n")
	fmt.Printf("实际分配: 高%d / 中%d\n", levels[0].Size, levels[1].Size)
	fmt.Printf("尾差 +%d 归高价档\n", levels[0].Size-13)

	// Output:
	// 尾差分配示例 (hedgeSize=20)
	// 理论分配: 高66.7%(13.34) / 中33.3%(6.66)
	// 实际分配: 高14 / 中6
	// 尾差 +1 归高价档
}
