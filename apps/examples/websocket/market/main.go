package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/polymarket/go-sdk/internal/websocket"
)

// BaseSlug 配置 - Bitcoin Up or Down 15m 市场
const (
	BaseSlug    = "btc-updown-15m-1769085900"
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

	// 2. 通过 BaseSlug 定位当前 15m 市场
	fmt.Println("=== 定位当前 Bitcoin Up or Down 15m 市场 ===")
	now := time.Now()
	fmt.Printf("当前时间: %s\n", now.Format(time.RFC3339))
	fmt.Printf("Base Slug: %s\n", BaseSlug)

	currentMarket, err := findCurrentMarketBySlug(ctx, sdk, BaseSlug, StepSeconds, now)
	if err != nil {
		log.Fatalf("定位当前市场失败: %v", err)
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

		// 获取 BBO
		if bbo, err := marketClient.GetBBO(tokenID); err == nil {
			fmt.Printf("BBO:\n")
			if bbo.BestBid != nil {
				fmt.Printf("  最优买价: %s @ %s\n", bbo.BestBid.Price, bbo.BestBid.Size)
			} else {
				fmt.Printf("  最优买价: (无)\n")
			}
			if bbo.BestAsk != nil {
				fmt.Printf("  最优卖价: %s @ %s\n", bbo.BestAsk.Price, bbo.BestAsk.Size)
			} else {
				fmt.Printf("  最优卖价: (无)\n")
			}
		} else {
			fmt.Printf("获取 BBO 失败: %v\n", err)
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

	// 7. 监听订单簿更新
	fmt.Println("\n=== 监听订单簿更新 (15秒) ===")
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

				// 每次更新后打印该 token 的 BBO
				if bbo, err := marketClient.GetBBO(update.TokenID); err == nil && bbo.BestBid != nil && bbo.BestAsk != nil {
					fmt.Printf("  BBO: %s / %s\n", bbo.BestBid.Price, bbo.BestAsk.Price)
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
	case <-time.After(15 * time.Second):
		fmt.Println("\n监听超时")
	}

	close(stopChan)

	// 8. 打印连接状态
	fmt.Println("\n=== 连接状态 ===")
	status := marketClient.GetConnectionStatus()
	for connID, state := range status {
		fmt.Printf("连接 %s: %s\n", connID, state.String())
	}

	fmt.Println("\n=== 测试完成 ===")
}

// ============================================================================
// BaseSlug 市场定位函数 (从 market_rotator 复制)
// ============================================================================

func findCurrentMarketBySlug(ctx context.Context, sdk *polymarket.SDK, baseSlug string, stepSeconds int64, now time.Time) (*market.Market, error) {
	base, err := sdk.Markets.GetMarketBySlug(ctx, baseSlug)
	if err != nil {
		return nil, fmt.Errorf("base slug not found: %w", err)
	}
	baseEnd, err := base.GetEndTime()
	if err != nil {
		return nil, fmt.Errorf("base end date invalid: %w", err)
	}

	baseEpoch, prefix, err := parseSlugEpoch(baseSlug)
	if err != nil {
		return nil, err
	}

	// 估算当前所在的 15m 段
	estimate := int64(0)
	if stepSeconds > 0 {
		estimate = (now.Unix() - baseEnd.Unix()) / stepSeconds
	}

	// 在估算附近做小范围探测，避免时间偏差
	offsets := []int64{estimate - 1, estimate, estimate + 1, estimate + 2}
	for _, off := range offsets {
		slug := fmt.Sprintf("%s%d", prefix, baseEpoch+(off*stepSeconds))
		m, err := sdk.Markets.GetMarketBySlug(ctx, slug)
		if err != nil {
			continue
		}
		start, end := getMarketWindow(m)
		if !start.IsZero() && !end.IsZero() && !now.Before(start) && now.Before(end) {
			return m, nil
		}
	}

	return nil, fmt.Errorf("current market not found for base slug %s", baseSlug)
}

func parseSlugEpoch(slug string) (int64, string, error) {
	if slug == "" {
		return 0, "", fmt.Errorf("slug is empty")
	}
	idx := strings.LastIndex(slug, "-")
	if idx <= 0 || idx == len(slug)-1 {
		return 0, "", fmt.Errorf("invalid slug: %s", slug)
	}
	prefix := slug[:idx+1]
	suffix := slug[idx+1:]
	epoch, err := strconv.ParseInt(suffix, 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("invalid slug suffix: %s", slug)
	}
	return epoch, prefix, nil
}

func getMarketWindow(m *market.Market) (time.Time, time.Time) {
	endDate, _ := m.GetEndTime()
	var startDate time.Time
	if m.EventStartTime != "" {
		if t, err := m.GetEventStartTime(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() {
		if t, err := m.GetStartTime(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() && !endDate.IsZero() {
		startDate = endDate.Add(-15 * time.Minute)
	}
	return startDate, endDate
}
