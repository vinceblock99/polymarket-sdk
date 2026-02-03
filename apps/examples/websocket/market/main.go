package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/polymarket/go-sdk/pkg/slug"
	"github.com/shopspring/decimal"
)

// SlugPrefix 配置 - Bitcoin Up or Down 15m 市场
const (
	SlugPrefix  = "btc-updown-15m-"
	StepSeconds = int64(900) // 15 分钟
)

// Market Channel WebSocket 测试
// 验证订阅市场及订单簿相关逻辑
func main() {
	fmt.Println("=== Market Channel WebSocket 测试 ===")
	fmt.Println("目标市场: Bitcoin Up or Down 15m")
	fmt.Println()

	// 1. 创建 SDK (公开 API，无需私钥)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	sdkConfig := config.DefaultConfig()
	sdk := polymarket.NewPublicSDK(sdkConfig)
	defer sdk.Close()

	// 2. 通过 SlugPrefix 计算当前 15m 市场
	fmt.Println("=== 定位当前 Bitcoin Up or Down 15m 市场 ===")
	now := time.Now()
	fmt.Printf("当前时间: %s\n", now.Format(time.RFC3339))
	fmt.Printf("Slug Prefix: %s\n", SlugPrefix)

	// 使用 slug 包计算当前市场 slug
	currentSlug := slug.CalculateCurrentSlug(SlugPrefix, StepSeconds)
	fmt.Printf("计算出的 Slug: %s\n", currentSlug)

	currentMarket, err := sdk.Markets.GetMarketBySlug(ctx, currentSlug)
	if err != nil {
		log.Fatalf("获取当前市场失败: %v", err)
	}

	tokenIDs := currentMarket.GetClobTokenIDs()
	if len(tokenIDs) < 2 {
		log.Fatal("市场没有足够的 token")
	}

	fmt.Printf("\n市场: %s\n", currentMarket.Question)
	fmt.Printf("Slug: %s\n", currentMarket.Slug)
	fmt.Printf("Condition ID: %s\n", currentMarket.ConditionID)
	fmt.Printf("Token IDs:\n")
	fmt.Printf("  [0] Up/YES:   %s\n", tokenIDs[0])
	fmt.Printf("  [1] Down/NO:  %s\n", tokenIDs[1])
	fmt.Println()

	// 3. 创建 Market Channel 客户端
	fmt.Println("=== 创建 Market Channel 客户端 ===")
	wsConfig := websocket.DefaultConfig()
	marketClient := websocket.NewMarketClient(wsConfig)
	defer marketClient.Close()

	// 4. 订阅两个 token (Up/Down 币对)
	fmt.Printf("订阅 Token IDs: %v\n", tokenIDs)
	if err := marketClient.Subscribe(tokenIDs); err != nil {
		log.Fatalf("订阅失败: %v", err)
	}
	fmt.Println("Market Channel 订阅成功")

	// 5. 等待两个订单簿都初始化完成
	fmt.Println("\n=== 等待订单簿初始化 ===")
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		allInitialized := true
		for _, tokenID := range tokenIDs {
			if !marketClient.IsInitialized(tokenID) {
				allInitialized = false
				break
			}
		}
		if allInitialized {
			fmt.Println("所有订单簿初始化完成!")
			break
		}
		time.Sleep(500 * time.Millisecond)
	}

	// 检查初始化状态
	for i, tokenID := range tokenIDs {
		label := "Up/YES"
		if i == 1 {
			label = "Down/NO"
		}
		if marketClient.IsInitialized(tokenID) {
			fmt.Printf("  [%s] 初始化完成\n", label)
		} else {
			fmt.Printf("  [%s] 初始化超时\n", label)
		}
	}

	// 6. 获取两个 token 的订单簿数据
	fmt.Println("\n=== 订单簿数据 ===")

	for i, tokenID := range tokenIDs {
		label := "Up/YES"
		if i == 1 {
			label = "Down/NO"
		}

		fmt.Printf("\n--- %s Token ---\n", label)

		if !marketClient.IsInitialized(tokenID) {
			fmt.Println("  (未初始化)")
			continue
		}

		// 获取最优买价和卖价
		fmt.Printf("最优买卖价:\n")
		if bestBid, err := marketClient.GetBestBid(tokenID); err == nil {
			fmt.Printf("  最优买价: %s @ %s\n", bestBid.Price, bestBid.Size)
		} else {
			fmt.Printf("  最优买价: (无)\n")
		}
		if bestAsk, err := marketClient.GetBestAsk(tokenID); err == nil {
			fmt.Printf("  最优卖价: %s @ %s\n", bestAsk.Price, bestAsk.Size)
		} else {
			fmt.Printf("  最优卖价: (无)\n")
		}

		// 获取中间价
		if mid, err := marketClient.GetMidPrice(tokenID); err == nil {
			fmt.Printf("中间价: %s\n", mid)
		}

		// 获取价差
		if spread, err := marketClient.GetSpread(tokenID); err == nil {
			fmt.Printf("价差: %s\n", spread)
		}

		// 获取深度
		fmt.Println("订单簿深度 (前3档):")
		if bids, asks, err := marketClient.GetDepth(tokenID, 3); err == nil {
			fmt.Println("  买单:")
			for j, bid := range bids {
				fmt.Printf("    [%d] %s @ %s\n", j+1, bid.Price, bid.Size)
			}
			fmt.Println("  卖单:")
			for j, ask := range asks {
				fmt.Printf("    [%d] %s @ %s\n", j+1, ask.Price, ask.Size)
			}
		}

		// 获取总量
		if totalBid, err := marketClient.GetTotalBidSize(tokenID); err == nil {
			fmt.Printf("买单总量: %s\n", totalBid)
		}
		if totalAsk, err := marketClient.GetTotalAskSize(tokenID); err == nil {
			fmt.Printf("卖单总量: %s\n", totalAsk)
		}
	}

	// 7. 测试高级功能 (策略相关)
	fmt.Println("\n=== 测试高级功能 (策略相关) ===")
	testAdvancedFeatures(marketClient, tokenIDs)

	// 8. 监听订单簿更新
	fmt.Println("\n=== 监听订单簿更新 (5秒) ===")
	updateChan := marketClient.Updates()
	stopChan := make(chan struct{})

	go func() {
		updateCount := 0
		for {
			select {
			case <-stopChan:
				return
			case update, ok := <-updateChan:
				if !ok {
					return
				}
				updateCount++

				// 判断是 Up 还是 Down token
				tokenLabel := "Up"
				if update.TokenID == tokenIDs[1] {
					tokenLabel = "Down"
				}

				fmt.Printf("[更新 #%d] Token=%s Event=%s Timestamp=%d\n",
					updateCount, tokenLabel, update.EventType, update.Timestamp)

				// 每次更新后打印该 token 的最优买卖价
				bestBid, errBid := marketClient.GetBestBid(update.TokenID)
				bestAsk, errAsk := marketClient.GetBestAsk(update.TokenID)
				if errBid == nil && errAsk == nil {
					fmt.Printf("  最优买卖价: %s / %s\n", bestBid.Price, bestAsk.Price)
				}
			}
		}
	}()

	// 等待退出信号或超时
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-sigChan:
		fmt.Println("\n收到退出信号")
	case <-time.After(5 * time.Second):
		fmt.Println("\n监听超时")
	}

	close(stopChan)

	// 9. 打印连接状态
	fmt.Println("\n=== 连接状态 ===")
	status := marketClient.GetConnectionStatus()
	for connID, state := range status {
		fmt.Printf("连接 %s: %s\n", connID, state.String())
	}

	fmt.Println("\n=== 测试完成 ===")
}

// ============================================================================
// 高级功能测试 (策略相关)
// ============================================================================

func testAdvancedFeatures(marketClient *websocket.MarketClient, tokenIDs []string) {
	for i, tokenID := range tokenIDs {
		label := "Up/YES"
		if i == 1 {
			label = "Down/NO"
		}

		fmt.Printf("\n--- %s Token 高级功能 ---\n", label)

		if !marketClient.IsInitialized(tokenID) {
			fmt.Println("  (未初始化，跳过)")
			continue
		}

		// 获取最优买卖价作为基准
		bestBid, errBid := marketClient.GetBestBid(tokenID)
		bestAsk, errAsk := marketClient.GetBestAsk(tokenID)
		if errBid != nil || errAsk != nil {
			fmt.Println("  (最优买卖价不可用，跳过)")
			continue
		}

		fmt.Printf("当前最优买卖价: %s / %s\n", bestBid.Price, bestAsk.Price)

		// 1. SimulateBuyAsks - 模拟吃单买入 100 个 token
		fmt.Println("\n[测试] SimulateBuyAsks - 模拟买入 100 个:")
		if result, err := marketClient.SimulateBuyAsks(tokenID, decimal.NewFromInt(100)); err == nil {
			fmt.Printf("  完全成交: %v\n", result.IsFullFill)
			fmt.Printf("  成交数量: %s\n", result.FilledSize)
			fmt.Printf("  总成本: %s USDC\n", result.TotalCost.Round(4))
			fmt.Printf("  加权平均价: %s\n", result.AvgPrice.Round(6))
			if !result.IsFullFill {
				fmt.Printf("  剩余数量: %s\n", result.RemainSize)
			}
			fmt.Printf("  吃单档位: %d 档\n", len(result.Orders))
		} else {
			fmt.Printf("  失败: %v\n", err)
		}

		// 2. ScanAsksBelow - 扫描价格低于 bestAsk * 1.05 的所有卖单
		fmt.Println("\n[测试] ScanAsksBelow - 扫描卖单 (价格 <= bestAsk * 1.05):")
		maxPrice := bestAsk.Price.Mul(decimal.NewFromFloat(1.05))
		if result, err := marketClient.ScanAsksBelow(tokenID, maxPrice); err == nil {
			fmt.Printf("  总数量: %s\n", result.TotalSize)
			fmt.Printf("  加权平均价: %s\n", result.AvgPrice.Round(6))
			fmt.Printf("  档位数: %d 档\n", len(result.Orders))
			if len(result.Orders) > 0 && len(result.Orders) <= 5 {
				fmt.Println("  详细档位:")
				for j, order := range result.Orders {
					fmt.Printf("    [%d] %s @ %s\n", j+1, order.Price, order.Size)
				}
			}
		} else {
			fmt.Printf("  失败: %v\n", err)
		}

		// 3. ScanBidsAbove - 扫描价格高于 bestBid * 0.95 的所有买单
		fmt.Println("\n[测试] ScanBidsAbove - 扫描买单 (价格 >= bestBid * 0.95):")
		minPrice := bestBid.Price.Mul(decimal.NewFromFloat(0.95))
		if result, err := marketClient.ScanBidsAbove(tokenID, minPrice); err == nil {
			fmt.Printf("  总数量: %s\n", result.TotalSize)
			fmt.Printf("  加权平均价: %s\n", result.AvgPrice.Round(6))
			fmt.Printf("  档位数: %d 档\n", len(result.Orders))
			if len(result.Orders) > 0 && len(result.Orders) <= 5 {
				fmt.Println("  详细档位:")
				for j, order := range result.Orders {
					fmt.Printf("    [%d] %s @ %s\n", j+1, order.Price, order.Size)
				}
			}
		} else {
			fmt.Printf("  失败: %v\n", err)
		}

		// 4. 价差分析
		fmt.Println("\n[分析] 价差和中间价:")
		if mid, err := marketClient.GetMidPrice(tokenID); err == nil {
			fmt.Printf("  中间价: %s\n", mid.Round(6))
		}
		if spread, err := marketClient.GetSpread(tokenID); err == nil {
			spreadPct := spread.Div(bestBid.Price).Mul(decimal.NewFromInt(100))
			fmt.Printf("  价差: %s (%.3f%%)\n", spread.Round(6), spreadPct.InexactFloat64())
		}
	}
}
