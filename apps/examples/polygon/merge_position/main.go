package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/polymarket/go-sdk/internal/polygon"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/config"
)

const (
	// TODO: set the market slug you want to merge
	MarketSlug = "btc-updown-15m-1769534100"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if MarketSlug == "" || MarketSlug == "REPLACE_ME_WITH_MARKET_SLUG" {
		log.Fatal("please set MarketSlug to the target market slug")
	}

	cfg, err := config.LoadConfig()
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}
	if cfg.EOA.PrivateKey == "" {
		log.Fatal("EOA private key is required in confidential/config.json")
	}
	if cfg.Builder.APIKey == "" || cfg.Builder.Secret == "" || cfg.Builder.Passphrase == "" {
		log.Fatal("builder credentials are required in confidential/config.json")
	}

	fmt.Println("AccountConfig check:")
	fmt.Printf("  EOA address: %s\n", cfg.EOA.Address)
	fmt.Printf("  Proxy wallet: %s\n", cfg.ProxyWallet.Address)
	fmt.Printf("  Builder address: %s\n", cfg.Builder.Address)
	fmt.Printf("  Builder api_key length: %d\n", len(cfg.Builder.APIKey))
	fmt.Printf("  Builder secret length: %d\n", len(cfg.Builder.Secret))
	fmt.Printf("  Builder passphrase length: %d\n", len(cfg.Builder.Passphrase))

	sdkConfig := config.DefaultConfig()
	sdk, err := polymarket.NewSDK(ctx, sdkConfig, cfg.EOA.PrivateKey, cfg.EOA.SignatureType, &cfg.Builder)
	if err != nil {
		log.Fatalf("failed to create SDK: %v", err)
	}
	defer sdk.Close()

	market, err := sdk.Markets.GetMarketBySlug(ctx, MarketSlug)
	if err != nil {
		log.Fatalf("failed to load market by slug: %v", err)
	}

	fmt.Printf("\nMarket: %s\n", market.Question)
	fmt.Printf("ConditionID: %s\n", market.ConditionID)
	fmt.Printf("Market ID: %s\n", market.ID)
	fmt.Printf("Slug: %s\n", market.Slug)

	yesTokenID, noTokenID, err := market.GetYesNoTokenIDs()
	if err != nil {
		log.Fatalf("failed to get YES/NO token IDs: %v", err)
	}
	fmt.Printf("YES Token ID: %s\n", yesTokenID.String())
	fmt.Printf("NO Token ID: %s\n", noTokenID.String())

	relayerClient, ok := sdk.Polygon.(*polygon.RelayerClient)
	if !ok {
		log.Fatal("Polygon client is not RelayerClient")
	}

	proxyAddress := common.HexToAddress(cfg.ProxyWallet.Address)
	conditionID := common.HexToHash(market.ConditionID)

	// 1. Check initial balances
	fmt.Println("\n--- Initial Balances ---")
	yesBal, noBal := printTokenBalances(relayerClient, yesTokenID, noTokenID, proxyAddress)

	// Calculate merge amount as min(yesBal, noBal) to maximize merge
	mergeAmount := yesBal
	if noBal.Cmp(yesBal) < 0 {
		mergeAmount = noBal
	}

	if mergeAmount.Sign() <= 0 {
		log.Fatal("no tokens available to merge (both YES and NO balances must be > 0)")
	}

	fmt.Printf("\nMerge amount (min of YES/NO): %s\n", formatBalance(mergeAmount, 6))

	// 2. Execute Merge
	fmt.Println("\nSubmitting merge...")
	var resp *polygon.GaslessResponse
	if market.IsNegRisk() {
		resp, err = relayerClient.MergePositionGaslessWithTokensNegRisk(conditionID, mergeAmount, yesTokenID, noTokenID)
	} else {
		resp, err = relayerClient.MergePositionGaslessWithTokens(conditionID, mergeAmount, yesTokenID, noTokenID)
	}
	if err != nil {
		log.Fatalf("merge failed: %v", err)
	}

	fmt.Println("Merge submitted")
	fmt.Printf("  TxHash: %s\n", resp.TxHash.Hex())
	fmt.Printf("  Status: %s\n", resp.Status)

	// 3. Wait and check final balances
	fmt.Println("\nWaiting 5 seconds for block updates...")
	time.Sleep(5 * time.Second)

	fmt.Println("\n--- Final Balances ---")
	printTokenBalances(relayerClient, yesTokenID, noTokenID, proxyAddress)
}

func printTokenBalances(client *polygon.RelayerClient, yesID, noID *big.Int, address common.Address) (*big.Int, *big.Int) {
	var yesBal, noBal *big.Int

	yesBal, err := client.GetTokenBalance(yesID, address)
	if err != nil {
		fmt.Printf("Failed to get YES balance: %v\n", err)
		yesBal = big.NewInt(0)
	} else {
		fmt.Printf("YES Balance: %s\n", formatBalance(yesBal, 6))
	}

	noBal, err = client.GetTokenBalance(noID, address)
	if err != nil {
		fmt.Printf("Failed to get NO balance: %v\n", err)
		noBal = big.NewInt(0)
	} else {
		fmt.Printf("NO Balance:  %s\n", formatBalance(noBal, 6))
	}

	return yesBal, noBal
}

func formatBalance(amount *big.Int, decimals int) string {
	divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	whole := new(big.Int).Div(amount, divisor)
	remainder := new(big.Int).Mod(amount, divisor)
	return fmt.Sprintf("%s.%0*d", whole.String(), decimals, remainder)
}
