package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/shopspring/decimal"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/trading"
)

func main() {
	// 1. 加载配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2. 创建 SDK (使用 EOA 私钥)
	// 注意: Trading 模块的鉴权凭证(L2 API Key) 将由 L1 私钥自动衍生或创建，
	// 不需要使用 Relayer/Builder 的 API Key。
	sdkConfig := polymarket.DefaultConfig()
	sdkConfig.DisablePolygon = true
	sdk, err := polymarket.NewSDK(sdkConfig, cfg.EOA.PrivateKey)
	if err != nil {
		log.Fatalf("创建 SDK 失败: %v", err)
	}
	defer sdk.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	fmt.Printf("钱包地址: %s\n\n", sdk.GetAddress())

	// 3. 自动生成/获取 Trading 凭证
	fmt.Println("=== 初始化 Trading 凭证 ===")
	creds, err := sdk.Trading.CreateOrDeriveAPICredentials(ctx)
	if err != nil {
		log.Fatalf("获取 Trading 凭证失败: %v", err)
	}
	fmt.Printf("Trading API Key: %s\n", creds.APIKey)
	fmt.Printf("(此 Key 由 L1 私钥衍生，仅用于 CLOB 交易鉴权)\n\n")

	// 4. 查询余额
	fmt.Println("=== 查询 USDC 余额 ===")
	balance, err := sdk.Trading.GetCollateralBalance(ctx)
	if err != nil {
		log.Fatalf("查询余额失败: %v", err)
	}
	fmt.Printf("USDC 余额: %s\n", balance.Balance)
	fmt.Printf("USDC 授权: %s\n\n", balance.Allowance)

	// 5. 获取活跃市场
	fmt.Println("=== 获取市场用于交易 ===")
	markets, err := sdk.Markets.GetActiveMarkets(ctx, 1)
	if err != nil {
		log.Fatalf("获取市场失败: %v", err)
	}

	if len(markets) == 0 {
		log.Fatal("没有找到活跃市场")
	}

	market := markets[0]
	fmt.Printf("选择市场: %s\n", market.Question)

	tokenIDs := market.GetClobTokenIDs()
	if len(tokenIDs) < 2 {
		log.Fatal("市场没有足够的 token")
	}

	yesTokenID := tokenIDs[0]
	fmt.Printf("YES Token ID: %s\n\n", yesTokenID)

	// 6. 获取当前价格
	fmt.Println("=== 获取当前价格 ===")
	// 获取买价和卖价
	buyPrice, err := sdk.Trading.GetPrice(ctx, yesTokenID, trading.OrderSideBuy)
	if err != nil {
		log.Printf("获取买价失败: %v\n", err)
	} else {
		fmt.Printf("最佳买价: %s\n", buyPrice.Price)
	}

	sellPrice, err := sdk.Trading.GetPrice(ctx, yesTokenID, trading.OrderSideSell)
	if err != nil {
		log.Printf("获取卖价失败: %v\n", err)
	} else {
		fmt.Printf("最佳卖价: %s\n\n", sellPrice.Price)
	}

	// 7. 查询活跃订单
	fmt.Println("=== 查询活跃订单 ===")
	orders, err := sdk.Trading.GetOpenOrders(ctx)
	if err != nil {
		log.Printf("查询订单失败: %v\n", err)
	} else {
		fmt.Printf("活跃订单数量: %d\n", len(orders))
		for _, order := range orders {
			fmt.Printf("  - %s: %s @ %s (状态: %s)\n",
				order.Side, order.OriginalSize, order.Price, order.Status)
		}
	}
	fmt.Println()

	// 8. 创建订单测试 (极低价格买入，防止成交)
	fmt.Println("=== 创建订单测试 ===")

	// 获取 tick size，确保价格有效
	tickSize, err := sdk.Trading.GetTickSize(ctx, yesTokenID)
	if err != nil {
		log.Fatalf("获取 tick size 失败: %v", err)
	}
	fmt.Printf("Tick Size: %s\n", tickSize.TickSize)

	negRisk, err := sdk.Trading.GetNegRisk(ctx, yesTokenID)
	if err != nil {
		log.Fatalf("获取 NegRisk 失败: %v", err)
	}
	fmt.Printf("NegRisk: %t\n", negRisk)

	testPrice := decimal.NewFromFloat(0.01)
	minPrice := tickSize.TickSize
	maxPrice := decimal.NewFromInt(1).Sub(tickSize.TickSize)
	if testPrice.LessThan(minPrice) || testPrice.GreaterThan(maxPrice) {
		testPrice = minPrice
	}

	feeRate, err := sdk.Trading.GetFeeRateBps(ctx, yesTokenID)
	if err != nil {
		log.Fatalf("获取 fee rate 失败: %v", err)
	}
	fmt.Printf("Fee Rate (bps): %d\n", feeRate)

	orderReq := &trading.CreateOrderRequest{
		TokenID:    yesTokenID,
		Side:       trading.OrderSideBuy,
		Price:      testPrice,
		Size:       decimal.NewFromInt(10),
		Type:       trading.OrderTypeGTC,
		FeeRateBps: feeRate,
		Nonce:      "1",
		IsNegRisk:  negRisk,
		TickSize:   tickSize.TickSize,
	}

	fmt.Printf("准备创建订单:\n")
	fmt.Printf("  Token ID: %s\n", orderReq.TokenID)
	fmt.Printf("  方向: %s\n", orderReq.Side)
	fmt.Printf("  价格: %s\n", orderReq.Price)
	fmt.Printf("  数量: %s\n", orderReq.Size)
	fmt.Println()

	signedOrder, err := sdk.Trading.GetOrderSigner().CreateSignedOrder(orderReq)
	if err != nil {
		log.Fatalf("创建签名订单失败: %v", err)
	}
	debugReq := &trading.PostOrderRequest{
		Order:     signedOrder,
		Owner:     creds.APIKey,
		OrderType: trading.OrderTypeGTC,
	}
	if debugJSON, err := json.MarshalIndent(debugReq, "", "  "); err == nil {
		fmt.Println("=== POST /order JSON ===")
		fmt.Println(string(debugJSON))
		fmt.Println()
	}

	// 执行下单
	resp, err := sdk.Trading.CreateOrder(ctx, orderReq)
	if err != nil {
		log.Fatalf("创建订单失败: %v", err)
	}
	fmt.Printf("订单创建成功!\n")
	fmt.Printf("  Order ID: %s\n", resp.OrderID)
	fmt.Printf("  Status: %s\n", resp.Status)

	// 等待 1 秒
	time.Sleep(1 * time.Second)

	// 立即取消订单
	fmt.Println("正在取消订单...")
	if resp.OrderID != "" {
		err = sdk.Trading.CancelOrder(ctx, resp.OrderID)
		if err != nil {
			log.Printf("取消订单失败: %v", err)
		} else {
			fmt.Println("订单已成功取消")
		}
	}

	fmt.Println("\n测试完成!")
}
