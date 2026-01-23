package order

import (
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

// GenerateLadderOrders builds laddered order requests.
func GenerateLadderOrders(levels []config.LadderLevel, side trading.OrderSide, tokenID string) []*trading.CreateOrderRequest {
	orders := make([]*trading.CreateOrderRequest, 0, len(levels))
	for _, level := range levels {
		orders = append(orders, &trading.CreateOrderRequest{
			TokenID:  tokenID,
			Side:     side,
			Price:    decimal.NewFromFloat(level.Price),
			Size:     decimal.NewFromInt(level.Size),
			Type:     trading.OrderTypeGTC,
			PostOnly: true,
		})
	}
	return orders
}

const (
	// MinOrderSize is the minimum shares per order on Polymarket
	MinOrderSize = 5
	// MaxHedgeLevels is the maximum number of hedge price levels
	MaxHedgeLevels = 6
	// PriceStep is the minimum price increment (1 cent)
	PriceStep = 0.01
)

// GenerateHedgeOrders builds hedge orders based on position size, max price and time progress.
//
// 参数:
//   - hedgeSize: 需要对冲的数量
//   - maxPrice: 最大对冲价格 (MaxTotalCost - entryPrice)
//   - progress: 时间进度 0~1，越大价格越激进
//
// 约束:
//   - 每单最少 5 shares
//   - 价格为 0.01 的整数倍
//   - 最多 6 档
func GenerateHedgeOrders(hedgeSize int64, maxPrice decimal.Decimal, progress float64, side trading.OrderSide, tokenID string) []*trading.CreateOrderRequest {
	if hedgeSize < MinOrderSize {
		return nil // 数量不足最小下单量
	}

	if progress < 0 {
		progress = 0
	}
	if progress > 1 {
		progress = 1
	}

	// 计算档位数量：每档至少 5 shares，最多 6 档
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
	// progress=1: 从 maxPrice*0.9 到 maxPrice (激进)
	minRatio := 0.6 + 0.3*progress // 0.6 -> 0.9
	maxRatio := 0.8 + 0.2*progress // 0.8 -> 1.0
	minPrice := maxPrice.Mul(decimal.NewFromFloat(minRatio))
	maxPriceActual := maxPrice.Mul(decimal.NewFromFloat(maxRatio))

	orders := make([]*trading.CreateOrderRequest, 0, numLevels)
	for i := 0; i < numLevels; i++ {
		// 计算该档价格 (从低到高)
		var price decimal.Decimal
		if numLevels == 1 {
			price = maxPriceActual
		} else {
			ratio := float64(i) / float64(numLevels-1)
			price = minPrice.Add(maxPriceActual.Sub(minPrice).Mul(decimal.NewFromFloat(ratio)))
		}

		// 价格取整到 0.01
		price = roundToStep(price, PriceStep)

		// 确保价格在有效范围内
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

// distributeSize distributes total size across levels, ensuring each level has at least MinOrderSize.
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
		// 确保每档至少 MinOrderSize
		if sizes[i] < MinOrderSize {
			sizes[i] = MinOrderSize
		}
	}
	return sizes
}

// roundToStep rounds a price to the nearest step (e.g., 0.01).
func roundToStep(price decimal.Decimal, step float64) decimal.Decimal {
	stepDec := decimal.NewFromFloat(step)
	return price.Div(stepDec).Round(0).Mul(stepDec)
}
