package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/shopspring/decimal"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/market"
	"github.com/polymarket/go-sdk/polygon"
	"github.com/polymarket/go-sdk/trading"
)

func main() {
	ctx := context.Background()

	// 1. 加载配置
	fmt.Println("=== 加载配置 ===")
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	if cfg.EOA.PrivateKey == "" {
		log.Fatal("配置文件中未设置 EOA 私钥")
	}

	// 2. 创建 SDK
	fmt.Println("=== 初始化 SDK ===")
	sdk, err := polymarket.NewSDK(nil, cfg.EOA.PrivateKey)
	if err != nil {
		log.Fatalf("创建 SDK 失败: %v", err)
	}
	defer sdk.Close()

	fmt.Printf("钱包地址: %s\n", sdk.GetAddress())

	// 验证地址
	if cfg.EOA.Address != "" && cfg.EOA.Address != sdk.GetAddress() {
		log.Fatalf("配置错误: 配置文件中的地址 (%s) 与私钥派生地址 (%s) 不一致", cfg.EOA.Address, sdk.GetAddress())
	}

	// 3. 初始化 Trading 凭证
	fmt.Println("\n=== 初始化 Trading 凭证 ===")
	creds, err := sdk.Trading.CreateOrDeriveAPICredentials(ctx)
	if err != nil {
		log.Fatalf("获取 Trading 凭证失败: %v", err)
	}
	fmt.Printf("✓ Trading API Key: %s\n", creds.APIKey)

	// 4. 查询初始余额
	fmt.Println("\n=== 查询初始余额 ===")
	initialBalance, err := sdk.Trading.GetCollateralBalance(ctx)
	if err != nil {
		log.Fatalf("查询 USDC 余额失败: %v", err)
	}
	fmt.Printf("USDC 余额: %s\n", initialBalance.Balance.String())

	address := common.HexToAddress(sdk.GetAddress())
	polBalance, err := sdk.Polygon.GetPOLBalance()
	if err != nil {
		log.Printf("获取 POL 余额失败: %v", err)
	} else {
		fmt.Printf("POL 余额: %s POL\n", formatPOL(polBalance))
	}

	// 检查余额是否足够
	minBalance := decimal.NewFromFloat(5.0)
	if initialBalance.Balance.LessThan(minBalance) {
		log.Fatalf("USDC 余额不足: 需要至少 %s USDC, 当前 %s USDC",
			minBalance.String(),
			initialBalance.Balance.String())
	}

	// 5. 选择测试市场
	fmt.Println("\n=== 选择测试市场 ===")
	markets, err := sdk.Markets.GetActiveMarkets(ctx, 50)
	if err != nil {
		log.Fatalf("获取活跃市场失败: %v", err)
	}

	if len(markets) == 0 {
		log.Fatal("没有找到活跃市场")
	}

	// 选择第一个流动性充足的活跃市场
	var selectedMarket *market.Market
	for i := range markets {
		if markets[i].AcceptingOrders &&
			markets[i].Active &&
			!markets[i].Closed &&
			markets[i].VolumeNum > 1000 {
			selectedMarket = &markets[i]
			break
		}
	}

	if selectedMarket == nil {
		log.Fatal("没有找到合适的活跃市场")
	}

	fmt.Printf("市场问题: %s\n", selectedMarket.Question)
	fmt.Printf("Condition ID: %s\n", selectedMarket.ConditionID)
	if selectedMarket.Liquidity != "" {
		fmt.Printf("流动性: %s USDC\n", selectedMarket.Liquidity)
	} else if selectedMarket.LiquidityNum > 0 {
		fmt.Printf("流动性: %.2f USDC\n", selectedMarket.LiquidityNum)
	} else if selectedMarket.LiquidityClob > 0 {
		fmt.Printf("CLOB流动性: %.2f USDC\n", selectedMarket.LiquidityClob)
	}
	fmt.Printf("交易量: %.2f USDC\n", selectedMarket.VolumeNum)

	// 获取 token IDs
	tokenIDs := selectedMarket.GetClobTokenIDs()
	if len(tokenIDs) < 2 {
		log.Fatal("市场 token 数量不足")
	}

	yesTokenID := tokenIDs[0]
	noTokenID := tokenIDs[1]
	conditionID := common.HexToHash(selectedMarket.ConditionID)

	fmt.Printf("YES Token ID: %s\n", yesTokenID)
	fmt.Printf("NO Token ID: %s\n", noTokenID)

	// 6. 查询初始 token 余额
	fmt.Println("\n=== 查询初始 Token 余额 ===")
	yesTokenIDInt := new(big.Int)
	yesTokenIDInt.SetString(yesTokenID, 10)
	noTokenIDInt := new(big.Int)
	noTokenIDInt.SetString(noTokenID, 10)

	initialYesBalance, err := sdk.Polygon.GetTokenBalance(yesTokenIDInt, address)
	if err != nil {
		log.Printf("查询 YES token 余额失败: %v", err)
		initialYesBalance = big.NewInt(0)
	}
	initialNoBalance, err := sdk.Polygon.GetTokenBalance(noTokenIDInt, address)
	if err != nil {
		log.Printf("查询 NO token 余额失败: %v", err)
		initialNoBalance = big.NewInt(0)
	}

	fmt.Printf("YES Token 余额: %s\n", formatBalance(initialYesBalance, 6))
	fmt.Printf("NO Token 余额: %s\n", formatBalance(initialNoBalance, 6))

	// 7. 执行双边买入
	fmt.Println("\n=== 执行双边买入 ===")
	tradeSize := decimal.NewFromFloat(1.0) // 买入 1.0 份
	fmt.Printf("目标购买数量: %s (YES + NO 各)\n", tradeSize.String())

	// 获取当前价格
	yesPrice, err := sdk.Trading.GetPrice(ctx, yesTokenID, trading.OrderSideBuy)
	if err != nil {
		log.Fatalf("获取 YES 价格失败: %v", err)
	}
	noPrice, err := sdk.Trading.GetPrice(ctx, noTokenID, trading.OrderSideBuy)
	if err != nil {
		log.Fatalf("获取 NO 价格失败: %v", err)
	}

	fmt.Printf("YES 当前买价: %s\n", yesPrice.Price.String())
	fmt.Printf("NO 当前买价: %s\n", noPrice.Price.String())

	// 获取交易参数
	yesTickSize, err := sdk.Trading.GetTickSize(ctx, yesTokenID)
	if err != nil {
		log.Fatalf("获取 YES tick size 失败: %v", err)
	}
	noTickSize, err := sdk.Trading.GetTickSize(ctx, noTokenID)
	if err != nil {
		log.Fatalf("获取 NO tick size 失败: %v", err)
	}

	yesFeeRate, err := sdk.Trading.GetFeeRateBps(ctx, yesTokenID)
	if err != nil {
		log.Fatalf("获取 YES fee rate 失败: %v", err)
	}
	noFeeRate, err := sdk.Trading.GetFeeRateBps(ctx, noTokenID)
	if err != nil {
		log.Fatalf("获取 NO fee rate 失败: %v", err)
	}

	yesNegRisk, err := sdk.Trading.GetNegRisk(ctx, yesTokenID)
	if err != nil {
		log.Fatalf("获取 YES NegRisk 失败: %v", err)
	}
	noNegRisk, err := sdk.Trading.GetNegRisk(ctx, noTokenID)
	if err != nil {
		log.Fatalf("获取 NO NegRisk 失败: %v", err)
	}

	// 创建买入订单 (使用略高于市场价的限价单以确保成交)
	yesBuyPrice := yesPrice.Price.Mul(decimal.NewFromFloat(1.05))
	noBuyPrice := noPrice.Price.Mul(decimal.NewFromFloat(1.05))

	// 确保价格在有效范围内
	maxPrice := decimal.NewFromInt(1).Sub(yesTickSize.TickSize)
	if yesBuyPrice.GreaterThan(maxPrice) {
		yesBuyPrice = maxPrice
	}
	if noBuyPrice.GreaterThan(maxPrice) {
		noBuyPrice = maxPrice
	}

	fmt.Println("\n创建买入订单...")

	// 创建 YES 买入订单
	yesOrder := &trading.CreateOrderRequest{
		TokenID:    yesTokenID,
		Side:       trading.OrderSideBuy,
		Price:      yesBuyPrice,
		Size:       tradeSize,
		Type:       trading.OrderTypeGTC,
		FeeRateBps: yesFeeRate,
		Nonce:      "1",
		IsNegRisk:  yesNegRisk,
		TickSize:   yesTickSize.TickSize,
	}

	fmt.Printf("YES 买入订单: %s @ %s\n", tradeSize.String(), yesBuyPrice.String())
	yesResp, err := sdk.Trading.CreateOrder(ctx, yesOrder)
	if err != nil {
		log.Fatalf("创建 YES 买入订单失败: %v", err)
	}
	fmt.Printf("✓ YES 订单创建成功 (Order ID: %s)\n", yesResp.OrderID)

	// 创建 NO 买入订单
	noOrder := &trading.CreateOrderRequest{
		TokenID:    noTokenID,
		Side:       trading.OrderSideBuy,
		Price:      noBuyPrice,
		Size:       tradeSize,
		Type:       trading.OrderTypeGTC,
		FeeRateBps: noFeeRate,
		Nonce:      "1",
		IsNegRisk:  noNegRisk,
		TickSize:   noTickSize.TickSize,
	}

	fmt.Printf("NO 买入订单: %s @ %s\n", tradeSize.String(), noBuyPrice.String())
	noResp, err := sdk.Trading.CreateOrder(ctx, noOrder)
	if err != nil {
		log.Fatalf("创建 NO 买入订单失败: %v", err)
	}
	fmt.Printf("✓ NO 订单创建成功 (Order ID: %s)\n", noResp.OrderID)

	// 8. 等待订单成交
	fmt.Println("\n等待订单成交 (5 秒)...")
	time.Sleep(5 * time.Second)

	// 检查订单状态
	yesOrderStatus, err := sdk.Trading.GetOrder(ctx, yesResp.OrderID)
	if err != nil {
		log.Printf("查询 YES 订单状态失败: %v", err)
	} else {
		fmt.Printf("YES 订单状态: %s (成交: %s/%s)\n",
			yesOrderStatus.Status,
			yesOrderStatus.SizeMatched.String(),
			yesOrderStatus.OriginalSize.String())
	}

	noOrderStatus, err := sdk.Trading.GetOrder(ctx, noResp.OrderID)
	if err != nil {
		log.Printf("查询 NO 订单状态失败: %v", err)
	} else {
		fmt.Printf("NO 订单状态: %s (成交: %s/%s)\n",
			noOrderStatus.Status,
			noOrderStatus.SizeMatched.String(),
			noOrderStatus.OriginalSize.String())
	}

	// 9. 查询购买后的 token 余额
	fmt.Println("\n=== 查询购买后的 Token 余额 ===")
	time.Sleep(3 * time.Second) // 等待区块确认

	afterYesBalance, err := sdk.Polygon.GetTokenBalance(yesTokenIDInt, address)
	if err != nil {
		log.Printf("查询 YES token 余额失败: %v", err)
		afterYesBalance = initialYesBalance
	}
	afterNoBalance, err := sdk.Polygon.GetTokenBalance(noTokenIDInt, address)
	if err != nil {
		log.Printf("查询 NO token 余额失败: %v", err)
		afterNoBalance = initialNoBalance
	}

	yesDiff := new(big.Int).Sub(afterYesBalance, initialYesBalance)
	noDiff := new(big.Int).Sub(afterNoBalance, initialNoBalance)

	fmt.Printf("YES Token 余额: %s (+%s)\n", formatBalance(afterYesBalance, 6), formatBalance(yesDiff, 6))
	fmt.Printf("NO Token 余额: %s (+%s)\n", formatBalance(afterNoBalance, 6), formatBalance(noDiff, 6))

	// 计算可以 merge 的数量（取较小值）
	mergeAmount := afterYesBalance
	if afterNoBalance.Cmp(mergeAmount) < 0 {
		mergeAmount = afterNoBalance
	}

	if mergeAmount.Cmp(big.NewInt(100000)) < 0 { // 至少 0.1 份
		fmt.Println("\n警告: 持仓不足，无法执行 Merge 测试")
		fmt.Println("请等待订单成交或手动取消订单")

		// 清理未成交订单
		fmt.Println("\n=== 清理未成交订单 ===")
		if yesOrderStatus != nil && yesOrderStatus.IsActive() {
			if err := sdk.Trading.CancelOrder(ctx, yesResp.OrderID); err == nil {
				fmt.Printf("✓ 已取消 YES 订单\n")
			}
		}
		if noOrderStatus != nil && noOrderStatus.IsActive() {
			if err := sdk.Trading.CancelOrder(ctx, noResp.OrderID); err == nil {
				fmt.Printf("✓ 已取消 NO 订单\n")
			}
		}
		return
	}

	fmt.Printf("\n可以 Merge 的数量: %s\n", formatBalance(mergeAmount, 6))

	// 10. 执行 MergePositionGasless
	fmt.Println("\n=== 执行 MergePositionGasless ===")
	fmt.Printf("Merge 数量: %s\n", formatBalance(mergeAmount, 6))
	fmt.Printf("Condition ID: %s\n", conditionID.Hex())

	gaslessClient, ok := sdk.Polygon.(*polygon.GaslessClient)
	if !ok {
		log.Fatal("Polygon 客户端不是 Gasless 模式")
	}

	fmt.Println("\n执行 Merge (Gasless 模式，无需支付 gas)...")
	startTime := time.Now()

	response, err := gaslessClient.MergePositionGasless(conditionID, mergeAmount)
	if err != nil {
		log.Fatalf("Merge 失败: %v", err)
	}

	duration := time.Since(startTime)
	fmt.Printf("\n✓ Merge 成功!\n")
	fmt.Printf("  交易哈希: %s\n", response.TxHash.Hex())
	fmt.Printf("  Gas 使用: %d (由 Polymarket 支付)\n", response.GasUsed)
	fmt.Printf("  区块高度: %d\n", response.BlockNumber)
	fmt.Printf("  执行时间: %.2f 秒\n", duration.Seconds())

	// 估算节省的 gas 费用
	gasSavings, err := gaslessClient.EstimateGasSavings("mergePositions")
	if err == nil {
		savingsUSD, _ := gaslessClient.GetGasSavingsUSD("mergePositions", 0.13)
		fmt.Printf("  Gas 节省: %s POL (~$%.4f USD)\n", formatPOL(gasSavings), savingsUSD)
	}

	// 11. 验证 Merge 结果
	fmt.Println("\n=== 验证 Merge 结果 ===")
	time.Sleep(3 * time.Second) // 等待区块确认

	finalYesBalance, err := sdk.Polygon.GetTokenBalance(yesTokenIDInt, address)
	if err != nil {
		log.Printf("查询最终 YES token 余额失败: %v", err)
		finalYesBalance = afterYesBalance
	}
	finalNoBalance, err := sdk.Polygon.GetTokenBalance(noTokenIDInt, address)
	if err != nil {
		log.Printf("查询最终 NO token 余额失败: %v", err)
		finalNoBalance = afterNoBalance
	}

	yesReduced := new(big.Int).Sub(afterYesBalance, finalYesBalance)
	noReduced := new(big.Int).Sub(afterNoBalance, finalNoBalance)

	fmt.Printf("YES Token 余额: %s (-%s)\n", formatBalance(finalYesBalance, 6), formatBalance(yesReduced, 6))
	fmt.Printf("NO Token 余额: %s (-%s)\n", formatBalance(finalNoBalance, 6), formatBalance(noReduced, 6))

	finalBalance, err := sdk.Trading.GetCollateralBalance(ctx)
	if err != nil {
		log.Printf("查询最终 USDC 余额失败: %v", err)
	} else {
		diff := finalBalance.Balance.Sub(initialBalance.Balance)
		fmt.Printf("\nUSDC 余额: %s (%s)\n",
			finalBalance.Balance.String(),
			formatDecimal(diff))
	}

	// 12. 测试总结
	fmt.Println("\n=== 测试总结 ===")
	fmt.Println("✓ 双边买入成功")
	fmt.Println("✓ MergePositionGasless 执行成功")
	fmt.Println("✓ Gasless 模式无需支付 gas 费")
	fmt.Printf("✓ 交易哈希: https://polygonscan.com/tx/%s\n", response.TxHash.Hex())

	// 清理未成交订单
	fmt.Println("\n=== 清理未成交订单 ===")
	if yesOrderStatus != nil && yesOrderStatus.IsActive() {
		if err := sdk.Trading.CancelOrder(ctx, yesResp.OrderID); err == nil {
			fmt.Printf("✓ 已取消 YES 订单\n")
		}
	}
	if noOrderStatus != nil && noOrderStatus.IsActive() {
		if err := sdk.Trading.CancelOrder(ctx, noResp.OrderID); err == nil {
			fmt.Printf("✓ 已取消 NO 订单\n")
		}
	}

	fmt.Println("\n测试完成!")
}

// Helper functions

func formatUSDC(amount *big.Int) string {
	return formatBalance(amount, 6)
}

func formatPOL(amount *big.Int) string {
	divisor := new(big.Float).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil))
	amountFloat := new(big.Float).SetInt(amount)
	result, _ := new(big.Float).Quo(amountFloat, divisor).Float64()
	return fmt.Sprintf("%.6f", result)
}

func formatBalance(amount *big.Int, decimals int) string {
	divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	whole := new(big.Int).Div(amount, divisor)
	remainder := new(big.Int).Mod(amount, divisor)

	if remainder.Sign() == 0 {
		return whole.String()
	}

	return fmt.Sprintf("%s.%0*d", whole.String(), decimals, remainder)
}

func formatDecimal(d decimal.Decimal) string {
	if d.IsNegative() {
		return d.String()
	}
	return "+" + d.String()
}
