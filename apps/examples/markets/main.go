package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
)

func main() {
	fmt.Println("=== Polymarket 市场数据 API 测试 ===")
	fmt.Println("（无需任何认证凭证）")
	fmt.Println("提示: 使用 -test-find 参数运行查找指定市场测试")
	fmt.Println()

	// 创建公开 SDK（推荐方式，统一入口）
	sdk := polymarket.NewPublicSDK(nil)
	defer sdk.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 1. 获取指定市场的开盘/收盘时间与已运行分钟数
	if err := printMarketTiming(ctx, sdk, "1183491"); err != nil {
		log.Printf("获取指定市场时间信息失败: %v", err)
	}

	// 1. 获取活跃市场
	fmt.Println("=== 1. 获取活跃市场 ===")
	activeMarkets, err := sdk.Markets.GetActiveMarkets(ctx, 5)
	if err != nil {
		log.Fatalf("获取活跃市场失败: %v", err)
	}

	fmt.Printf("找到 %d 个活跃市场:\n\n", len(activeMarkets))
	for i, market := range activeMarkets {
		fmt.Printf("%d. %s\n", i+1, market.Question)
		fmt.Printf("   市场 ID: %s\n", market.ID)
		fmt.Printf("   Slug: %s\n", market.Slug)
		fmt.Printf("   Volume: %s\n", market.Volume)
		fmt.Printf("   Liquidity: %s\n", market.Liquidity)
		fmt.Printf("   结束时间: %s\n", market.EndDate)

		// 获取 token IDs
		tokenIDs := market.GetClobTokenIDs()
		if len(tokenIDs) > 0 {
			fmt.Printf("   Token IDs: %v\n", tokenIDs)
		}

		// 获取 YES/NO token
		yesToken := market.GetYesToken()
		noToken := market.GetNoToken()
		if yesToken != nil && noToken != nil {
			fmt.Printf("   YES Token: %s\n", yesToken.TokenID)
			fmt.Printf("   NO Token: %s\n", noToken.TokenID)
		}

		if len(market.Outcomes) > 0 {
			fmt.Printf("   结果选项: %v\n", market.Outcomes)
		}
		fmt.Println()
	}

	// 2. Token IDs 展示
	if len(activeMarkets) > 0 {
		firstMarket := activeMarkets[0]
		fmt.Println("=== 2. Token IDs 详解 ===")
		fmt.Printf("市场: %s\n\n", firstMarket.Question)

		tokenIDs := firstMarket.GetClobTokenIDs()
		if len(tokenIDs) > 0 {
			// 解析 outcomes（JSON 数组格式，如 ["Yes", "No"]）
			var outcomes []string
			if firstMarket.Outcomes != "" {
				// 尝试解析 JSON 数组
				if err := json.Unmarshal([]byte(firstMarket.Outcomes), &outcomes); err != nil {
					// 如果不是 JSON，尝试逗号分隔
					for _, outcome := range splitString(firstMarket.Outcomes, ",") {
						outcomes = append(outcomes, trimSpace(outcome))
					}
				}
			}

			fmt.Printf("Token IDs (用于订单簿和交易):\n")
			for i, tokenID := range tokenIDs {
				if i >= 2 {
					break
				}
				outcome := "Unknown"
				if i < len(outcomes) {
					outcome = outcomes[i]
				}
				fmt.Printf("   [%d] %s\n", i+1, outcome)
				fmt.Printf("       Token: %s\n", tokenID)
			}
			fmt.Println()
			fmt.Println("💡 Token ID 用途:")
			fmt.Println("   • 订阅实时订单簿 (sdk.MarketChannel().Subscribe)")
			fmt.Println("   • 创建交易订单 (sdk.Trading.CreateOrder)")
			fmt.Println("   • 查询持仓和余额")
			fmt.Println()
		}
	}

	// WebSocket 订单簿测试
	if len(activeMarkets) > 0 {
		firstMarket := activeMarkets[0]
		fmt.Println("=== WebSocket 订单簿测试 ===")
		fmt.Printf("市场: %s\n", firstMarket.Question)
		fmt.Printf("端点: %s\n", config.WSEndpoint)

		tokenIDs := firstMarket.GetClobTokenIDs()
		if len(tokenIDs) > 0 {
			sdk.MarketChannel().Subscribe(tokenIDs)
			fmt.Println("⏳ 正在连接 WebSocket...")

			// 等待连接建立
			time.Sleep(5 * time.Second)

			bbo, err := sdk.MarketChannel().GetBBO(tokenIDs[0])
			if err == nil && bbo != nil && bbo.BestBid != nil && bbo.BestAsk != nil {
				fmt.Printf("✓ WebSocket 连接成功！\n")
				fmt.Printf("   Best Bid: %s @ %s\n", bbo.BestBid.Price, bbo.BestBid.Size)
				fmt.Printf("   Best Ask: %s @ %s\n", bbo.BestAsk.Price, bbo.BestAsk.Size)

				midPrice, _ := sdk.MarketChannel().GetMidPrice(tokenIDs[0])
				spread, _ := sdk.MarketChannel().GetSpread(tokenIDs[0])
				fmt.Printf("   Mid Price: %s\n", midPrice)
				fmt.Printf("   Spread: %s\n", spread)
			} else {
				fmt.Printf("⚠️  连接失败或暂无数据 (err: %v)\n", err)
			}
		}
		fmt.Println()
	}

	// 3. 获取精选市场
	fmt.Println("=== 3. 获取精选市场 ===")
	featuredMarkets, err := sdk.Markets.GetFeaturedMarkets(ctx, 5)
	if err != nil {
		log.Fatalf("获取精选市场失败: %v", err)
	}

	for i, market := range featuredMarkets {
		fmt.Printf("%d. %s (Volume: %s)\n", i+1, market.Question, market.Volume)
	}
	fmt.Println()

	// 4. 搜索市场
	fmt.Println("=== 4. 搜索市场: 'Bitcoin' ===")
	searchResults, err := sdk.Markets.SearchMarkets(ctx, "Bitcoin", 3)
	if err != nil {
		log.Fatalf("搜索市场失败: %v", err)
	}

	for i, market := range searchResults {
		fmt.Printf("%d. %s\n", i+1, market.Question)
	}
	fmt.Println()

	// 5. 获取单个市场详情
	if len(activeMarkets) > 0 {
		fmt.Println("=== 5. 获取市场详情 ===")
		market, err := sdk.Markets.GetMarketBySlug(ctx, activeMarkets[0].Slug)
		if err != nil {
			log.Fatalf("获取市场详情失败: %v", err)
		}

		fmt.Printf("Question: %s\n", market.Question)
		fmt.Printf("Description: %s\n", market.Description)
		fmt.Printf("End Date: %s\n", market.EndDateIso)
		fmt.Printf("NegRisk: %t\n", market.IsNegRisk())

		// 解析价格
		prices, err := market.GetOutcomePrices()
		if err == nil && len(prices) >= 2 {
			fmt.Printf("YES Price: %s\n", prices[0])
			fmt.Printf("NO Price: %s\n", prices[1])
		}
		fmt.Println()
	}

	// 6. 获取 NegRisk 市场
	fmt.Println("=== 6. 获取 NegRisk 市场 ===")
	negRiskMarkets, err := sdk.Markets.GetNegRiskMarkets(ctx, 3)
	if err != nil {
		log.Fatalf("获取 NegRisk 市场失败: %v", err)
	}

	for i, market := range negRiskMarkets {
		fmt.Printf("%d. [NegRisk] %s\n", i+1, market.Question)
	}

	fmt.Println()
	fmt.Println("✅ 市场数据 API 测试完成!")
	fmt.Println()
	fmt.Println("📝 API 认证说明:")
	fmt.Println("   • Market API: 无需任何认证 ✓")
	fmt.Println("   • marketChannel API: 无需任何认证 ✓")
	fmt.Println("   • Trading API: 需要 L1 私钥衍生的 Trading API Key")
	fmt.Println("   • Polygon Gasless: 需要从网站获取 Builder API Key")
}

func printMarketTiming(ctx context.Context, sdk *polymarket.SDK, marketID string) error {
	fmt.Println("=== 0. 指定市场时间信息 ===")
	market, err := sdk.Markets.GetMarket(ctx, marketID)
	if err != nil {
		return fmt.Errorf("获取市场失败: %w", err)
	}

	endDate, err := market.GetEndTime()
	if err != nil {
		return fmt.Errorf("解析收盘时间失败: %w", err)
	}

	var startDate time.Time
	if market.EventStartTime != "" {
		if t, err := market.GetEventStartTime(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() {
		if t, err := market.GetStartTime(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() {
		startDate = endDate.Add(-15 * time.Minute)
	}

	now := time.Now()
	elapsed := now.Sub(startDate)
	if elapsed < 0 {
		elapsed = 0
	}
	if now.After(endDate) {
		elapsed = endDate.Sub(startDate)
	}

	fmt.Printf("市场: %s\n", market.Question)
	fmt.Printf("Market ID: %s\n", market.ID)
	fmt.Printf("开盘时间: %s\n", startDate.Format(time.RFC3339))
	fmt.Printf("收盘时间: %s\n", endDate.Format(time.RFC3339))
	fmt.Printf("已运行: %.2f 分钟\n\n", elapsed.Minutes())
	return nil
}

// splitString 简单的字符串分割（避免引入 strings 包）
func splitString(s, sep string) []string {
	if s == "" {
		return nil
	}
	var result []string
	start := 0
	for i := 0; i < len(s); i++ {
		if i+len(sep) <= len(s) && s[i:i+len(sep)] == sep {
			result = append(result, s[start:i])
			start = i + len(sep)
			i += len(sep) - 1
		}
	}
	result = append(result, s[start:])
	return result
}

// trimSpace 简单的空格裁剪
func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}
