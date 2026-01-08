package polygon

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

// GaslessClient implements Client interface using Polymarket Builder for gasless transactions
type GaslessClient struct {
	*StandardClient // Embed standard client for balance queries
	builderEndpoint string
	httpClient      *http.Client
}

// NewGaslessClient creates a new Gasless Polygon client
func NewGaslessClient(privateKey string, config *Config) (*GaslessClient, error) {
	// Create standard client for queries
	standardClient, err := NewStandardClient(privateKey, config)
	if err != nil {
		return nil, err
	}

	if config.BuilderEndpoint == "" {
		config.BuilderEndpoint = "https://builder.polymarket.com"
	}

	return &GaslessClient{
		StandardClient:  standardClient,
		builderEndpoint: config.BuilderEndpoint,
		httpClient:      &http.Client{},
	}, nil
}

// SplitPositionGasless splits USDC into conditional tokens using Gasless mode
func (c *GaslessClient) SplitPositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error) {
	// Validate inputs
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}

	// Check USDC balance
	usdcBalance, err := c.GetUSDCBalance(c.address)
	if err != nil {
		return nil, fmt.Errorf("failed to check USDC balance: %w", err)
	}
	if usdcBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient USDC balance: have %s, need %s", usdcBalance.String(), amount.String())
	}

	// Prepare transaction data
	data, err := encodeSplitPosition(
		c.config.CollateralAddress,
		common.Hash{},
		conditionID,
		[]uint256{1, 2},
		amount,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to encode transaction: %w", err)
	}

	// Sign transaction for gasless submission
	signature, err := c.signGaslessTransaction("splitPosition", data)
	if err != nil {
		return nil, fmt.Errorf("failed to sign transaction: %w", err)
	}

	// Submit to Builder
	response, err := c.submitGaslessTransaction("splitPosition", data, signature)
	if err != nil {
		return nil, fmt.Errorf("failed to submit gasless transaction: %w", err)
	}

	return response, nil
}

// MergePositionGasless merges conditional tokens to USDC using Gasless mode
func (c *GaslessClient) MergePositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error) {
	// Validate inputs
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}

	// Get token IDs
	yesTokenID, noTokenID, err := c.getOutcomeTokenIDs(conditionID)
	if err != nil {
		return nil, fmt.Errorf("failed to get token IDs: %w", err)
	}

	// Check balances
	yesBalance, err := c.GetTokenBalance(yesTokenID, c.address)
	if err != nil {
		return nil, fmt.Errorf("failed to check YES balance: %w", err)
	}
	if yesBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient YES token balance")
	}

	noBalance, err := c.GetTokenBalance(noTokenID, c.address)
	if err != nil {
		return nil, fmt.Errorf("failed to check NO balance: %w", err)
	}
	if noBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient NO token balance")
	}

	// Prepare transaction data
	data, err := encodeMergePosition(
		c.config.CollateralAddress,
		common.Hash{},
		conditionID,
		[]uint256{1, 2},
		amount,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to encode transaction: %w", err)
	}

	// Sign and submit
	signature, err := c.signGaslessTransaction("mergePositions", data)
	if err != nil {
		return nil, fmt.Errorf("failed to sign transaction: %w", err)
	}

	response, err := c.submitGaslessTransaction("mergePositions", data, signature)
	if err != nil {
		return nil, fmt.Errorf("failed to submit gasless transaction: %w", err)
	}

	return response, nil
}

// signGaslessTransaction creates an EIP-712 signature for gasless transaction
func (c *GaslessClient) signGaslessTransaction(method string, data []byte) ([]byte, error) {
	// Create EIP-712 typed data for gasless transaction
	// This is a simplified version - actual implementation depends on Builder's requirements

	// Message hash (placeholder - actual implementation needs proper EIP-712 structure)
	messageHash := crypto.Keccak256Hash(
		[]byte(method),
		c.address.Bytes(),
		data,
	)

	// Sign the hash
	signature, err := crypto.Sign(messageHash.Bytes(), c.privateKey)
	if err != nil {
		return nil, fmt.Errorf("failed to sign: %w", err)
	}

	// Adjust V value for Ethereum signatures (27/28 instead of 0/1)
	if signature[64] < 27 {
		signature[64] += 27
	}

	return signature, nil
}

// submitGaslessTransaction submits a signed transaction to Polymarket Builder
func (c *GaslessClient) submitGaslessTransaction(method string, data []byte, signature []byte) (*GaslessResponse, error) {
	// Prepare request payload
	payload := map[string]interface{}{
		"method":    method,
		"from":      c.address.Hex(),
		"to":        c.config.CTFExchangeAddress.Hex(),
		"data":      hexutil.Encode(data),
		"signature": hexutil.Encode(signature),
		"chainId":   c.chainID.Int64(),
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}

	// Submit to Builder endpoint
	url := fmt.Sprintf("%s/v1/gasless/submit", c.builderEndpoint)
	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to submit transaction: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("gasless submission failed (status %d): %s", resp.StatusCode, string(body))
	}

	// Parse response
	var response GaslessResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}

	return &response, nil
}

// EstimateGasSavings estimates the gas cost saved by using Gasless mode
func (c *GaslessClient) EstimateGasSavings(method string) (*big.Int, error) {
	ctx := context.Background()

	// Get current gas price
	gasPrice, err := c.GetGasPrice(ctx)
	if err != nil {
		return nil, err
	}

	// Estimate gas usage based on method
	var gasEstimate uint64
	switch method {
	case "splitPosition":
		gasEstimate = 150000 // Approximate
	case "mergePositions":
		gasEstimate = 120000 // Approximate
	case "redeemPositions":
		gasEstimate = 100000 // Approximate
	default:
		gasEstimate = 100000
	}

	// Calculate cost: gasPrice * gasEstimate
	gasCost := new(big.Int).Mul(gasPrice, big.NewInt(int64(gasEstimate)))

	return gasCost, nil
}

// GetGasSavingsUSD estimates gas savings in USD (approximate)
func (c *GaslessClient) GetGasSavingsUSD(method string, polPriceUSD float64) (float64, error) {
	gasCostWei, err := c.EstimateGasSavings(method)
	if err != nil {
		return 0, err
	}

	// Convert Wei to POL (1 POL = 10^18 Wei)
	gasCostPOL := new(big.Float).Quo(
		new(big.Float).SetInt(gasCostWei),
		big.NewFloat(1e18),
	)

	gasCostPOLFloat, _ := gasCostPOL.Float64()
	gasCostUSD := gasCostPOLFloat * polPriceUSD

	return gasCostUSD, nil
}
