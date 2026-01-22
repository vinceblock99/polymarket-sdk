package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/shopspring/decimal"
)

// User Channel WebSocket 订单测试
// 验证下单撤单逻辑：
// 1. 启动 User Channel
// 2. 下低价 Maker 单
// 3. 收到 OrderQuery Message (type=PLACEMENT)
// 4. 撤单
// 5. 收到 OrderQuery Message (type=CANCELLATION)
func main() {
	fmt.Println("=== User Channel 订单测试 ===")
	fmt.Println()

	// 1. 加载配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2. 创建 SDK
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	sdkConfig := config.DefaultConfig()
	sdk, err := polymarket.NewSDK(ctx, sdkConfig, cfg.EOA.PrivateKey, cfg.EOA.SignatureType, &cfg.Builder)
	if err != nil {
		log.Fatalf("创建 SDK 失败: %v", err)
	}
	defer sdk.Close()

	fmt.Printf("钱包地址: %s\n", sdk.GetAddress())

	if cfg.EOA.Address != "" && !strings.EqualFold(cfg.EOA.Address, sdk.GetAddress()) {
		log.Fatalf("配置错误: 地址不一致")
	}

	// 3. 获取凭证和市场信息
	creds := sdk.Trading.GetCredentials()
	fmt.Printf("API Key: %s\n\n", creds.APIKey)

	markets, err := sdk.Markets.GetActiveMarkets(ctx, 1)
	if err != nil || len(markets) == 0 {
		log.Fatalf("获取市场失败: %v", err)
	}

	market := markets[0]
	tokenIDs := market.GetClobTokenIDs()
	if len(tokenIDs) < 2 {
		log.Fatal("市场没有足够的 token")
	}

	tokenID := tokenIDs[0]
	fmt.Printf("市场: %s\n", market.Question)
	fmt.Printf("Condition ID: %s\n", market.ConditionID)
	fmt.Printf("Token ID: %s\n\n", tokenID)

	// 4. 创建 User Channel 客户端
	fmt.Println("=== 创建 User Channel ===")
	wsConfig := websocket.DefaultConfig()
	userClient, err := websocket.NewUserClient(wsConfig, creds)
	if err != nil {
		log.Fatalf("创建 User Channel 失败: %v", err)
	}
	defer userClient.Close()

	if err := userClient.Subscribe([]string{market.ConditionID}); err != nil {
		log.Fatalf("订阅失败: %v", err)
	}
	fmt.Printf("订阅成功, 连接状态: %s\n", userClient.GetConnectionStatus())

	// 5. 设置验证变量
	var (
		mu                   sync.Mutex
		placementReceived    bool
		cancellationReceived bool
		placementOrderID     string
		cancellationOrderID  string
		// 延迟测量
		orderSentAt        time.Time
		placementRecvAt    time.Time
		cancelSentAt       time.Time
		cancellationRecvAt time.Time
	)

	// 6. 启动监听
	stopChan := make(chan struct{})
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		orderChan := userClient.OrderUpdates()

		for {
			select {
			case <-stopChan:
				return
			case order, ok := <-orderChan:
				if !ok {
					return
				}

				fmt.Printf("\n[ORDER] type=%s id=%s price=%s size=%s\n",
					order.Type, order.ID, order.Price, order.OriginalSize)

				mu.Lock()
				recvTime := time.Now()
				switch order.Type {
				case websocket.OrderActionPlacement:
					placementReceived = true
					placementOrderID = order.ID
					placementRecvAt = recvTime
					fmt.Println("  -> PLACEMENT 消息已收到")
				case websocket.OrderActionCancellation:
					cancellationReceived = true
					cancellationOrderID = order.ID
					cancellationRecvAt = recvTime
					fmt.Println("  -> CANCELLATION 消息已收到")
				}
				mu.Unlock()
			}
		}
	}()

	// 等待连接稳定
	time.Sleep(2 * time.Second)

	// 7. 获取交易参数
	tickSize, _ := sdk.Trading.GetTickSize(ctx, tokenID)
	negRisk, _ := sdk.Trading.GetNegRisk(ctx, tokenID)
	feeRate, _ := sdk.Trading.GetFeeRateBps(ctx, tokenID)

	// 8. 下单 (极低价格，确保不成交)
	fmt.Println("\n=== 下单测试 ===")
	testPrice := tickSize.TickSize // 最低价格

	orderReq := &trading.CreateOrderRequest{
		TokenID:    tokenID,
		Side:       trading.OrderSideBuy,
		Price:      testPrice,
		Size:       decimal.NewFromInt(10),
		Type:       trading.OrderTypeGTC,
		FeeRateBps: feeRate,
		Nonce:      "0",
		Funder:     cfg.ProxyWallet.Address,
		PostOnly:   true,
		IsNegRisk:  negRisk,
		TickSize:   tickSize.TickSize,
	}

	fmt.Printf("下单: %s %s @ %s\n", orderReq.Side, orderReq.Size, orderReq.Price)

	mu.Lock()
	orderSentAt = time.Now()
	mu.Unlock()

	resp, err := sdk.Trading.CreateOrder(ctx, orderReq)
	if err != nil {
		log.Fatalf("下单失败: %v", err)
	}
	fmt.Printf("下单成功! OrderID: %s\n", resp.OrderID)
	fmt.Printf("下单时间: %s\n", orderSentAt.Format("15:04:05.000"))

	// 9. 等待 PLACEMENT 消息
	fmt.Println("\n等待 PLACEMENT 消息...")
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := placementReceived
		mu.Unlock()
		if got {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	mu.Lock()
	if !placementReceived {
		fmt.Println("警告: 未收到 PLACEMENT 消息")
	} else {
		fmt.Printf("验证: PLACEMENT OrderID=%s\n", placementOrderID)
	}
	mu.Unlock()

	// 10. 撤单
	fmt.Println("\n=== 撤单测试 ===")

	mu.Lock()
	cancelSentAt = time.Now()
	mu.Unlock()

	cancelResp, err := sdk.Trading.CancelOrder(ctx, resp.OrderID)
	if err != nil {
		log.Printf("撤单失败: %v", err)
	} else {
		fmt.Printf("撤单成功! Canceled: %v\n", cancelResp.Canceled)
		fmt.Printf("撤单时间: %s\n", cancelSentAt.Format("15:04:05.000"))
	}

	// 11. 等待 CANCELLATION 消息
	fmt.Println("\n等待 CANCELLATION 消息...")
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := cancellationReceived
		mu.Unlock()
		if got {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	mu.Lock()
	if !cancellationReceived {
		fmt.Println("警告: 未收到 CANCELLATION 消息")
	} else {
		fmt.Printf("验证: CANCELLATION OrderID=%s\n", cancellationOrderID)
	}
	mu.Unlock()

	// 12. 测试结果
	close(stopChan)
	wg.Wait()

	fmt.Println("\n=== 测试结果 ===")
	mu.Lock()
	if placementReceived && cancellationReceived {
		fmt.Println("PASS: 成功收到 PLACEMENT 和 CANCELLATION 消息")
		if placementOrderID == resp.OrderID && cancellationOrderID == resp.OrderID {
			fmt.Println("PASS: OrderID 匹配")
		} else {
			fmt.Println("WARN: OrderID 不匹配")
		}
	} else {
		fmt.Println("FAIL: 消息接收不完整")
		fmt.Printf("  PLACEMENT: %v\n", placementReceived)
		fmt.Printf("  CANCELLATION: %v\n", cancellationReceived)
	}

	// 延迟统计
	fmt.Println("\n=== 延迟统计 ===")
	if placementReceived && !orderSentAt.IsZero() && !placementRecvAt.IsZero() {
		placementLatency := placementRecvAt.Sub(orderSentAt)
		fmt.Printf("下单 -> PLACEMENT 延迟: %v\n", placementLatency)
		fmt.Printf("  发送时间: %s\n", orderSentAt.Format("15:04:05.000"))
		fmt.Printf("  接收时间: %s\n", placementRecvAt.Format("15:04:05.000"))
	}
	if cancellationReceived && !cancelSentAt.IsZero() && !cancellationRecvAt.IsZero() {
		cancellationLatency := cancellationRecvAt.Sub(cancelSentAt)
		fmt.Printf("撤单 -> CANCELLATION 延迟: %v\n", cancellationLatency)
		fmt.Printf("  发送时间: %s\n", cancelSentAt.Format("15:04:05.000"))
		fmt.Printf("  接收时间: %s\n", cancellationRecvAt.Format("15:04:05.000"))
	}

	mu.Unlock()
}
