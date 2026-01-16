package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/shopspring/decimal"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/auth"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/market"
	"github.com/polymarket/go-sdk/polygon"
	"github.com/polymarket/go-sdk/trading"
)

const (
	// Bitcoin Up or Down 15m 配置
	BaseSlug    = "btc-updown-15m-1768491900"
	StepSeconds = int64(900) // 15 分钟 = 900 秒
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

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
	sdkConfig := polymarket.DefaultConfig()
	sdk, err := polymarket.NewSDK(sdkConfig, cfg.EOA.PrivateKey, &cfg.Builder)
	if err != nil {
		log.Fatalf("创建 SDK 失败: %v", err)
	}
	defer sdk.Close()

	fmt.Printf("钱包地址: %s\n", sdk.GetAddress())

	// 验证地址（忽略大小写）
	if cfg.EOA.Address != "" && !strings.EqualFold(cfg.EOA.Address, sdk.GetAddress()) {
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

	// 查询 EOA 地址
	eoaAddress := common.HexToAddress(sdk.GetAddress())
	fmt.Printf("EOA 地址: %s\n", eoaAddress.Hex())

	// 查询 CLOB 系统余额（用于直接交易）
	clobBalance, err := sdk.Trading.GetCollateralBalance(ctx)
	if err != nil {
		log.Fatalf("查询 CLOB 余额失败: %v", err)
	}
	fmt.Printf("CLOB 系统 USDC 余额: %s\n", clobBalance.Balance.String())

	// 查询 Proxy Wallet 余额（用于 Proxy Wallet 下单）
	proxyAddress := common.HexToAddress(cfg.ProxyWallet.Address)
	fmt.Printf("Proxy Wallet 地址: %s\n", proxyAddress.Hex())

	var proxyBalance *big.Int
	proxyBalance, err = sdk.Polygon.GetUSDCBalance(proxyAddress)
	if err != nil {
		log.Printf("查询 Proxy Wallet USDC 余额失败: %v", err)
		proxyBalance = big.NewInt(0)
	} else {
		fmt.Printf("Proxy Wallet USDC 余额: %s\n", formatBalance(proxyBalance, 6))
	}

	polBalance, err := sdk.Polygon.GetPOLBalance()
	if err != nil {
		log.Printf("获取 POL 余额失败: %v", err)
	} else {
		fmt.Printf("POL 余额: %s POL\n", formatPOL(polBalance))
	}

	// 检查余额是否足够（买入 1 份 YES + 1 份 NO 约需 1 USDC，预留 3 USDC）
	minBalanceUSDC := big.NewInt(3000000) // 3 USDC (6 decimals)
	if proxyBalance.Cmp(minBalanceUSDC) < 0 {
		log.Fatalf("Proxy Wallet USDC 余额不足: 需要至少 3 USDC, 当前 %s USDC",
			formatBalance(proxyBalance, 6))
	}
	fmt.Println("\n✓ 将使用 Proxy Wallet 下单")

	// 5. 使用 BaseSlug 获取当前 Bitcoin Up or Down 15m 市场
	fmt.Println("\n=== 获取当前 Bitcoin Up or Down 15m 市场 ===")
	fmt.Printf("Base Slug: %s\n", BaseSlug)
	fmt.Printf("当前时间: %s\n", time.Now().Format(time.RFC3339))

	selectedMarket, err := findCurrentMarketBySlug(ctx, sdk, BaseSlug, StepSeconds, time.Now())
	if err != nil {
		log.Fatalf("获取当前市场失败: %v", err)
	}

	fmt.Printf("\n市场问题: %s\n", selectedMarket.Question)
	fmt.Printf("Condition ID: %s\n", selectedMarket.ConditionID)
	if selectedMarket.Liquidity != "" {
		fmt.Printf("流动性: %s USDC\n", selectedMarket.Liquidity)
	} else if selectedMarket.LiquidityNum > 0 {
		fmt.Printf("流动性: %.2f USDC\n", selectedMarket.LiquidityNum)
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

	initialYesBalance, err := sdk.Polygon.GetTokenBalance(yesTokenIDInt, proxyAddress)
	if err != nil {
		log.Printf("查询 YES token 余额失败: %v", err)
		initialYesBalance = big.NewInt(0)
	}
	initialNoBalance, err := sdk.Polygon.GetTokenBalance(noTokenIDInt, proxyAddress)
	if err != nil {
		log.Printf("查询 NO token 余额失败: %v", err)
		initialNoBalance = big.NewInt(0)
	}

	fmt.Printf("YES Token 余额: %s\n", formatBalance(initialYesBalance, 6))
	fmt.Printf("NO Token 余额: %s\n", formatBalance(initialNoBalance, 6))

	// 7. 执行双边买入（Taker 订单，立即成交）
	fmt.Println("\n=== 执行双边买入 (Taker 订单) ===")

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

	// Taker 订单：固定 5 份，需满足 $1 最低订单金额
	tradeSize := decimal.NewFromFloat(5.0)
	fmt.Printf("目标购买数量: %s 份 (Taker 订单)\n", tradeSize.String())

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

	// 创建 Taker 买单（价格略高于市场价确保立即成交）
	yesBuyPrice := yesPrice.Price.Mul(decimal.NewFromFloat(1.05))
	noBuyPrice := noPrice.Price.Mul(decimal.NewFromFloat(1.05))

	// 确保价格在有效范围内 (tickSize <= price <= 1 - tickSize)
	maxPrice := decimal.NewFromInt(1).Sub(yesTickSize.TickSize)
	if yesBuyPrice.GreaterThan(maxPrice) {
		yesBuyPrice = maxPrice
	}
	if noBuyPrice.GreaterThan(maxPrice) {
		noBuyPrice = maxPrice
	}

	// 配置 Proxy Wallet（如果有的话）
	funder := cfg.ProxyWallet.Address
	signatureType := auth.SignatureType(cfg.EOA.SignatureType)

	// === 步骤 1: 买入 YES 并等待成交 ===
	fmt.Println("\n--- 步骤 1: 买入 YES ---")
	yesOrder := &trading.CreateOrderRequest{
		TokenID:       yesTokenID,
		Side:          trading.OrderSideBuy,
		Price:         yesBuyPrice,
		Size:          tradeSize,
		Type:          trading.OrderTypeGTC,
		FeeRateBps:    yesFeeRate,
		Nonce:         "0",
		IsNegRisk:     yesNegRisk,
		TickSize:      yesTickSize.TickSize,
		Funder:        funder,
		SignatureType: signatureType,
	}

	fmt.Printf("YES 买单: %s @ %s\n", tradeSize.String(), yesBuyPrice.String())
	yesResp, err := sdk.Trading.CreateOrder(ctx, yesOrder)
	if err != nil {
		log.Fatalf("创建 YES 买单失败: %v", err)
	}
	fmt.Printf("✓ YES 订单创建成功 (Order ID: %s)\n", yesResp.OrderID)

	// 等待 YES 订单成交
	fmt.Println("等待 YES 订单成交...")
	yesOrderStatus, err := waitForOrderFill(ctx, sdk.Trading, yesResp.OrderID, 30*time.Second)
	if err != nil {
		fmt.Printf("YES 订单未完全成交: %v\n", err)
		if yesOrderStatus != nil && yesOrderStatus.IsActive() {
			sdk.Trading.CancelOrder(ctx, yesResp.OrderID)
			fmt.Println("已取消 YES 订单")
		}
		log.Fatal("YES 订单未成交，终止测试")
	}
	fmt.Printf("✓ YES 订单成交完成 (成交: %s)\n", yesOrderStatus.SizeMatched.String())

	// === 步骤 2: 买入 NO 并等待成交 ===
	fmt.Println("\n--- 步骤 2: 买入 NO ---")

	// 重新获取 NO 价格（可能已变化）
	noPrice, err = sdk.Trading.GetPrice(ctx, noTokenID, trading.OrderSideBuy)
	if err != nil {
		log.Fatalf("获取 NO 价格失败: %v", err)
	}
	noBuyPrice = noPrice.Price.Mul(decimal.NewFromFloat(1.05))
	noMaxPrice := decimal.NewFromInt(1).Sub(noTickSize.TickSize)
	if noBuyPrice.GreaterThan(noMaxPrice) {
		noBuyPrice = noMaxPrice
	}

	noOrder := &trading.CreateOrderRequest{
		TokenID:       noTokenID,
		Side:          trading.OrderSideBuy,
		Price:         noBuyPrice,
		Size:          tradeSize,
		Type:          trading.OrderTypeGTC,
		FeeRateBps:    noFeeRate,
		Nonce:         "0",
		IsNegRisk:     noNegRisk,
		TickSize:      noTickSize.TickSize,
		Funder:        funder,
		SignatureType: signatureType,
	}

	fmt.Printf("NO 买单: %s @ %s\n", tradeSize.String(), noBuyPrice.String())
	noResp, err := sdk.Trading.CreateOrder(ctx, noOrder)
	if err != nil {
		log.Fatalf("创建 NO 买单失败: %v", err)
	}
	fmt.Printf("✓ NO 订单创建成功 (Order ID: %s)\n", noResp.OrderID)

	// 等待 NO 订单成交
	fmt.Println("等待 NO 订单成交...")
	noOrderStatus, err := waitForOrderFill(ctx, sdk.Trading, noResp.OrderID, 30*time.Second)
	if err != nil {
		fmt.Printf("NO 订单未完全成交: %v\n", err)
		if noOrderStatus != nil && noOrderStatus.IsActive() {
			sdk.Trading.CancelOrder(ctx, noResp.OrderID)
			fmt.Println("已取消 NO 订单")
		}
		log.Fatal("NO 订单未成交，终止测试")
	}
	fmt.Printf("✓ NO 订单成交完成 (成交: %s)\n", noOrderStatus.SizeMatched.String())

	// === 步骤 3: 查询余额并准备 Merge ===
	fmt.Println("\n--- 步骤 3: 查询余额 ---")
	fmt.Println("等待区块确认 (5 秒)...")
	time.Sleep(5 * time.Second)
	fmt.Printf("查询地址: %s\n", proxyAddress.Hex())

	afterYesBalance, err := sdk.Polygon.GetTokenBalance(yesTokenIDInt, proxyAddress)
	if err != nil {
		log.Fatalf("查询 YES token 余额失败: %v", err)
	}
	afterNoBalance, err := sdk.Polygon.GetTokenBalance(noTokenIDInt, proxyAddress)
	if err != nil {
		log.Fatalf("查询 NO token 余额失败: %v", err)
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
		log.Fatal("持仓不足，无法执行 Merge 测试")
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

	// 设置 Proxy Wallet 地址（如果配置了的话）
	if cfg.ProxyWallet.Address != "" {
		proxyAddr := common.HexToAddress(cfg.ProxyWallet.Address)
		gaslessClient.SetProxyWallet(proxyAddr)
		fmt.Printf("已设置 Proxy Wallet: %s\n", proxyAddr.Hex())
	}

	fmt.Println("\n执行 Merge (Gasless 模式，无需支付 gas)...")
	fmt.Printf("YES Token ID: %s\n", yesTokenIDInt.String())
	fmt.Printf("NO Token ID: %s\n", noTokenIDInt.String())
	startTime := time.Now()

	// 使用实际的 token ID（从市场获取），而不是从 conditionID 计算
	response, err := gaslessClient.MergePositionGaslessWithTokens(conditionID, mergeAmount, yesTokenIDInt, noTokenIDInt)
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

	finalYesBalance, err := sdk.Polygon.GetTokenBalance(yesTokenIDInt, proxyAddress)
	if err != nil {
		log.Printf("查询最终 YES token 余额失败: %v", err)
		finalYesBalance = afterYesBalance
	}
	finalNoBalance, err := sdk.Polygon.GetTokenBalance(noTokenIDInt, proxyAddress)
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
		diff := finalBalance.Balance.Sub(clobBalance.Balance)
		fmt.Printf("\nUSDC 余额: %s (%s)\n",
			finalBalance.Balance.String(),
			formatDecimal(diff))
	}

	// 12. 测试总结
	fmt.Println("\n=== 测试总结 ===")
	fmt.Println("✓ YES 买入成功")
	fmt.Println("✓ NO 买入成功")
	fmt.Println("✓ MergePositionGasless 执行成功")
	fmt.Println("✓ Gasless 模式无需支付 gas 费")
	fmt.Printf("✓ 交易哈希: https://polygonscan.com/tx/%s\n", response.TxHash.Hex())

	fmt.Println("\n测试完成!")
}

// Helper functions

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

// findCurrentMarketBySlug 根据 BaseSlug 和当前时间找到当前活跃的市场
func findCurrentMarketBySlug(ctx context.Context, sdk *polymarket.SDK, baseSlug string, stepSeconds int64, now time.Time) (*market.Market, error) {
	base, err := sdk.Markets.GetMarketBySlug(ctx, baseSlug)
	if err != nil {
		return nil, fmt.Errorf("base slug not found: %w", err)
	}
	baseEnd, err := base.GetEndDate()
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
			fmt.Printf("✓ 找到当前市场: %s\n", slug)
			return m, nil
		}
	}

	return nil, fmt.Errorf("current market not found for base slug %s", baseSlug)
}

// parseSlugEpoch 解析 slug，提取时间戳和前缀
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

// getMarketWindow 获取市场的开盘和收盘时间
func getMarketWindow(m *market.Market) (time.Time, time.Time) {
	endDate, _ := m.GetEndDate()
	var startDate time.Time
	if m.EventStartTime != "" {
		if t, err := m.GetEventStartTime(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() {
		if t, err := m.GetStartDate(); err == nil {
			startDate = t
		}
	}
	if startDate.IsZero() && !endDate.IsZero() {
		startDate = endDate.Add(-15 * time.Minute)
	}
	return startDate, endDate
}

// waitForOrderFill 等待订单成交，返回订单状态
func waitForOrderFill(ctx context.Context, client trading.Client, orderID string, timeout time.Duration) (*trading.Order, error) {
	deadline := time.Now().Add(timeout)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			order, err := client.GetOrder(ctx, orderID)
			if err != nil {
				fmt.Printf("  查询订单状态失败: %v\n", err)
				continue
			}

			fmt.Printf("  订单状态: %s (成交: %s/%s)\n",
				order.Status,
				order.SizeMatched.String(),
				order.OriginalSize.String())

			// 检查是否已成交或部分成交足够
			if order.Status == trading.OrderStatusMatched {
				return order, nil
			}

			// 检查是否已取消
			if order.Status == trading.OrderStatusCanceled {
				return order, fmt.Errorf("订单已取消")
			}

			// 检查超时
			if time.Now().After(deadline) {
				return order, fmt.Errorf("等待超时")
			}
		}
	}
}
