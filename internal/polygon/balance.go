package polygon

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// ERC-20 balanceOf function signature:
// function balanceOf(address account) external view returns (uint256)

// ERC-1155 balanceOf function signature:
// function balanceOf(address account, uint256 id) external view returns (uint256)

var (
	balanceOfMethodID     = []byte{0x70, 0xa0, 0x82, 0x31} // balanceOf(address)
	balanceOf1155MethodID = []byte{0x00, 0xfd, 0xd5, 0x8e} // balanceOf(address,uint256)
)

// GetProxyWalletAddress returns the proxy wallet address that holds tokens
func (c *RelayerClient) GetProxyWalletAddress() common.Address {
	return c.proxyWallet
}

// GetPOLBalance returns the POL (Polygon native token) balance
func (c *RelayerClient) GetPOLBalance() (*big.Int, error) {
	ctx := context.Background()
	balance, err := c.client.BalanceAt(ctx, c.address, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get POL balance: %w", err)
	}
	return balance, nil
}

// GetGasPrice returns the current gas price from the RPC
func (c *RelayerClient) GetGasPrice(ctx context.Context) (*big.Int, error) {
	return c.client.SuggestGasPrice(ctx)
}

// GetUSDCBalance returns the USDC (ERC-20) balance for an address
func (c *RelayerClient) GetUSDCBalance(address common.Address) (*big.Int, error) {
	ctx := context.Background()

	// Encode balanceOf(address) call
	addressTy, _ := abi.NewType("address", "", nil)
	arguments := abi.Arguments{{Type: addressTy}}

	packed, err := arguments.Pack(address)
	if err != nil {
		return nil, fmt.Errorf("failed to pack arguments: %w", err)
	}

	data := append(balanceOfMethodID, packed...)

	// Call contract
	msg := ethereum.CallMsg{
		To:   &c.config.CollateralAddress,
		Data: data,
	}

	result, err := c.client.CallContract(ctx, msg, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to call balanceOf: %w", err)
	}

	// Decode result
	balance := new(big.Int).SetBytes(result)
	return balance, nil
}

// GetTokenBalance returns the conditional token (ERC-1155) balance
func (c *RelayerClient) GetTokenBalance(tokenID *big.Int, address common.Address) (*big.Int, error) {
	ctx := context.Background()

	// Encode balanceOf(address, uint256) call for ERC-1155
	addressTy, _ := abi.NewType("address", "", nil)
	uint256Ty, _ := abi.NewType("uint256", "", nil)

	arguments := abi.Arguments{
		{Type: addressTy},
		{Type: uint256Ty},
	}

	packed, err := arguments.Pack(address, tokenID)
	if err != nil {
		return nil, fmt.Errorf("failed to pack arguments: %w", err)
	}

	data := append(balanceOf1155MethodID, packed...)

	// Call contract
	msg := ethereum.CallMsg{
		To:   &c.config.ConditionalTokenAddress,
		Data: data,
	}

	result, err := c.client.CallContract(ctx, msg, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to call balanceOf: %w", err)
	}

	// Decode result
	balance := new(big.Int).SetBytes(result)
	return balance, nil
}

// GetUSDCAllowance returns the USDC allowance granted to a spender
// GetBalanceResult returns a formatted balance result
func (c *RelayerClient) GetBalanceResult(tokenID *big.Int, address common.Address, decimals uint8) (*BalanceResult, error) {
	balance, err := c.GetTokenBalance(tokenID, address)
	if err != nil {
		return nil, err
	}

	// Convert to float64
	divisor := new(big.Float).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil))
	balanceBig := new(big.Float).SetInt(balance)
	balanceFloat, _ := new(big.Float).Quo(balanceBig, divisor).Float64()

	return &BalanceResult{
		Address:      address,
		TokenID:      tokenID,
		Balance:      balance,
		Decimals:     decimals,
		BalanceFloat: balanceFloat,
	}, nil
}

// GetAllBalances returns POL, USDC, and conditional token balances
func (c *RelayerClient) GetAllBalances(tokenIDs []*big.Int) (map[string]*big.Int, error) {
	balances := make(map[string]*big.Int)

	// Get POL balance
	polBalance, err := c.GetPOLBalance()
	if err != nil {
		return nil, fmt.Errorf("failed to get POL balance: %w", err)
	}
	balances["POL"] = polBalance

	// Get USDC balance
	usdcBalance, err := c.GetUSDCBalance(c.address)
	if err != nil {
		return nil, fmt.Errorf("failed to get USDC balance: %w", err)
	}
	balances["USDC"] = usdcBalance

	// Get conditional token balances
	for _, tokenID := range tokenIDs {
		balance, err := c.GetTokenBalance(tokenID, c.address)
		if err != nil {
			return nil, fmt.Errorf("failed to get token balance for %s: %w", tokenID.String(), err)
		}
		balances[fmt.Sprintf("Token_%s", tokenID.String())] = balance
	}

	return balances, nil
}

// EstimateGasSavings estimates the gas cost saved by using Gasless mode
func (c *RelayerClient) EstimateGasSavings(method string) (*big.Int, error) {
	ctx := context.Background()

	// Get current gas price
	gasPrice, err := c.GetGasPrice(ctx)
	if err != nil {
		return nil, err
	}

	// Estimate gas usage based on method
	var gasEstimate uint64
	switch method {
	case "splitPosition", "split":
		gasEstimate = 150000 // Approximate
	case "mergePositions", "merge":
		gasEstimate = 120000 // Approximate
	case "redeemPositions", "redeem":
		gasEstimate = 100000 // Approximate
	default:
		gasEstimate = 100000
	}

	// Calculate cost: gasPrice * gasEstimate
	gasCost := new(big.Int).Mul(gasPrice, big.NewInt(int64(gasEstimate)))

	return gasCost, nil
}

// GetGasSavingsUSD estimates gas savings in USD (approximate)
func (c *RelayerClient) GetGasSavingsUSD(method string, polPriceUSD float64) (float64, error) {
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

// FormatBalance formats a balance value with proper decimals
func FormatBalance(balance *big.Int, decimals uint8) string {
	divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	whole := new(big.Int).Div(balance, divisor)
	remainder := new(big.Int).Mod(balance, divisor)

	// Always show decimals for consistency
	return fmt.Sprintf("%s.%0*d", whole.String(), decimals, remainder)
}
