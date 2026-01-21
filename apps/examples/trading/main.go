package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
)

func main() {
	// 1. 加载配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2. 创建 SDK (使用 EOA 私钥)
	// 注意: Trading 模块的鉴权凭证(L2 API Key) 将由 L1 私钥自动衍生或创建，
	sdkConfig := config.DefaultConfig()
	sdk, err := polymarket.NewSDK(sdkConfig, cfg.EOA.PrivateKey, cfg.EOA.SignatureType, &cfg.Builder)
	if err != nil {
		log.Fatalf("创建 SDK 失败: %v", err)
	}
	defer sdk.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	fmt.Printf("钱包地址: %s\n\n", sdk.GetAddress())

	// 配置校验
	if cfg.EOA.Address != "" && !strings.EqualFold(cfg.EOA.Address, sdk.GetAddress()) {
		log.Fatalf("配置错误: eoa.address(%s) 与私钥派生地址(%s) 不一致", cfg.EOA.Address, sdk.GetAddress())
	}

	// 3. 自动生成/获取 Trading 凭证
	fmt.Println("=== 初始化 Trading 凭证 ===")
	creds, err := sdk.Trading.CreateOrDeriveAPICredentials(ctx)
	if err != nil {
		log.Fatalf("获取 Trading 凭证失败: %v", err)
	}
	fmt.Printf("Trading API Key: %s\n", creds.APIKey)
	fmt.Printf("(此 Key 由 L1 私钥衍生，仅用于 CLOB 交易鉴权)\n\n")

	// 4. 查询 Proxy Wallet 余额（用于 Proxy Wallet 下单）
	proxyAddress := common.HexToAddress(cfg.ProxyWallet.Address)
	fmt.Printf("Proxy Wallet 地址: %s\n", proxyAddress.Hex())

	var proxyBalance *big.Int
	proxyBalance, err = sdk.Polygon.GetUSDCBalance(proxyAddress)
	if err != nil {
		log.Printf("查询 Proxy Wallet USDC 余额失败: %v", err)
		proxyBalance = big.NewInt(0)
	} else {
		fmt.Printf("Proxy Wallet USDC 余额: %s\n", decimal.NewFromBigInt(proxyBalance, -6))
	}
	fmt.Println()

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
			fmt.Printf("  - %s: %s @ %s (状态: %s, OrderID: %s)\n",
				order.Side, order.OriginalSize, order.Price, order.Status, order.ID)
		}
	}
	fmt.Println()

	// 7.5 查询历史交易记录
	fmt.Println("=== 查询历史交易记录 ===")
	trades, err := sdk.Trading.GetTrades(ctx, nil, 5)
	if err != nil {
		log.Printf("查询历史交易失败: %v\n", err)
	} else {
		fmt.Printf("最近交易记录数量: %d\n", len(trades))
		if len(trades) > 0 {
			for i, trade := range trades {
				fmt.Printf("\n交易 #%d:\n", i+1)
				fmt.Printf("  交易ID: %s\n", trade.ID)
				fmt.Printf("  市场: %s\n", trade.Market)
				fmt.Printf("  方向: %s\n", trade.Side)       // "BUY" 或 "SELL"
				fmt.Printf("  结果: %s\n", trade.Outcome)    // "Up" 或 "Down"
				fmt.Printf("  价格: %s\n", trade.Price)      // 字符串格式
				fmt.Printf("  数量: %s\n", trade.Size)       // 字符串格式
				fmt.Printf("  角色: %s\n", trade.TraderSide) // "MAKER" 或 "TAKER"
				fmt.Printf("  状态: %s\n", trade.Status)     // "MINED", "CONFIRMED"
				fmt.Printf("  费率: %s bps\n", trade.FeeRateBps)
				if trade.TakerOrderID != "" {
					fmt.Printf("  Taker 订单ID: %s\n", trade.TakerOrderID)
				}
				if trade.TransactionHash != "" {
					fmt.Printf("  交易哈希: %s\n", trade.TransactionHash)
				}
				if len(trade.MakerOrders) > 0 {
					fmt.Printf("  匹配 %d 个 Maker 订单\n", len(trade.MakerOrders))
				}
			}
		} else {
			fmt.Println("  (暂无交易记录)")
		}
	}
	fmt.Println()

	// 8. 创建订单测试 (PostOnly + 极低价格买入，防止成交)
	fmt.Println("=== 创建订单测试 (PostOnly) ===")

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

	// 使用 Tick Size 作为价格（通常是允许的最小值），确保不成交
	testPrice := tickSize.TickSize

	// 再次检查价格范围
	minPrice := tickSize.TickSize
	maxPrice := decimal.NewFromInt(1).Sub(tickSize.TickSize)
	if testPrice.LessThan(minPrice) {
		testPrice = minPrice
	}
	if testPrice.GreaterThan(maxPrice) {
		testPrice = maxPrice // 理论上不应该发生，除非 TickSize > 0.5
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
		Type:       trading.OrderTypeGTC, // PostOnly 必须配合 GTC/GTD
		FeeRateBps: feeRate,
		Nonce:      "0",
		Funder:     cfg.ProxyWallet.Address,
		PostOnly:   true, // 开启 PostOnly 防止 taker 成交
		IsNegRisk:  negRisk,
		TickSize:   tickSize.TickSize,
	}

	fmt.Printf("准备创建订单:\n")
	fmt.Printf("  Token ID: %s\n", orderReq.TokenID)
	fmt.Printf("  方向: %s\n", orderReq.Side)
	fmt.Printf("  价格: %s\n", orderReq.Price)
	fmt.Printf("  数量: %s\n", orderReq.Size)
	fmt.Printf("  PostOnly: %v\n", orderReq.PostOnly)
	fmt.Println()

	signedOrder, err := sdk.Trading.GetOrderSigner().CreateSignedOrder(orderReq)
	if err != nil {
		log.Fatalf("创建签名订单失败: %v", err)
	}
	debugReq := &trading.PostOrderRequest{
		Order:     signedOrder,
		Owner:     creds.APIKey,
		OrderType: trading.OrderTypeGTC,
		PostOnly:  true,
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
	fmt.Println()

	// 等待 1 秒
	time.Sleep(1 * time.Second)
	fmt.Println("=== 查询活跃订单(创建订单后) ===")
	openOrders, err := sdk.Trading.GetOpenOrders(ctx)
	if err != nil {
		log.Printf("查询订单失败: %v\n", err)
	} else {
		fmt.Printf("活跃订单数量: %d\n", len(openOrders))
		for _, order := range openOrders {
			fmt.Printf("  - %s: %s @ %s (状态: %s, OrderID: %s)\n",
				order.Side, order.OriginalSize, order.Price, order.Status, order.ID)
		}
	}
	fmt.Println()

	// 立即取消订单
	fmt.Println("正在取消订单...")
	if resp.OrderID != "" {
		if cResp, err := sdk.Trading.CancelOrder(ctx, resp.OrderID); err != nil {
			log.Printf("取消订单失败: %v", err)
		} else {
			fmt.Println("订单已成功取消", cResp.Canceled)
			fmt.Printf("canceled: %v\n", cResp.Canceled)
			fmt.Printf("not-canceled: %v\n", cResp.NotCanceled)
		}
	}
	fmt.Println()

	// 等待 1 秒
	time.Sleep(1 * time.Second)
	fmt.Println("=== 查询活跃订单(取消订单后) ===")
	remainOrders, err := sdk.Trading.GetOpenOrders(ctx)
	if err != nil {
		log.Printf("查询订单失败: %v\n", err)
	} else {
		fmt.Printf("活跃订单数量: %d\n", len(remainOrders))
		for _, order := range remainOrders {
			fmt.Printf("  - %s: %s @ %s (状态: %s, OrderID: %s)\n",
				order.Side, order.OriginalSize, order.Price, order.Status, order.ID)
		}
	}
	fmt.Println()

	fmt.Println("\n测试完成!")
}
