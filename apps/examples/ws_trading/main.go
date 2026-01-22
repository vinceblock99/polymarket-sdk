package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/shopspring/decimal"
)

func main() {
	fmt.Println("=== User Channel WebSocket 测试 ===")
	fmt.Println()

	// 1. 加载配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2. 创建 SDK（自动获取 API 凭证）
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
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

	// 3. 获取 Trading 凭证（NewSDK 已自动获取）
	fmt.Println("\n=== Trading 凭证 ===")
	creds := sdk.Trading.GetCredentials()
	fmt.Printf("Trading API Key: %s\n", creds.APIKey)

	// 4. 获取市场信息
	fmt.Println("\n=== 获取市场信息 ===")
	markets, err := sdk.Markets.GetActiveMarkets(ctx, 1)
	if err != nil {
		log.Fatalf("获取市场失败: %v", err)
	}
	if len(markets) == 0 {
		log.Fatal("没有找到活跃市场")
	}

	market := markets[0]
	fmt.Printf("选择市场: %s\n", market.Question)
	fmt.Printf("Condition ID: %s\n", market.ConditionID)

	tokenIDs := market.GetClobTokenIDs()
	if len(tokenIDs) < 2 {
		log.Fatal("市场没有足够的 token")
	}
	yesTokenID := tokenIDs[0]
	fmt.Printf("YES Token ID: %s\n", yesTokenID)

	// 5. 创建 User Channel 客户端
	fmt.Println("\n=== 创建 User Channel 客户端 ===")
	wsConfig := websocket.DefaultConfig()
	userClient, err := websocket.NewUserClient(wsConfig, creds)
	if err != nil {
		log.Fatalf("创建 User Channel 客户端失败: %v", err)
	}
	defer userClient.Close()

	// 6. 订阅市场（使用 condition_id）
	if err := userClient.Subscribe([]string{market.ConditionID}); err != nil {
		log.Fatalf("订阅失败: %v", err)
	}
	fmt.Println("User Channel 订阅成功")
	fmt.Printf("连接状态: %s\n", userClient.GetConnectionStatus())

	// 7. 启动事件监听
	var wg sync.WaitGroup
	stopChan := make(chan struct{})

	// 用于验证的变量
	var (
		placementReceived    bool
		cancellationReceived bool
		placementMu          sync.Mutex
	)

	wg.Add(1)
	go func() {
		defer wg.Done()
		listenUserEvents(userClient, stopChan, &placementReceived, &cancellationReceived, &placementMu)
	}()

	// 等待连接稳定
	time.Sleep(2 * time.Second)

	// 8. 执行下单撤单测试
	fmt.Println("\n=== 执行下单撤单测试 ===")
	orderID := runPlacementCancellationTest(ctx, sdk, yesTokenID, cfg.ProxyWallet.Address)

	if orderID != "" {
		// 等待接收 WebSocket 消息
		fmt.Println("\n等待 WebSocket 消息...")
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			placementMu.Lock()
			gotPlacement := placementReceived
			gotCancellation := cancellationReceived
			placementMu.Unlock()

			if gotPlacement && gotCancellation {
				fmt.Println("\n验证成功: 收到了 PLACEMENT 和 CANCELLATION 消息")
				break
			}
			time.Sleep(500 * time.Millisecond)
		}

		placementMu.Lock()
		if !placementReceived {
			fmt.Println("\n警告: 未收到 PLACEMENT 消息")
		}
		if !cancellationReceived {
			fmt.Println("\n警告: 未收到 CANCELLATION 消息")
		}
		placementMu.Unlock()
	}

	// 9. 等待退出信号或超时
	fmt.Println("\n=== 测试完成 ===")
	fmt.Println("按 Ctrl+C 退出，或等待 10 秒自动退出...")

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-sigChan:
		fmt.Println("\n收到退出信号")
	case <-time.After(10 * time.Second):
		fmt.Println("\n超时退出")
	}

	close(stopChan)
	wg.Wait()

	fmt.Println("程序退出")
}

func listenUserEvents(client *websocket.UserClient, stopChan chan struct{},
	placementReceived, cancellationReceived *bool, mu *sync.Mutex) {

	orderChan := client.OrderUpdates()
	tradeChan := client.TradeUpdates()

	for {
		select {
		case <-stopChan:
			return
		case order, ok := <-orderChan:
			if !ok {
				return
			}
			fmt.Printf("\n[ORDER] type=%s id=%s price=%s size=%s market=%s\n",
				order.Type, order.ID, order.Price, order.OriginalSize, order.Market)

			mu.Lock()
			switch order.Type {
			case websocket.OrderActionPlacement:
				*placementReceived = true
				fmt.Println("  -> 收到 PLACEMENT 消息")
			case websocket.OrderActionCancellation:
				*cancellationReceived = true
				fmt.Println("  -> 收到 CANCELLATION 消息")
			case websocket.OrderActionUpdate:
				fmt.Println("  -> 收到 UPDATE 消息 (部分成交)")
			}
			mu.Unlock()

		case trade, ok := <-tradeChan:
			if !ok {
				return
			}
			fmt.Printf("\n[TRADE] status=%s id=%s price=%s size=%s side=%s market=%s\n",
				trade.Status, trade.ID, trade.Price, trade.Size, trade.Side, trade.Market)

			switch trade.Status {
			case websocket.TradeStatusMatched:
				fmt.Println("  -> 成交已匹配")
			case websocket.TradeStatusMined:
				fmt.Println("  -> 成交已上链")
			case websocket.TradeStatusConfirmed:
				fmt.Println("  -> 成交已确认")
			case websocket.TradeStatusFailed:
				fmt.Println("  -> 成交失败")
			}
		}
	}
}

func runPlacementCancellationTest(ctx context.Context, sdk *polymarket.SDK, tokenID, funder string) string {
	fmt.Println("测试流程: 下低价 Maker 单 -> 等待 PLACEMENT -> 撤单 -> 等待 CANCELLATION")

	// 获取 tick size
	tickSize, err := sdk.Trading.GetTickSize(ctx, tokenID)
	if err != nil {
		log.Printf("获取 tick size 失败: %v", err)
		return ""
	}
	fmt.Printf("Tick Size: %s\n", tickSize.TickSize)

	// 获取 NegRisk
	negRisk, err := sdk.Trading.GetNegRisk(ctx, tokenID)
	if err != nil {
		log.Printf("获取 NegRisk 失败: %v", err)
		return ""
	}

	// 获取 Fee Rate
	feeRate, err := sdk.Trading.GetFeeRateBps(ctx, tokenID)
	if err != nil {
		log.Printf("获取 fee rate 失败: %v", err)
		return ""
	}

	// 使用极低价格确保不会成交
	testPrice := tickSize.TickSize

	orderReq := &trading.CreateOrderRequest{
		TokenID:    tokenID,
		Side:       trading.OrderSideBuy,
		Price:      testPrice,
		Size:       decimal.NewFromInt(10),
		Type:       trading.OrderTypeGTC,
		FeeRateBps: feeRate,
		Nonce:      "0",
		Funder:     funder,
		PostOnly:   true,
		IsNegRisk:  negRisk,
		TickSize:   tickSize.TickSize,
	}

	fmt.Printf("\n下单参数:\n")
	fmt.Printf("  Token ID: %s\n", orderReq.TokenID)
	fmt.Printf("  方向: %s\n", orderReq.Side)
	fmt.Printf("  价格: %s (极低价格，确保不成交)\n", orderReq.Price)
	fmt.Printf("  数量: %s\n", orderReq.Size)
	fmt.Printf("  PostOnly: %v\n", orderReq.PostOnly)

	// 下单
	fmt.Println("\n正在下单...")
	resp, err := sdk.Trading.CreateOrder(ctx, orderReq)
	if err != nil {
		log.Printf("创建订单失败: %v", err)
		return ""
	}
	fmt.Printf("订单创建成功! Order ID: %s\n", resp.OrderID)

	// 等待 3 秒接收 PLACEMENT 消息
	fmt.Println("\n等待 PLACEMENT 消息 (3秒)...")
	time.Sleep(3 * time.Second)

	// 撤单
	fmt.Println("\n正在撤单...")
	cancelResp, cancelErr := sdk.Trading.CancelOrder(ctx, resp.OrderID)
	if cancelErr != nil {
		log.Printf("撤单失败: %v", cancelErr)
		return resp.OrderID
	}
	fmt.Printf("撤单成功! Canceled: %v\n", cancelResp.Canceled)

	// 等待 3 秒接收 CANCELLATION 消息
	fmt.Println("\n等待 CANCELLATION 消息 (3秒)...")
	time.Sleep(3 * time.Second)

	return resp.OrderID
}
