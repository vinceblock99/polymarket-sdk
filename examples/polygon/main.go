package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"os"

	"github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/polygon"
	"github.com/ethereum/go-ethereum/common"
)

func main() {
	// 从环境变量获取私钥
	privateKey := os.Getenv("PRIVATE_KEY")
	if privateKey == "" {
		log.Fatal("PRIVATE_KEY environment variable not set")
	}

	// 创建 SDK（默认启用 Gasless 模式）
	sdk, err := polymarket.NewSDK(nil, privateKey)
	if err != nil {
		log.Fatalf("Failed to create SDK: %v", err)
	}
	defer sdk.Close()

	ctx := context.Background()

	fmt.Println("=== Polymarket Polygon 功能示例 ===")
	fmt.Printf("钱包地址: %s\n\n", sdk.GetAddress())

	// 1. 查询余额
	fmt.Println("1. 查询余额")
	demonstrateBalanceQueries(sdk)
	fmt.Println()

	// 2. Split Position 示例
	fmt.Println("2. Split Position (USDC → YES + NO tokens)")
	demonstrateSplit(ctx, sdk)
	fmt.Println()

	// 3. Merge Position 示例
	fmt.Println("3. Merge Position (YES + NO → USDC)")
	demonstrateMerge(ctx, sdk)
	fmt.Println()

	// 4. Redeem Position 示例
	fmt.Println("4. Redeem Position (赎回获胜代币)")
	demonstrateRedeem(ctx, sdk)
	fmt.Println()

	// 5. 估算 Gas 节省
	fmt.Println("5. Gasless 模式 Gas 节省估算")
	demonstrateGasSavings(sdk)
}

func demonstrateBalanceQueries(sdk *polymarket.SDK) {
	// 查询 POL 余额
	polBalance, err := sdk.Polygon.GetPOLBalance()
	if err != nil {
		log.Printf("获取 POL 余额失败: %v", err)
	} else {
		fmt.Printf("POL 余额: %s POL\n", formatPOL(polBalance))
	}

	// 查询 USDC 余额
	address := common.HexToAddress(sdk.GetAddress())
	usdcBalance, err := sdk.Polygon.GetUSDCBalance(address)
	if err != nil {
		log.Printf("获取 USDC 余额失败: %v", err)
	} else {
		fmt.Printf("USDC 余额: %s USDC\n", formatUSDC(usdcBalance))
	}

	// 示例：查询条件代币余额
	// tokenID := big.NewInt(123456) // 替换为实际的 token ID
	// tokenBalance, err := sdk.Polygon.GetTokenBalance(tokenID, address)
	// if err != nil {
	// 	log.Printf("获取代币余额失败: %v", err)
	// } else {
	// 	fmt.Printf("Token %s 余额: %s\n", tokenID.String(), formatBalance(tokenBalance, 6))
	// }
}

func demonstrateSplit(ctx context.Context, sdk *polymarket.SDK) {
	// 注意：这里使用虚拟的 conditionID 作为示例
	// 实际使用时需要从市场数据中获取正确的 conditionID

	conditionID := common.HexToHash("0x1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef")
	amount := big.NewInt(1000000) // 1.0 USDC

	fmt.Printf("分割 %s USDC 为条件代币\n", formatUSDC(amount))
	fmt.Printf("Condition ID: %s\n", conditionID.Hex())

	// 检查 USDC 余额
	address := common.HexToAddress(sdk.GetAddress())
	usdcBalance, err := sdk.Polygon.GetUSDCBalance(address)
	if err != nil {
		log.Printf("检查余额失败: %v", err)
		return
	}

	if usdcBalance.Cmp(amount) < 0 {
		fmt.Printf("USDC 余额不足: 需要 %s, 拥有 %s\n", formatUSDC(amount), formatUSDC(usdcBalance))
		return
	}

	// 执行 Split (Gasless 模式)
	fmt.Println("执行 Split (Gasless 模式，无需支付 gas)...")

	// 使用类型断言访问 Gasless 客户端方法
	if gaslessClient, ok := sdk.Polygon.(*polygon.GaslessClient); ok {
		response, err := gaslessClient.SplitPositionGasless(conditionID, amount)
		if err != nil {
			log.Printf("Split 失败: %v", err)
			return
		}

		fmt.Printf("✓ Split 成功!\n")
		fmt.Printf("  交易哈希: %s\n", response.TxHash.Hex())
		fmt.Printf("  Gas 使用: %d (由 Polymarket 支付)\n", response.GasUsed)
		fmt.Printf("  区块高度: %d\n", response.BlockNumber)
	} else {
		// 标准模式
		receipt, err := sdk.Polygon.SplitPosition(conditionID, amount)
		if err != nil {
			log.Printf("Split 失败: %v", err)
			return
		}

		fmt.Printf("✓ Split 成功!\n")
		fmt.Printf("  交易哈希: %s\n", receipt.TxHash.Hex())
		fmt.Printf("  Gas 使用: %d\n", receipt.GasUsed)
	}

	fmt.Println("\n结果:")
	fmt.Printf("  -1.0 USDC\n")
	fmt.Printf("  +1.0 YES tokens\n")
	fmt.Printf("  +1.0 NO tokens\n")
}

func demonstrateMerge(ctx context.Context, sdk *polymarket.SDK) {
	conditionID := common.HexToHash("0x1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef")
	amount := big.NewInt(1000000) // 1.0 份

	fmt.Printf("合并 %s YES + %s NO → USDC\n", formatBalance(amount, 6), formatBalance(amount, 6))
	fmt.Printf("Condition ID: %s\n", conditionID.Hex())

	// 注意：实际使用时需要检查 YES 和 NO token 余额

	fmt.Println("执行 Merge (Gasless 模式)...")

	if gaslessClient, ok := sdk.Polygon.(*polygon.GaslessClient); ok {
		response, err := gaslessClient.MergePositionGasless(conditionID, amount)
		if err != nil {
			log.Printf("Merge 失败: %v", err)
			return
		}

		fmt.Printf("✓ Merge 成功!\n")
		fmt.Printf("  交易哈希: %s\n", response.TxHash.Hex())
		fmt.Printf("  Gas 节省: ~$0.02 (Gasless 模式)\n")
	}

	fmt.Println("\n结果:")
	fmt.Printf("  -1.0 YES tokens\n")
	fmt.Printf("  -1.0 NO tokens\n")
	fmt.Printf("  +1.0 USDC\n")
}

func demonstrateRedeem(ctx context.Context, sdk *polymarket.SDK) {
	conditionID := common.HexToHash("0x1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef")
	amount := big.NewInt(5000000) // 5.0 tokens

	fmt.Printf("赎回 %s 获胜代币\n", formatBalance(amount, 6))
	fmt.Printf("Condition ID: %s\n", conditionID.Hex())

	// 计算预期收益（扣除 0.8% 手续费）
	// 注意：这些函数需要从 ctf 包中导入或实现
	// netAmount := ctf.CalculateRedeemAmount(amount)
	// fee := ctf.EstimateRedeemFee(amount)

	fmt.Println("\n预期收益:")
	fmt.Printf("  理论收益: %s USDC\n", formatUSDC(amount))
	fmt.Printf("  手续费 (0.8%%): ~%s USDC\n", formatUSDC(big.NewInt(amount.Int64()*8/1000)))
	fmt.Printf("  实际收到: ~%s USDC\n", formatUSDC(big.NewInt(amount.Int64()*992/1000)))

	// 执行 Redeem
	fmt.Println("\n执行 Redeem...")

	// Redeem YES tokens (假设 YES 赢)
	receipt, err := sdk.Polygon.RedeemPosition(conditionID, []*big.Int{big.NewInt(1)})
	if err != nil {
		log.Printf("Redeem 失败: %v", err)
		return
	}

	fmt.Printf("✓ Redeem 成功!\n")
	fmt.Printf("  交易哈希: %s\n", receipt.TxHash.Hex())
}

func demonstrateGasSavings(sdk *polymarket.SDK) {
	gaslessClient, ok := sdk.Polygon.(*polygon.GaslessClient)
	if !ok {
		fmt.Println("当前未使用 Gasless 模式")
		return
	}

	methods := []string{"splitPosition", "mergePositions", "redeemPositions"}
	polPriceUSD := 0.13 // POL 价格 $0.13

	fmt.Println("方法               | Gas 成本 (POL) | Gas 成本 (USD) | Gasless 节省")
	fmt.Println("-------------------|----------------|----------------|-------------")

	for _, method := range methods {
		gasSavings, err := gaslessClient.EstimateGasSavings(method)
		if err != nil {
			continue
		}

		savingsUSD, _ := gaslessClient.GetGasSavingsUSD(method, polPriceUSD)

		fmt.Printf("%-18s | %-14s | $%-13.4f | ✓ 节省\n",
			method,
			formatPOL(gasSavings),
			savingsUSD,
		)
	}

	fmt.Println("\n总结:")
	fmt.Println("✓ Gasless 模式每笔交易节省 $0.01 - $0.05")
	fmt.Println("✓ 高频策略 (100 笔/天) 每月节省 $100 - $150")
	fmt.Println("✓ 无需持有 POL token")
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
