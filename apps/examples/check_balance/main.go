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
	fmt.Println("此工具用于展示 Polymarket 体系下的三种不同余额：")
	fmt.Println("1. CLOB 交易余额 - 交易所认可的可用资金")
	fmt.Println("2. EOA 链上余额 - 您的钱包私钥直接持有的资金")
	fmt.Println("3. Proxy 链上余额 - 您的智能合约账户（真实资产所在地）")
	fmt.Println()

	// 加载配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}

	// 创建 SDK (配置 Builder 凭证以支持 Gasless 查询与操作)
	sdkConfig := polymarket.DefaultConfig()
	sdk, err := polymarket.NewSDK(sdkConfig, cfg.EOA.PrivateKey, cfg.EOA.SignatureType, &cfg.Builder)
	if err != nil {
		log.Fatalf("创建 SDK 失败: %v", err)
	}
	defer sdk.Close()

	ctx := context.Background()

	// 地址信息
	eoaAddress := sdk.GetAddress()
	proxyAddress := cfg.ProxyWallet.Address
	if proxyAddress == "" {
		proxyAddress = cfg.Builder.Address // Fallback
	}

	fmt.Println("📍 地址信息:")
	fmt.Printf("  • EOA 地址 (控制器):    %s\n", eoaAddress)
	fmt.Printf("  • Proxy 地址 (资产库):  %s\n\n", proxyAddress)

	fmt.Println("======================================================================")
	fmt.Println()

	// 1. 查询 CLOB 交易系统余额
	fmt.Println("1️⃣  CLOB 交易余额 (Trading API)")
	fmt.Println("   --------------------------------")

	// 先确保有 Trading 凭证
	_, err = sdk.Trading.CreateOrDeriveAPICredentials(ctx)
	if err != nil {
		fmt.Printf("   ⚠️  无法获取 Trading 凭证: %v\n", err)
		fmt.Println("   原因: 账户未在 Polymarket 注册")
	} else {
		clobBalance, err := sdk.Trading.GetCollateralBalance(ctx)
		if err != nil {
			fmt.Printf("   ❌ 查询失败: %v\n\n", err)
		} else {
			fmt.Printf("   💰 USDC 余额:  %s USDC\n", clobBalance.Balance)
			fmt.Printf("   🔓 USDC 授权:  %s USDC\n", clobBalance.Allowance)
			fmt.Println()
			fmt.Println("   📝 说明: 这是撮合引擎看到的'可用资金'。")
			fmt.Println("           实质是 Proxy Wallet 中已授权给交易所合约的资金。")
			fmt.Println("           下单/接单时使用此余额。")
		}
	}

	fmt.Println()
	fmt.Println("======================================================================")
	fmt.Println()

	// 2. 查询 EOA 链上余额
	fmt.Println("2️⃣  EOA 链上余额 (Polygon RPC)")
	fmt.Println("   --------------------------------")

	eoaAddr := common.HexToAddress(eoaAddress)
	eoaUSDC, err := sdk.Polygon.GetUSDCBalance(eoaAddr)
	if err != nil {
		fmt.Printf("   ❌ 查询失败: %v\n\n", err)
	} else {
		fmt.Printf("   💰 USDC 余额:  %s USDC\n", formatUSDC(eoaUSDC))
		fmt.Println()
		fmt.Println("   📝 说明: 这是您私钥地址直接持有的资金。")
		fmt.Println("           通常用于充值 (Deposit) 到 Proxy Wallet。")
		fmt.Println("           在此处的资金无法直接用于下单交易。")
	}

	fmt.Println()
	fmt.Println("======================================================================")
	fmt.Println()

	// 3. 查询 Proxy Wallet 链上余额
	fmt.Println("3️⃣  Proxy 链上余额 (Polygon RPC)")
	fmt.Println("   --------------------------------")

	proxyAddr := common.HexToAddress(proxyAddress)
	proxyUSDC, err := sdk.Polygon.GetUSDCBalance(proxyAddr)
	if err != nil {
		fmt.Printf("   ❌ 查询失败: %v\n\n", err)
	} else {
		fmt.Printf("   💰 USDC 余额:  %s USDC\n", formatUSDC(proxyUSDC))
		fmt.Println()
		fmt.Println("   📝 说明: 【核心资产账户】")
		fmt.Println("           这是您在 Polymarket 的真实资金库。")
		fmt.Println("           - 存放交易资金")
		fmt.Println("           - 存放持仓 Token (YES/NO)")
		fmt.Println("           - 执行链上操作 (Split/Merge/Redeem)")
	}

	fmt.Println()
	fmt.Println("======================================================================")
	fmt.Println()

	// 总结
	fmt.Println("💡 总结:")
	fmt.Println("   EOA 是'老板' (签名)，Proxy 是'金库' (存钱)，CLOB 是'账本' (记账)。")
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
