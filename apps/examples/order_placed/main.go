package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/polymarket/go-sdk/internal/trading"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
)

func main() {
	// 1. 加载配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2. 创建 SDK
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	sdkConfig := config.DefaultConfig()
	sdk, err := polymarket.NewSDK(ctx, sdkConfig, cfg.EOA.PrivateKey, cfg.EOA.SignatureType, &cfg.Builder)
	if err != nil {
		log.Fatalf("创建 SDK 失败: %v", err)
	}
	defer sdk.Close()

	fmt.Printf("钱包地址: %s\n", sdk.GetAddress())

	// 配置校验
	if cfg.EOA.Address != "" && !strings.EqualFold(cfg.EOA.Address, sdk.GetAddress()) {
		log.Fatalf("配置错误: eoa.address(%s) 与私钥派生地址(%s) 不一致", cfg.EOA.Address, sdk.GetAddress())
	}

	// 3. 查询所有活跃订单
	fmt.Println("\n=== 当前挂单情况 ===")

	orders, err := sdk.Trading.GetOpenOrders(ctx)
	if err != nil {
		log.Fatalf("查询订单失败: %v", err)
	}

	if len(orders) == 0 {
		fmt.Println("当前没有活跃挂单")
		return
	}

	fmt.Printf("活跃订单数量: %d\n\n", len(orders))

	// 打印表头
	fmt.Printf("%-8s %-8s %-10s %-12s %-12s %-10s\n",
		"Side", "Outcome", "Price", "Size", "Matched", "Status")
	fmt.Println(strings.Repeat("-", 70))

	// 打印每个订单
	for _, order := range orders {
		printOrder(order)
	}

	// 4. 按市场分组统计
	fmt.Println("\n=== 按市场分组统计 ===")
	marketOrders := groupByMarket(orders)
	for marketID, mOrders := range marketOrders {
		fmt.Printf("\n市场: %s\n", marketID)
		fmt.Printf("  订单数: %d\n", len(mOrders))

		// 统计买卖方向
		var buyCount, sellCount int
		for _, o := range mOrders {
			if o.Side == trading.OrderSideBuy {
				buyCount++
			} else {
				sellCount++
			}
		}
		fmt.Printf("  买单: %d, 卖单: %d\n", buyCount, sellCount)
	}
}

// printOrder 打印单个订单信息
func printOrder(order *trading.OrderQuery) {
	// 计算剩余数量
	remaining := order.GetRemainingSize()

	// Outcome 可能为空，显示 AssetID 后几位
	outcome := order.Outcome
	if outcome == "" {
		if len(order.AssetID) > 8 {
			outcome = "..." + order.AssetID[len(order.AssetID)-8:]
		} else {
			outcome = order.AssetID
		}
	}

	fmt.Printf("%-8s %-8s %-10s %-12s %-12s %-10s\n",
		order.Side,
		outcome,
		order.Price.String(),
		order.OriginalSize.String(),
		remaining.String(),
		order.Status)
}

// groupByMarket 按市场分组
func groupByMarket(orders []*trading.OrderQuery) map[string][]*trading.OrderQuery {
	result := make(map[string][]*trading.OrderQuery)
	for _, order := range orders {
		result[order.Market] = append(result[order.Market], order)
	}
	return result
}
