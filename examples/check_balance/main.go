package main

import (
	"context"
	"fmt"
	"log"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
)

func main() {
	fmt.Println("=== USDC 余额对比工具 ===\n")
	fmt.Println("这个工具展示三种不同的 USDC 余额：")
	fmt.Println("1. CLOB 交易系统余额（用于订单交易）")
	fmt.Println("2. EOA 链上余额（您的 Magic.link 钱包）")
	fmt.Println("3. Proxy Wallet 链上余额（智能合约钱包）")
	fmt.Println()

	// 加载配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 创建 SDK
	sdk, err := polymarket.NewSDK(nil, cfg.EOA.PrivateKey)
	if err != nil {
		log.Fatalf("创建 SDK 失败: %v", err)
	}
	defer sdk.Close()

	ctx := context.Background()

	// 地址信息
	eoaAddress := sdk.GetAddress()
	proxyAddress := cfg.ProxyWallet.Address
	if proxyAddress == "" {
		proxyAddress = cfg.Builder.Address
	}

	fmt.Println("地址信息:")
	fmt.Printf("  EOA 地址 (Magic.link):  %s\n", eoaAddress)
	fmt.Printf("  Proxy Wallet 地址:       %s\n\n", proxyAddress)

	fmt.Println("=" + "=======================" + "=======================" + "=======================")
	fmt.Println()

	// 1. 查询 CLOB 交易系统余额
	fmt.Println("1️⃣ CLOB 交易系统余额")
	fmt.Println("   (Trading API - 用于订单交易)")
	fmt.Println()

	// 先确保有 Trading 凭证
	_, err = sdk.Trading.CreateOrDeriveAPICredentials(ctx)
	if err != nil {
		fmt.Printf("   ⚠️  无法获取 Trading 凭证: %v\n", err)
		fmt.Println("   原因: 账户未在 Polymarket 注册")
		fmt.Println("   解决: 访问 https://polymarket.com 注册账户")
		fmt.Println()
	} else {
		clobBalance, err := sdk.Trading.GetCollateralBalance(ctx)
		if err != nil {
			fmt.Printf("   ❌ 查询失败: %v\n\n", err)
		} else {
			fmt.Printf("   ✓ USDC 余额:  %s USDC\n", clobBalance.Balance)
			fmt.Printf("   ✓ USDC 授权:  %s USDC\n", clobBalance.Allowance)
			fmt.Println()
			fmt.Println("   说明: 这是您在 Polymarket 交易所中的余额")
			fmt.Println("         可用于创建和取消订单")
			fmt.Println("         需要从 EOA 充值到 CLOB 系统")
			fmt.Println()
		}
	}

	fmt.Println("=" + "=======================" + "=======================" + "=======================")
	fmt.Println()

	// 2. 查询 EOA 链上余额
	fmt.Println("2️⃣ EOA 钱包链上余额")
	fmt.Println("   (Polygon 区块链 - 您的 Magic.link 钱包)")
	fmt.Println()

	eoaAddr := common.HexToAddress(eoaAddress)
	eoaUSDC, err := sdk.Polygon.GetUSDCBalance(eoaAddr)
	if err != nil {
		fmt.Printf("   ❌ 查询失败: %v\n\n", err)
	} else {
		fmt.Printf("   ✓ USDC 余额:  %s USDC\n", formatUSDC(eoaUSDC))
		fmt.Println()
		fmt.Println("   说明: 这是您 Magic.link 钱包中的链上 USDC")
		fmt.Println("         可用于:")
		fmt.Println("         - 充值到 CLOB 交易系统")
		fmt.Println("         - Split Position (铸造 tokens)")
		fmt.Println("         - 转账给其他人")
		fmt.Println()
	}

	fmt.Println("=" + "=======================" + "=======================" + "=======================")
	fmt.Println()

	// 3. 查询 Proxy Wallet 链上余额
	fmt.Println("3️⃣ Proxy Wallet 链上余额")
	fmt.Println("   (Polygon 区块链 - 智能合约钱包)")
	fmt.Println()

	proxyAddr := common.HexToAddress(proxyAddress)
	proxyUSDC, err := sdk.Polygon.GetUSDCBalance(proxyAddr)
	if err != nil {
		fmt.Printf("   ❌ 查询失败: %v\n\n", err)
	} else {
		fmt.Printf("   ✓ USDC 余额:  %s USDC\n", formatUSDC(proxyUSDC))
		fmt.Println()
		fmt.Println("   说明: 这是您的 Proxy Wallet 中的链上 USDC")
		fmt.Println("         通常来源于:")
		fmt.Println("         - Merge Position (销毁 tokens 后)")
		fmt.Println("         - Gasless 操作的结果")
		fmt.Println("         - 在 Polygonscan 看到的是这个地址的交易")
		fmt.Println()
	}

	fmt.Println("=" + "=======================" + "=======================" + "=======================")
	fmt.Println()

	// 总结
	fmt.Println("💡 关键区别总结:")
	fmt.Println()
	fmt.Println("┌─────────────────────┬──────────────┬─────────────────────────┐")
	fmt.Println("│ 余额类型            │ 查询方式      │ 用途                     │")
	fmt.Println("├─────────────────────┼──────────────┼─────────────────────────┤")
	fmt.Println("│ 1. CLOB 交易系统    │ Trading API  │ 网站订单交易             │")
	fmt.Println("│ 2. EOA 链上余额     │ Polygon API  │ 充值、Split、转账        │")
	fmt.Println("│ 3. Proxy 链上余额   │ Polygon API  │ Gasless 操作结果         │")
	fmt.Println("└─────────────────────┴──────────────┴─────────────────────────┘")
	fmt.Println()

	fmt.Println("⚠️  重要提示:")
	fmt.Println("   • Trading.GetCollateralBalance() = CLOB 系统余额（#1）")
	fmt.Println("   • Polygon.GetUSDCBalance(EOA) = EOA 链上余额（#2）")
	fmt.Println("   • Polygon.GetUSDCBalance(Proxy) = Proxy 链上余额（#3）")
	fmt.Println()
	fmt.Println("   这三个余额是完全独立的！")
	fmt.Println()
}

func formatUSDC(amount interface{}) string {
	switch v := amount.(type) {
	case *big.Int:
		if v == nil {
			return "0.000000"
		}
		// USDC has 6 decimals
		divisor := big.NewInt(1000000)
		wholePart := new(big.Int).Div(v, divisor)
		remainder := new(big.Int).Mod(v, divisor)
		return fmt.Sprintf("%s.%06d", wholePart.String(), remainder.Int64())
	case string:
		return v
	default:
		return fmt.Sprintf("%v", amount)
	}
}
