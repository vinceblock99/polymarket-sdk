package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/polymarket/go-sdk/pkg/slug"
	"github.com/shopspring/decimal"
)

// SlugPrefix 配置 - Bitcoin Up or Down 15m 市场
const (
	SlugPrefix  = "btc-updown-15m-"
	StepSeconds = int64(900) // 15 分钟
)

// User Channel WebSocket 成交测试
// 验证 Maker 和 Taker 成交逻辑：
// 1. 通过 BaseSlug 定位当前 Bitcoin Up or Down 15m 市场
// 2. 启动 User Channel
// 3. 下 Maker 买单 (价格低于 best ask，挂单等待成交)
// 4. 收到 OrderQuery Message (type=PLACEMENT)
// 5. 等待 Maker 单成交 -> 收到 Trade Message
// 6. 将成交的 token 以 Taker 卖出
// 7. 收到 Taker 成交的 Trade Message
// 8. 校验两次成交的 price/side/size 信息
func main() {
	fmt.Println("=== User Channel 成交测试 (Maker + Taker) ===")
	fmt.Println("目标市场: Bitcoin Up or Down 15m")
	fmt.Println()

	// 1. 加载配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 2. 创建 SDK
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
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

	// 3. 获取凭证
	creds := sdk.Trading.GetCredentials()
	fmt.Printf("API Key: %s\n\n", creds.APIKey)

	// 4. 通过 SlugPrefix 计算当前 15m 市场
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

	// 选择 YES token (Up)
	tokenID := tokenIDs[0]
	fmt.Printf("\n市场: %s\n", currentMarket.Question)
	fmt.Printf("Slug: %s\n", currentMarket.Slug)
	fmt.Printf("Condition ID: %s\n", currentMarket.ConditionID)
	fmt.Printf("Token ID (YES/Up): %s\n\n", tokenID)

	// 5. 创建 User Channel 客户端
	fmt.Println("=== 创建 User Channel ===")
	wsConfig := websocket.DefaultConfig()
	userClient, err := websocket.NewUserClient(wsConfig, creds)
	if err != nil {
		log.Fatalf("创建 User Channel 失败: %v", err)
	}
	defer userClient.Close()

	if err := userClient.Subscribe([]string{currentMarket.ConditionID}); err != nil {
		log.Fatalf("订阅失败: %v", err)
	}
	fmt.Printf("订阅成功, 连接状态: %s\n", userClient.GetConnectionStatus())

	// 6. 设置验证变量
	var (
		mu              sync.Mutex
		makerTrades     []*websocket.TradeMessage
		takerTrades     []*websocket.TradeMessage
		orderPlacements []*websocket.OrderMessage
		orderUpdates    []*websocket.OrderMessage // Order UPDATE 事件（Maker 成交信息准确来源）
	)

	// 7. 启动监听
	stopChan := make(chan struct{})
	var wg sync.WaitGroup

	wg.Add(1)
	go func() {
		defer wg.Done()
		orderChan := userClient.OrderUpdates()
		tradeChan := userClient.TradeUpdates()

		for {
			select {
			case <-stopChan:
				return
			case order, ok := <-orderChan:
				if !ok {
					return
				}
				fmt.Printf("\n[ORDER] type=%s id=%s\n", order.Type, order.ID)
				fmt.Printf("        price=%s side=%s\n", order.Price, order.Outcome)
				fmt.Printf("        placed=%s matched=%s\n", order.OriginalSize, order.SizeMatched)

				mu.Lock()
				if order.Type == websocket.OrderActionPlacement {
					orderPlacements = append(orderPlacements, order)
					fmt.Println("  ➜ PLACEMENT: 订单已创建")
				} else if order.Type == websocket.OrderActionUpdate {
					prevCount := len(orderUpdates)
					orderUpdates = append(orderUpdates, order)

					// 计算成交增量
					if prevCount > 0 {
						prevMatched, _ := decimal.NewFromString(orderUpdates[prevCount-1].SizeMatched)
						currentMatched, _ := decimal.NewFromString(order.SizeMatched)
						increment := currentMatched.Sub(prevMatched)
						fmt.Printf("  ➜ UPDATE #%d: 成交 +%s (累计 %s)\n",
							len(orderUpdates), increment, order.SizeMatched)
					} else {
						fmt.Printf("  ➜ UPDATE #%d: 首次成交 %s\n",
							len(orderUpdates), order.SizeMatched)
					}
				}
				mu.Unlock()

			case trade, ok := <-tradeChan:
				if !ok {
					return
				}
				fmt.Printf("\n[TRADE] status=%s id=%s\n", trade.Status, trade.ID)
				fmt.Printf("        price=%s size=%s side=%s\n", trade.Price, trade.Size, trade.Side)
				fmt.Printf("        owner=%s\n", trade.TradeOwner)
				fmt.Printf("        TakerOrderID=%s\n", trade.TakerOrderID)

				mu.Lock()
				// 根据 Side 区分 Maker (买入) 和 Taker (卖出)
				if trade.Side == "BUY" {
					makerTrades = append(makerTrades, trade)
					fmt.Printf("  ➜ Maker BUY 成交 (第 %d 笔)\n", len(makerTrades))
				} else {
					takerTrades = append(takerTrades, trade)
					fmt.Printf("  ➜ Taker SELL 成交 (第 %d 笔)\n", len(takerTrades))
				}

				switch trade.Status {
				case websocket.TradeStatusMatched:
					fmt.Println("  ➜ 状态: ✓ 已匹配 (订单簿撮合成功)")
				case websocket.TradeStatusMined:
					fmt.Println("  ➜ 状态: ⛏ 已上链 (区块确认)")
				case websocket.TradeStatusConfirmed:
					fmt.Println("  ➜ 状态: ✓✓ 已确认 (最终确认)")
				case websocket.TradeStatusFailed:
					fmt.Println("  ➜ 状态: ✗ 失败")
				}
				mu.Unlock()
			}
		}
	}()

	// 等待连接稳定
	time.Sleep(2 * time.Second)

	// 8. 获取交易参数
	tickSize, _ := sdk.Trading.GetTickSize(ctx, tokenID)
	negRisk, _ := sdk.Trading.GetNegRisk(ctx, tokenID)
	feeRate, _ := sdk.Trading.GetFeeRateBps(ctx, tokenID)

	// 获取当前市场价格
	buyPrice, err := sdk.Trading.GetPrice(ctx, tokenID, trading.OrderSideBuy)
	if err != nil {
		log.Fatalf("获取买价失败: %v", err)
	}
	sellPrice, err := sdk.Trading.GetPrice(ctx, tokenID, trading.OrderSideSell)
	if err != nil {
		log.Fatalf("获取卖价失败: %v", err)
	}
	fmt.Printf("\n当前市场价: 买价(Best Bid)=%s, 卖价(Best Ask)=%s\n", buyPrice.Price, sellPrice.Price)

	// ========== 步骤 1: Maker 买单 ==========
	fmt.Println("\n=== 步骤 1: 下 Maker 买单 ===")

	// Maker 买单关键：价格必须低于 Best Ask，这样订单才会挂在订单簿上等待成交
	// 由于市场波动大、Best Bid 可能有延迟，使用更保守的价格策略：
	// Best Bid * 0.98 (低于当前最优买价 2%)，确保一定是 Maker 单
	makerBuyPrice := buyPrice.Price.Mul(decimal.NewFromFloat(0.98))

	// 对齐到 tick size
	makerBuyPrice = makerBuyPrice.Div(tickSize.TickSize).Floor().Mul(tickSize.TickSize)

	// 价格边界检查
	minPrice := tickSize.TickSize
	maxPrice := decimal.NewFromInt(1).Sub(tickSize.TickSize)
	if makerBuyPrice.LessThan(minPrice) {
		makerBuyPrice = minPrice
	}
	if makerBuyPrice.GreaterThan(maxPrice) {
		makerBuyPrice = maxPrice
	}

	// 使用非整数 size 来测试 decimal 精度
	// 模拟实盘情况：Maker 单可能部分成交，产生非整数 size (如 4.99813)
	// 注意：必须满足市场的最小下单量限制（通常是 5）
	tradeSize := decimal.RequireFromString("5.99813") // 故意使用非整数，且 > 5

	makerOrderReq := &trading.CreateOrderRequest{
		TokenID:    tokenID,
		Side:       trading.OrderSideBuy,
		Price:      makerBuyPrice,
		Size:       tradeSize,
		Type:       trading.OrderTypeGTC,
		FeeRateBps: feeRate,
		Nonce:      "0",
		Funder:     cfg.ProxyWallet.Address,
		PostOnly:   false, // 允许成交，但价格设置确保是 Maker
		IsNegRisk:  negRisk,
		TickSize:   tickSize.TickSize,
	}

	fmt.Printf("Maker 买单: %s %s @ %s (非整数 size 测试)\n", makerOrderReq.Side, makerOrderReq.Size, makerOrderReq.Price)
	fmt.Printf("市场价格: Best Bid=%s, Best Ask=%s\n", buyPrice.Price, sellPrice.Price)
	fmt.Printf("策略说明: 买价 %s < Best Bid %s (保守 2%%)，确保挂单\n",
		makerOrderReq.Price, buyPrice.Price)

	makerResp, err := sdk.Trading.CreateOrder(ctx, makerOrderReq)
	if err != nil {
		if strings.Contains(err.Error(), "lower than the minimum") {
			log.Fatalf("Maker 买单失败: %v\n\n提示：\n  - 当前 size: %s\n  - 该市场有最小下单量限制（通常是 5）\n  - 请增加 tradeSize，例如改为 5.99813 或更大\n  - 这证明了 Polymarket API 支持 decimal size，但有最小值限制", err, makerOrderReq.Size)
		}
		log.Fatalf("Maker 买单失败: %v", err)
	}
	fmt.Printf("下单响应: OrderID=%s, Status=%s\n", makerResp.OrderID, makerResp.Status)

	// 通过 REST API 验证订单状态，确认是否为 Maker 单（Status=LIVE）
	fmt.Println("\n--- REST API 订单验证 ---")
	time.Sleep(1 * time.Second) // 等待订单上链
	restOrder, err := sdk.Trading.GetOrder(ctx, makerResp.OrderID)
	if err != nil {
		fmt.Printf("REST API 查询失败: %v\n", err)
	} else {
		fmt.Printf("REST 订单状态: Status=%s, SizeMatched=%s, OriginalSize=%s\n",
			restOrder.Status, restOrder.SizeMatched, restOrder.OriginalSize)
		if restOrder.Status == trading.OrderStatusLive {
			fmt.Println("PASS: 订单状态为 LIVE，确认是 Maker 单（挂单中）")
		} else if restOrder.Status == trading.OrderStatusMatched {
			fmt.Println("INFO: 订单状态为 MATCHED，已立即成交（可能不是纯 Maker）")
		} else {
			fmt.Printf("INFO: 订单状态为 %s\n", restOrder.Status)
		}
	}

	// 等待 Maker 成交消息，同时轮询 REST API 检查成交状态
	fmt.Println("\n等待 Maker 成交 (60秒)...")
	fmt.Println("同时监控: WS 推送 + REST API 轮询")
	deadline := time.Now().Add(60 * time.Second)
	var restFilled bool
	var restFilledSize string

	for time.Now().Before(deadline) {
		// 检查 WS 消息（优先检查 Order UPDATE，因为它包含准确的成交信息）
		mu.Lock()
		gotOrderUpdate := len(orderUpdates) > 0
		mu.Unlock()
		if gotOrderUpdate {
			fmt.Println("\n[WS] 收到 Order UPDATE 消息（Maker 成交）!")
			break
		}

		// 每 3 秒轮询一次 REST API
		time.Sleep(3 * time.Second)
		restOrder, err := sdk.Trading.GetOrder(ctx, makerResp.OrderID)
		if err != nil {
			continue
		}

		if restOrder.SizeMatched.GreaterThan(decimal.Zero) {
			restFilled = true
			restFilledSize = restOrder.SizeMatched.String()
			fmt.Printf("\n[REST] 检测到成交! SizeMatched=%s, Status=%s\n",
				restOrder.SizeMatched, restOrder.Status)

			// 再等几秒看 WS 是否也收到消息
			time.Sleep(3 * time.Second)
			break
		}
	}

	mu.Lock()
	wsReceivedMaker := len(makerTrades) > 0
	wsReceivedUpdate := len(orderUpdates) > 0
	var makerTradeSize string
	// 重要：使用 Order UPDATE 事件获取 Maker 成交数量（准确）
	// Trade 事件的 size 不准确，不可使用！
	// 注意：取最后一次 UPDATE 的 SizeMatched（累计值）
	if wsReceivedUpdate {
		lastUpdate := orderUpdates[len(orderUpdates)-1]
		makerTradeSize = lastUpdate.SizeMatched
		fmt.Printf("\n[WS] 从 Order UPDATE 获取成交数量: %s (最后一次 UPDATE 的累计值)\n", makerTradeSize)
		if len(orderUpdates) > 1 {
			fmt.Printf("  注意: Maker 订单分 %d 次成交，使用累计成交量\n", len(orderUpdates))
		}
	}
	mu.Unlock()

	// 比较 WS 和 REST 结果
	fmt.Println("\n--- Maker 成交验证对比 ---")
	fmt.Printf("WS 收到 Trade 消息: %v\n", wsReceivedMaker)
	fmt.Printf("WS 收到 Order UPDATE: %v (成交信息来源)\n", wsReceivedUpdate)
	fmt.Printf("REST 检测到成交: %v\n", restFilled)

	if !wsReceivedUpdate && !restFilled {
		fmt.Println("\n警告: 未检测到成交，订单可能未成交")
		fmt.Println("尝试撤单...")
		sdk.Trading.CancelOrder(ctx, makerResp.OrderID)
		close(stopChan)
		wg.Wait()
		fmt.Println("\n提示: Maker 单需要等待市场对手方成交，可以尝试:")
		fmt.Println("  1. 提高买价（更接近 Best Bid）")
		fmt.Println("  2. 在市场活跃时段测试")
		fmt.Println("  3. 增加等待时间")
		return
	}

	// 使用成交数量（优先 Order UPDATE，其次 REST）
	if makerTradeSize == "" {
		makerTradeSize = restFilledSize
	}
	fmt.Printf("Maker 成交数量: %s (来源: Order UPDATE)\n", makerTradeSize)

	// 验证 WS 订阅是否生效
	if restFilled && !wsReceivedUpdate {
		fmt.Println("\nWARN: REST 检测到成交但 WS 未收到 Order UPDATE，WebSocket 订阅可能有问题!")
	} else if restFilled && wsReceivedUpdate {
		fmt.Println("\nPASS: WS 和 REST 都检测到成交，WebSocket 订阅正常工作!")
	}

	// 等待区块确认
	fmt.Println("等待区块确认 (5秒)...")
	time.Sleep(5 * time.Second)

	// ========== 步骤 2: Taker 卖单 ==========
	fmt.Println("\n=== 步骤 2: 下 Taker 卖单 ===")

	// 获取最新价格
	sellPrice, _ = sdk.Trading.GetPrice(ctx, tokenID, trading.OrderSideSell)
	buyPrice, _ = sdk.Trading.GetPrice(ctx, tokenID, trading.OrderSideBuy)

	// Taker 卖单：价格略低于 Best Bid，确保立即成交
	// 使用 Best Bid * 0.98 确保能够 cross spread
	takerSellPrice := buyPrice.Price.Mul(decimal.NewFromFloat(0.98))

	// 对齐到 tick size
	takerSellPrice = takerSellPrice.Div(tickSize.TickSize).Floor().Mul(tickSize.TickSize)

	if takerSellPrice.LessThan(minPrice) {
		takerSellPrice = minPrice
	}

	// 卖出数量 = Maker 成交数量（关键：直接使用 decimal size，不转换为整数）
	sellSize, _ := decimal.NewFromString(makerTradeSize)

	// 验证 sellSize 是否保留了小数精度
	fmt.Printf("\n【Decimal 精度验证】\n")
	fmt.Printf("  Maker 成交 size (原始): %s\n", makerTradeSize)
	fmt.Printf("  Taker 卖出 size (直接使用): %s\n", sellSize)
	if !sellSize.Equal(decimal.RequireFromString(makerTradeSize)) {
		fmt.Println("  ⚠️  警告: decimal 转换丢失了精度！")
	} else if sellSize.Mod(decimal.NewFromInt(1)).IsZero() {
		fmt.Printf("  ℹ️  注意: 成交 size 是整数 (%s)，无法测试小数精度\n", sellSize)
	} else {
		fmt.Printf("  ✅ 成交 size 包含小数 (%s)，正在测试 Polymarket API 是否支持\n", sellSize)
	}

	takerOrderReq := &trading.CreateOrderRequest{
		TokenID:    tokenID,
		Side:       trading.OrderSideSell,
		Price:      takerSellPrice,
		Size:       sellSize,
		Type:       trading.OrderTypeGTC,
		FeeRateBps: feeRate,
		Nonce:      "0",
		Funder:     cfg.ProxyWallet.Address,
		PostOnly:   false, // Taker 单
		IsNegRisk:  negRisk,
		TickSize:   tickSize.TickSize,
	}

	fmt.Printf("\nTaker 卖单: %s %s @ %s (使用 decimal size)\n", takerOrderReq.Side, takerOrderReq.Size, takerOrderReq.Price)
	fmt.Printf("市场价格: Best Bid=%s, Best Ask=%s\n", buyPrice.Price, sellPrice.Price)
	fmt.Printf("策略说明: 卖价 %s < Best Bid %s，确保立即成交\n",
		takerOrderReq.Price, buyPrice.Price)

	takerResp, err := sdk.Trading.CreateOrder(ctx, takerOrderReq)
	if err != nil {
		log.Fatalf("Taker 卖单失败: %v", err)
	}
	fmt.Printf("下单响应: OrderID=%s, Status=%s\n", takerResp.OrderID, takerResp.Status)

	// 通过 REST API 验证 Taker 订单状态
	fmt.Println("\n--- REST API Taker 订单验证 ---")
	time.Sleep(1 * time.Second)
	restTakerOrder, err := sdk.Trading.GetOrder(ctx, takerResp.OrderID)
	if err != nil {
		fmt.Printf("REST API 查询失败: %v\n", err)
	} else {
		fmt.Printf("REST 订单状态: Status=%s, SizeMatched=%s, OriginalSize=%s\n",
			restTakerOrder.Status, restTakerOrder.SizeMatched, restTakerOrder.OriginalSize)
		if restTakerOrder.Status == trading.OrderStatusMatched {
			fmt.Println("PASS: 订单状态为 MATCHED，确认是 Taker 单（立即成交）")
		} else if restTakerOrder.Status == trading.OrderStatusLive {
			fmt.Println("INFO: 订单状态为 LIVE，可能未能立即成交")
		}
	}

	// 等待 Taker 成交消息
	fmt.Println("\n等待 Taker 成交消息 (30秒)...")
	var restTakerFilled bool
	deadline = time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		gotTaker := len(takerTrades) > 0
		mu.Unlock()
		if gotTaker {
			fmt.Println("[WS] 收到 Taker 成交消息!")
			time.Sleep(3 * time.Second) // 等待更多状态更新
			break
		}

		// 每 3 秒轮询 REST
		time.Sleep(3 * time.Second)
		restTakerOrder, err := sdk.Trading.GetOrder(ctx, takerResp.OrderID)
		if err != nil {
			continue
		}
		if restTakerOrder.SizeMatched.GreaterThan(decimal.Zero) {
			restTakerFilled = true
			fmt.Printf("[REST] Taker 成交! SizeMatched=%s\n", restTakerOrder.SizeMatched)
			time.Sleep(3 * time.Second)
			break
		}
	}

	mu.Lock()
	wsReceivedTaker := len(takerTrades) > 0
	mu.Unlock()

	// 验证 WS 订阅
	fmt.Println("\n--- Taker 成交验证对比 ---")
	fmt.Printf("WS 收到成交消息: %v\n", wsReceivedTaker)
	fmt.Printf("REST 检测到成交: %v\n", restTakerFilled)
	if restTakerFilled && !wsReceivedTaker {
		fmt.Println("WARN: REST 检测到成交但 WS 未收到消息!")
	} else if restTakerFilled && wsReceivedTaker {
		fmt.Println("PASS: WS 和 REST 都检测到成交!")
	}

	// ========== 步骤 3: 验证结果 ==========
	close(stopChan)
	wg.Wait()

	fmt.Println("\n" + strings.Repeat("=", 60))
	fmt.Println("测试结果")
	fmt.Println(strings.Repeat("=", 60))

	mu.Lock()
	defer mu.Unlock()

	// 验证 PLACEMENT
	fmt.Printf("\nPLACEMENT 消息: 收到 %d 条\n", len(orderPlacements))

	// 验证 Maker 成交（使用 Order UPDATE 事件，而非 Trade 事件）
	fmt.Println("\n--- Maker 买单成交验证 (Order UPDATE) ---")
	if len(orderUpdates) == 0 {
		fmt.Println("FAIL: 未收到 Order UPDATE 消息")
	} else {
		fmt.Printf("收到 %d 条 Order UPDATE 消息\n", len(orderUpdates))

		var prevMatched decimal.Decimal
		var totalMatched decimal.Decimal

		for i, order := range orderUpdates {
			fmt.Printf("\n  [Order UPDATE #%d]\n", i+1)
			fmt.Printf("    OrderID: %s\n", order.ID)
			fmt.Printf("    Price: %s\n", order.Price)
			fmt.Printf("    OriginalSize: %s\n", order.OriginalSize)

			// 解析累计成交量
			currentMatched, _ := decimal.NewFromString(order.SizeMatched)
			fmt.Printf("    SizeMatched: %s (累计)\n", order.SizeMatched)

			// 计算本次成交增量
			if i == 0 {
				fmt.Printf("    本次成交: %s (首次成交)\n", currentMatched)
			} else {
				increment := currentMatched.Sub(prevMatched)
				fmt.Printf("    本次成交: %s (增量 = %s - %s)\n",
					increment, currentMatched, prevMatched)
			}
			prevMatched = currentMatched
			totalMatched = currentMatched

			fmt.Printf("    Side: %s\n", order.Side)

			// 校验 SizeMatched
			if currentMatched.GreaterThan(decimal.Zero) {
				fmt.Printf("    ✅ PASS: 订单已成交\n")
			}

			// 校验 Price（Order UPDATE 的 price 是准确的下单价格）
			orderPrice, _ := decimal.NewFromString(order.Price)
			if orderPrice.Equal(makerOrderReq.Price) {
				fmt.Printf("    ✅ PASS: Price=%s == 下单价格\n", order.Price)
			}
		}

		// 显示累计成交总结
		fmt.Println("\n  【成交总结】")
		fmt.Printf("    下单数量: %s\n", makerOrderReq.Size)
		fmt.Printf("    累计成交: %s\n", totalMatched)
		remaining := makerOrderReq.Size.Sub(totalMatched)
		if remaining.GreaterThan(decimal.Zero) {
			fmt.Printf("    未成交量: %s\n", remaining)
		} else {
			fmt.Println("    ✅ 订单完全成交")
		}
	}

	// 验证 Taker 成交
	fmt.Println("\n--- Taker 卖单成交验证 ---")
	fmt.Printf("下单 OrderID: %s\n", takerResp.OrderID)
	if len(takerTrades) == 0 {
		fmt.Println("FAIL: 未收到 Taker 成交消息")
	} else {
		fmt.Printf("收到 %d 条 Taker 成交消息\n", len(takerTrades))
		for i, trade := range takerTrades {
			fmt.Printf("\n  [Taker Trade #%d]\n", i+1)
			fmt.Printf("    Status: %s\n", trade.Status)
			fmt.Printf("    Price: %s\n", trade.Price)
			fmt.Printf("    Size: %s\n", trade.Size)
			fmt.Printf("    Side: %s\n", trade.Side)
			fmt.Printf("    TakerOrderID: %s\n", trade.TakerOrderID)

			// 校验 TakerOrderID 是否和下单 OrderID 一致
			if trade.TakerOrderID == takerResp.OrderID {
				fmt.Printf("    PASS: TakerOrderID == 下单OrderID (%s)\n", takerResp.OrderID)
			} else {
				fmt.Printf("    FAIL: TakerOrderID=%s != 下单OrderID=%s\n", trade.TakerOrderID, takerResp.OrderID)
			}

			// 校验 Side
			if trade.Side == "SELL" {
				fmt.Println("    PASS: Side=SELL 正确")
			} else {
				fmt.Printf("    FAIL: Side=%s (期望=SELL)\n", trade.Side)
			}

			// 校验 Size
			tradeSize, _ := decimal.NewFromString(trade.Size)
			if tradeSize.LessThanOrEqual(takerOrderReq.Size) {
				fmt.Printf("    PASS: Size=%s <= 下单=%s\n", trade.Size, takerOrderReq.Size)
			} else {
				fmt.Printf("    FAIL: Size=%s > 下单=%s\n", trade.Size, takerOrderReq.Size)
			}

			// 校验 Price
			tradePrice, _ := decimal.NewFromString(trade.Price)
			if tradePrice.GreaterThanOrEqual(takerOrderReq.Price) {
				fmt.Printf("    PASS: Price=%s >= 下单=%s\n", trade.Price, takerOrderReq.Price)
			} else {
				fmt.Printf("    WARN: Price=%s < 下单=%s\n", trade.Price, takerOrderReq.Price)
			}
		}
	}

	// ========== 步骤 4: 验证链上余额是否清零 ==========
	fmt.Println("\n=== 步骤 4: 验证链上 Token 余额 ===")
	fmt.Println("等待交易上链 (10秒)...")
	time.Sleep(10 * time.Second)

	// 将 tokenID 字符串转换为 *big.Int
	tokenIDBigInt, ok := new(big.Int).SetString(tokenID, 10)
	if !ok {
		fmt.Printf("WARN: 无法解析 token ID，跳过余额验证\n")
	} else {
		// 将地址字符串转换为 common.Address
		proxyAddr := common.HexToAddress(cfg.ProxyWallet.Address)

		// 查询链上余额
		balance, err := sdk.Polygon.GetTokenBalance(tokenIDBigInt, proxyAddr)
		if err != nil {
			fmt.Printf("ERROR: 查询余额失败: %v\n", err)
		} else {
			// Token decimal=6，需要除以 10^6
			balanceDec := decimal.NewFromBigInt(balance, -6)
			fmt.Printf("\n链上 Token 余额: %s\n", balanceDec)
			fmt.Printf("Maker 买入数量: %s\n", makerTradeSize)
			fmt.Printf("Taker 卖出数量: %s\n", sellSize)

			// 验证余额是否清零（这是关键测试）
			fmt.Println("\n" + strings.Repeat("=", 60))
			fmt.Println("🔬 Decimal Size 精度测试结果")
			fmt.Println(strings.Repeat("=", 60))

			if balanceDec.IsZero() {
				fmt.Println("\n✅✅✅ 测试通过！")
				fmt.Printf("  链上余额: %s (完全清零)\n", balanceDec)
				fmt.Printf("  买入 size: %s\n", makerTradeSize)
				fmt.Printf("  卖出 size: %s\n", sellSize)
				fmt.Println("\n【结论】")
				fmt.Println("  1. Polymarket API 完全支持 decimal.Decimal size")
				fmt.Println("  2. 使用非整数 size (如 4.99813) 可以精确成交")
				fmt.Println("  3. 不需要转换为 int64，否则会丢失精度")
				fmt.Println("  4. Position Tracker 使用 decimal.Decimal 是正确的")
			} else if balanceDec.LessThan(decimal.NewFromFloat(0.000001)) {
				fmt.Printf("\n⚠️  链上余额: %s (非常接近 0)\n", balanceDec)
				fmt.Println("  这可能是：")
				fmt.Println("    - 区块链精度限制（Token 只有 6 位小数）")
				fmt.Println("    - 舍入误差")
				fmt.Println("  结论: 基本验证了 decimal size 支持")
			} else {
				fmt.Printf("\n❌ 测试失败：链上余额 %s 不为 0\n", balanceDec)
				fmt.Printf("  买入: %s\n", makerTradeSize)
				fmt.Printf("  卖出: %s\n", sellSize)
				fmt.Printf("  剩余: %s\n", balanceDec)
				fmt.Println("\n可能原因:")
				fmt.Println("  1. 订单部分成交")
				fmt.Println("  2. 有其他未知交易")
				fmt.Println("  3. API 限制了 decimal 精度")
			}
			fmt.Println(strings.Repeat("=", 60))
		}
	}

	// 总结
	fmt.Println("\n" + strings.Repeat("=", 60))
	// Maker 成交：通过 Order UPDATE 验证
	// Taker 成交：通过 Trade MATCHED 验证
	makerSuccess := len(orderUpdates) > 0
	takerSuccess := len(takerTrades) > 0

	fmt.Printf("Maker 成交 (Order UPDATE): %v\n", makerSuccess)
	fmt.Printf("Taker 成交 (Trade MATCHED): %v\n", takerSuccess)

	if makerSuccess && takerSuccess {
		fmt.Println("\nPASS: Maker 和 Taker 成交都已验证!")
	} else {
		fmt.Println("\nFAIL: 成交验证不完整")
	}
	fmt.Println(strings.Repeat("=", 60))
}
