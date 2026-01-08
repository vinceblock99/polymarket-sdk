package polygon

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestDefaultConfig(t *testing.T) {
	config := DefaultConfig()

	// Verify default values
	if config.ChainID != 137 {
		t.Errorf("expected chain ID 137, got %d", config.ChainID)
	}

	if config.RPCEndpoint == "" {
		t.Error("RPC endpoint should not be empty")
	}

	if config.CTFExchangeAddress == (common.Address{}) {
		t.Error("CTF Exchange address should not be zero")
	}

	if config.CollateralAddress == (common.Address{}) {
		t.Error("Collateral address should not be zero")
	}

	if config.ConditionalTokenAddress == (common.Address{}) {
		t.Error("Conditional Token address should not be zero")
	}

	// Verify contract addresses (Polygon Mainnet)
	expectedCTF := common.HexToAddress("0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e")
	if config.CTFExchangeAddress != expectedCTF {
		t.Errorf("expected CTF address %s, got %s", expectedCTF.Hex(), config.CTFExchangeAddress.Hex())
	}

	expectedUSDC := common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174")
	if config.CollateralAddress != expectedUSDC {
		t.Errorf("expected USDC address %s, got %s", expectedUSDC.Hex(), config.CollateralAddress.Hex())
	}
}

func TestConfigWithCustomValues(t *testing.T) {
	config := &Config{
		RPCEndpoint:             "https://custom-rpc.example.com",
		CTFExchangeAddress:      common.HexToAddress("0x1234567890123456789012345678901234567890"),
		CollateralAddress:       common.HexToAddress("0x0987654321098765432109876543210987654321"),
		ConditionalTokenAddress: common.HexToAddress("0xabcdefabcdefabcdefabcdefabcdefabcdefabcd"),
		ChainID:                 1, // Ethereum Mainnet
		GasLimit:                1000000,
		GasPrice:                big.NewInt(50000000000), // 50 Gwei
	}

	if config.ChainID != 1 {
		t.Errorf("expected chain ID 1, got %d", config.ChainID)
	}

	if config.GasLimit != 1000000 {
		t.Errorf("expected gas limit 1000000, got %d", config.GasLimit)
	}

	if config.GasPrice.Cmp(big.NewInt(50000000000)) != 0 {
		t.Errorf("expected gas price 50 Gwei, got %s", config.GasPrice.String())
	}
}

func TestTransactionOptions(t *testing.T) {
	nonce := uint64(42)
	opts := &TransactionOptions{
		GasLimit: 500000,
		GasPrice: big.NewInt(30000000000),
		Nonce:    &nonce,
		Value:    big.NewInt(0),
	}

	if opts.GasLimit != 500000 {
		t.Errorf("expected gas limit 500000, got %d", opts.GasLimit)
	}

	if opts.Nonce == nil || *opts.Nonce != 42 {
		t.Errorf("expected nonce 42, got %v", opts.Nonce)
	}

	if opts.GasPrice.Cmp(big.NewInt(30000000000)) != 0 {
		t.Errorf("expected gas price 30 Gwei, got %s", opts.GasPrice.String())
	}
}

func TestGaslessResponse(t *testing.T) {
	txHash := common.HexToHash("0x9efc8e34f0fa26a88ce18eb2807f7990cdfcccbdfb9efd75524c5e08c5232ed5")
	response := &GaslessResponse{
		TxHash:      txHash,
		Status:      "success",
		BlockNumber: 12345678,
		GasUsed:     543630,
	}

	if response.TxHash != txHash {
		t.Errorf("expected tx hash %s, got %s", txHash.Hex(), response.TxHash.Hex())
	}

	if response.Status != "success" {
		t.Errorf("expected status 'success', got '%s'", response.Status)
	}

	if response.GasUsed != 543630 {
		t.Errorf("expected gas used 543630, got %d", response.GasUsed)
	}
}

func TestBalanceResult(t *testing.T) {
	address := common.HexToAddress("0xD725dcABA82C194AA194BbD71f5298F36c7D2657")
	tokenID := big.NewInt(123456)
	balance := big.NewInt(5000000) // 5.0 tokens (6 decimals)

	result := &BalanceResult{
		Address:      address,
		TokenID:      tokenID,
		Balance:      balance,
		Decimals:     6,
		BalanceFloat: 5.0,
	}

	if result.Address != address {
		t.Errorf("address mismatch")
	}

	if result.TokenID.Cmp(tokenID) != 0 {
		t.Errorf("token ID mismatch")
	}

	if result.Balance.Cmp(balance) != 0 {
		t.Errorf("balance mismatch")
	}

	if result.BalanceFloat != 5.0 {
		t.Errorf("expected balance float 5.0, got %f", result.BalanceFloat)
	}
}
