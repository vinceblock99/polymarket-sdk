package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/auth"
	"github.com/polymarket/go-sdk/common"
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

	// 配置校验
	if cfg.EOA.Address != "" && !strings.EqualFold(cfg.EOA.Address, sdk.GetAddress()) {
		log.Fatalf("配置错误: eoa.address(%s) 与私钥派生地址(%s) 不一致", cfg.EOA.Address, sdk.GetAddress())
	}
	if cfg.ProxyWallet.Address != "" {
		if !common.IsValidAddress(cfg.ProxyWallet.Address) {
			log.Fatalf("配置错误: proxy_wallet.address 无效: %s", cfg.ProxyWallet.Address)
		}
		if strings.EqualFold(cfg.ProxyWallet.Address, sdk.GetAddress()) {
			log.Fatalf("配置错误: proxy_wallet.address 不应与 EOA 地址相同")
		}
		if cfg.Builder.Address != "" && !strings.EqualFold(cfg.ProxyWallet.Address, cfg.Builder.Address) {
			fmt.Println("提示: proxy_wallet.address 与 builder.address 不一致，这是正常的")
		}
	} else if cfg.Builder.Address != "" {
		fmt.Println("提示: 未配置 proxy_wallet.address，将使用 EOA 下单")
	}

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
			fmt.Printf("  - %s: %s @ %s (状态: %s, ID: %s, OrderID: %s)\n",
				order.Side, order.OriginalSize, order.Price, order.Status, order.ID, order.OrderID)
		}
	}
	fmt.Println()

	// 7.5 查询历史交易记录
	fmt.Println("=== 查询历史交易记录 ===")
	trades, err := sdk.Trading.GetRecentTrades(ctx, 10)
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

	if cfg.ProxyWallet.Address != "" {
		orderReq.Funder = cfg.ProxyWallet.Address
		signatureType := auth.SignatureTypePolyGnosisSafe
		if cfg.ProxyWallet.SignatureType != nil {
			signatureType = auth.SignatureType(*cfg.ProxyWallet.SignatureType)
		}
		orderReq.SignatureType = &signatureType
		orderReq.Nonce = "0"
		fmt.Printf("使用 Proxy Wallet 下单: %s (SignatureType=%d)\n", orderReq.Funder, signatureType)
	} else if cfg.Builder.Address != "" {
		fmt.Println("提示: 未配置 proxy_wallet.address，默认使用 EOA 下单")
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
		err = cancelWithRetry(ctx, sdk, resp.OrderID, orderReq, 8*time.Second)
		if err != nil {
			log.Printf("取消订单失败: %v", err)
		}
	}

	fmt.Println("\n测试完成!")
}

func cancelWithRetry(ctx context.Context, sdk *polymarket.SDK, orderID string, orderReq *trading.CreateOrderRequest, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		err := sdk.Trading.CancelOrder(ctx, orderID)
		if err == nil {
			fmt.Println("订单已成功取消")
			return nil
		}

		order, getErr := sdk.Trading.GetOrder(ctx, orderID)
		if getErr != nil {
			if apiErr, ok := getErr.(*common.APIError); ok && apiErr.StatusCode == 404 {
				fmt.Println("订单不在系统中，视为已撤销或已成交")
				return nil
			}
		} else if !order.IsActive() {
			fmt.Printf("订单已结束，状态: %s\n", order.Status)
			return nil
		}

		openOrders, openErr := sdk.Trading.GetOpenOrders(ctx)
		if openErr == nil {
			var match *trading.Order
			for _, o := range openOrders {
				if o.ID == orderID || o.OrderID == orderID {
					match = o
					break
				}
			}
			if match == nil && orderReq != nil {
				for _, o := range openOrders {
					if o.AssetID == orderReq.TokenID &&
						o.Side == orderReq.Side &&
						o.Price.Equal(orderReq.Price) &&
						o.OriginalSize.Equal(orderReq.Size) {
						match = o
						break
					}
				}
			}
			if match == nil {
				fmt.Println("订单不在活跃订单中，视为已撤销或已成交")
				return nil
			}
			if match.ID != "" && match.ID != orderID {
				orderID = match.ID
			} else if match.OrderID != "" && match.OrderID != orderID {
				orderID = match.OrderID
			}
			if cancelResp, cancelErr := sdk.Trading.CancelOrders(ctx, []string{orderID}); cancelErr == nil {
				for _, canceled := range cancelResp.Canceled {
					if canceled == orderID {
						fmt.Println("订单已成功取消")
						return nil
					}
				}
			}
		}

		if time.Now().After(deadline) {
			if orderReq != nil {
				if _, assetErr := sdk.Trading.CancelOrdersByAsset(ctx, orderReq.TokenID); assetErr == nil {
					openOrders, openErr := sdk.Trading.GetOpenOrders(ctx)
					if openErr == nil {
						stillOpen := false
						for _, o := range openOrders {
							if o.ID == orderID || o.OrderID == orderID {
								stillOpen = true
								break
							}
						}
						if !stillOpen {
							fmt.Println("已通过按资产取消完成撤单")
							return nil
						}
					}
				}
				if allErr := sdk.Trading.CancelAllOrders(ctx); allErr == nil {
					openOrders, openErr := sdk.Trading.GetOpenOrders(ctx)
					if openErr == nil {
						stillOpen := false
						for _, o := range openOrders {
							if o.ID == orderID || o.OrderID == orderID {
								stillOpen = true
								break
							}
						}
						if !stillOpen {
							fmt.Println("已通过取消全部订单完成撤单")
							return nil
						}
					}
				}
			}
			return fmt.Errorf("order still active after cancel retries")
		}
		time.Sleep(500 * time.Millisecond)
	}
}
