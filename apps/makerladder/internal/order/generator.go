package order

import (
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

// ============================================================================
// 网格订单生成
// ============================================================================

// GenerateLadderOrders 根据配置的价格梯度生成网格订单
//
// 参数:
//   - levels: 梯度配置 (价格和数量)
//   - side: 订单方向 (BUY/SELL)
//   - tokenID: 交易的 token ID
//
// 返回:
//   - 订单请求列表
func GenerateLadderOrders(levels []config.LadderLevel, side trading.OrderSide, tokenID string) []*trading.CreateOrderRequest {
	orders := make([]*trading.CreateOrderRequest, 0, len(levels))
	for _, level := range levels {
		orders = append(orders, &trading.CreateOrderRequest{
			TokenID:  tokenID,
			Side:     side,
			Price:    decimal.NewFromFloat(level.Price),
			Size:     decimal.NewFromInt(level.Size),
			Type:     trading.OrderTypeGTC,
			PostOnly: true, // 网格订单使用 PostOnly 确保挂单
		})
	}
	return orders
}

// ============================================================================
// 对冲订单生成
// ============================================================================

// GenerateHedgeOrders 生成对冲订单
//
// 根据需要对冲的数量、最大价格和时间进度生成分档对冲订单
//
// 参数:
//   - hedgeSize: 需要对冲的数量
//   - maxPrice: 最大对冲价格 (MaxTotalCost - entryPrice)
//   - progress: 时间进度 0~1，越大价格越激进
//   - side: 订单方向 (BUY/SELL)
//   - tokenID: 交易的 token ID
//
// 价格策略:
//   - progress=0: 从 maxPrice*0.6 到 maxPrice*0.8 (保守)
//   - progress=1: 从 maxPrice*0.9 到 maxPrice (激进)
//
// 约束:
//   - 每单最少 5 shares (MinOrderSize)
//   - 价格为 0.01 的整数倍
//   - 最多 6 档 (MaxHedgeLevels)
//
// 返回:
//   - 订单请求列表，数量不足 MinOrderSize 时返回 nil
func GenerateHedgeOrders(hedgeSize int64, maxPrice decimal.Decimal, progress float64, side trading.OrderSide, tokenID string) []*trading.CreateOrderRequest {
	if hedgeSize < MinOrderSize {
		return nil // 数量不足最小下单量
	}

	// 限制 progress 在 [0, 1] 范围内
	if progress < 0 {
		progress = 0
	}
	if progress > 1 {
		progress = 1
	}

	// 计算档位数量：每档至少 MinOrderSize，最多 MaxHedgeLevels 档
	numLevels := int(hedgeSize / MinOrderSize)
	if numLevels > MaxHedgeLevels {
		numLevels = MaxHedgeLevels
	}
	if numLevels < 1 {
		numLevels = 1
	}

	// 分配每档数量
	sizes := distributeSize(hedgeSize, numLevels)

	// 计算价格区间
	// progress=0: 从 maxPrice*0.6 到 maxPrice*0.8 (保守)
	// progress=1: 从 maxPrice*0.9 到 maxPrice*1.0 (激进)
	minRatio := 0.6 + 0.3*progress // 0.6 -> 0.9
	maxRatio := 0.8 + 0.2*progress // 0.8 -> 1.0
	minPriceCalc := maxPrice.Mul(decimal.NewFromFloat(minRatio))
	maxPriceCalc := maxPrice.Mul(decimal.NewFromFloat(maxRatio))

	orders := make([]*trading.CreateOrderRequest, 0, numLevels)
	for i := 0; i < numLevels; i++ {
		// 计算该档价格 (从低到高)
		var price decimal.Decimal
		if numLevels == 1 {
			price = maxPriceCalc
		} else {
			ratio := float64(i) / float64(numLevels-1)
			price = minPriceCalc.Add(maxPriceCalc.Sub(minPriceCalc).Mul(decimal.NewFromFloat(ratio)))
		}

		// 价格取整到 0.01
		price = roundToStep(price, PriceStep)

		// 确保价格在有效范围内 [0.01, 0.99]
		if price.LessThan(decimal.NewFromFloat(PriceStep)) {
			price = decimal.NewFromFloat(PriceStep)
		}
		if price.GreaterThan(decimal.NewFromFloat(0.99)) {
			price = decimal.NewFromFloat(0.99)
		}

		orders = append(orders, &trading.CreateOrderRequest{
			TokenID:  tokenID,
			Side:     side,
			Price:    price,
			Size:     decimal.NewFromInt(sizes[i]),
			Type:     trading.OrderTypeGTC,
			PostOnly: false, // 对冲订单不使用 PostOnly，确保能立即成交
		})
	}
	return orders
}

// ============================================================================
// 辅助函数
// ============================================================================

// distributeSize 将总数量分配到多个档位
//
// 采用均匀分配策略，余数分配给前面的档位
// 确保每档至少 MinOrderSize
//
// 参数:
//   - total: 总数量
//   - numLevels: 档位数
//
// 注意: 调用方应确保 total >= numLevels * MinOrderSize
func distributeSize(total int64, numLevels int) []int64 {
	sizes := make([]int64, numLevels)
	baseSize := total / int64(numLevels)
	remainder := total % int64(numLevels)

	for i := 0; i < numLevels; i++ {
		sizes[i] = baseSize
		// 余数分配给前面的档位
		if int64(i) < remainder {
			sizes[i]++
		}
		// 防御性检查：确保每档至少 MinOrderSize
		// 注意: 由于 numLevels = total / MinOrderSize，正常情况下不会触发
		if sizes[i] < MinOrderSize {
			sizes[i] = MinOrderSize
		}
	}
	return sizes
}

// roundToStep 将价格取整到指定步长
//
// 例如: roundToStep(0.343, 0.01) = 0.34
func roundToStep(price decimal.Decimal, step float64) decimal.Decimal {
	stepDec := decimal.NewFromFloat(step)
	return price.Div(stepDec).Round(0).Mul(stepDec)
}
