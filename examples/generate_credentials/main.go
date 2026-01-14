package main

import (
	"context"
	"fmt"
	"log"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/auth"
	"github.com/polymarket/go-sdk/internal/config"
)

func main() {
	fmt.Println("=== Trading API 凭证测试工具 ===\n")
	fmt.Println("⚠️  重要说明:")
	fmt.Println("   • 本工具测试的是 Trading API Key（L2 凭证）")
	fmt.Println("   • Trading API Key 由 L1 私钥自动衍生，SDK 自动管理")
	fmt.Println()
	fmt.Println("   • Builder API Key 需从网站获取，无法通过代码生成")
	fmt.Println("   • 访问: https://polymarket.com/settings?tab=builder")
	fmt.Println()

	// 1. 加载现有配置
	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("❌ 加载配置失败: %v", err)
	}

	eoaAddress := cfg.EOA.Address
	fmt.Printf("钱包地址 (EOA): %s\n", eoaAddress)
	fmt.Printf("私钥 (前10位): %s...\n\n", cfg.EOA.PrivateKey[:10])

	// 2. 创建 L1 签名器
	l1Signer, err := auth.NewL1Signer(cfg.EOA.PrivateKey, polymarket.ChainID)
	if err != nil {
		log.Fatalf("❌ 创建 L1 签名器失败: %v", err)
	}

	// 验证地址匹配
	derivedAddress := l1Signer.GetAddressChecksum()
	if eoaAddress != derivedAddress {
		fmt.Printf("⚠️  警告: 配置地址与私钥不匹配\n")
		fmt.Printf("   配置: %s\n", eoaAddress)
		fmt.Printf("   实际: %s\n", derivedAddress)
		fmt.Println("   请运行: go run examples/verify_config/main.go")
		fmt.Println()
	}

	fmt.Println("正在测试 Trading API 凭证生成...")
	fmt.Println("这需要与 Polymarket API 通信，可能需要几秒钟...\n")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 3. 尝试衍生凭证（推荐方式）
	fmt.Println("1️⃣ 测试 Derive API Key (nonce=0)")
	creds, err := l1Signer.DeriveAPICredentials(ctx, polymarket.CLOBEndpoint, 0)
	if err != nil {
		fmt.Printf("   ❌ 衍生失败: %v\n\n", err)
		fmt.Println("   说明: Derive 通常用于已注册账户找回凭证")
		fmt.Println("         如果是新账户，这个错误是正常的\n")

		// 4. 衍生失败，尝试创建新凭证
		fmt.Println("2️⃣ 测试 Create API Key")
		creds, err = l1Signer.CreateAPICredentials(ctx, polymarket.CLOBEndpoint)
		if err != nil {
			fmt.Printf("   ❌ 创建失败: %v\n\n", err)

			// 分析错误
			errMsg := err.Error()
			if contains(errMsg, "400") || contains(errMsg, "Could not create api key") {
				fmt.Println("   ⚠️  账户未注册")
				fmt.Println()
				fmt.Println("   解决方案:")
				fmt.Println("   1. 访问 https://polymarket.com")
				fmt.Printf("   2. 连接钱包地址: %s\n", derivedAddress)
				fmt.Println("   3. 完成账户注册流程")
				fmt.Println("   4. 再次运行此工具")
				fmt.Println()
				fmt.Println("   详细诊断: go run examples/diagnose_account/main.go")
			}
			return
		}
		fmt.Println("   ✓ 创建成功")
	} else {
		fmt.Println("   ✓ 衍生成功")
	}

	fmt.Println()
	fmt.Println("=== Trading API 凭证 (L2) ===")
	fmt.Printf("API Key:    %s\n", creds.APIKey)
	fmt.Printf("Secret:     %s (长度: %d)\n", maskSecret(creds.Secret), len(creds.Secret))
	fmt.Printf("Passphrase: %s\n", creds.Passphrase)
	fmt.Println()

	fmt.Println("✅ Trading API 凭证测试成功!")
	fmt.Println()
	fmt.Println("📝 重要提示:")
	fmt.Println("   • 这些凭证不需要保存（SDK 每次自动衍生）")
	fmt.Println("   • 可以直接运行: go run examples/trading/main.go")
	fmt.Println()
	fmt.Println("   • 如需 Gasless 操作，需要配置 Builder API Key:")
	fmt.Println("     访问 https://polymarket.com/settings?tab=builder")
	fmt.Println("     然后保存到 confidential/config.json 的 builder 字段")
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && findSubstring(s, substr)
}

func findSubstring(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func maskSecret(secret string) string {
	if len(secret) <= 8 {
		return "***"
	}
	return secret[:4] + "..." + secret[len(secret)-4:]
}
