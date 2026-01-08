package polygon

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// ERC-20 balanceOf function signature:
// function balanceOf(address account) external view returns (uint256)

// ERC-20 allowance function signature:
// function allowance(address owner, address spender) external view returns (uint256)

// ERC-20 approve function signature:
// function approve(address spender, uint256 amount) external returns (bool)

// ERC-1155 balanceOf function signature:
// function balanceOf(address account, uint256 id) external view returns (uint256)

var (
	balanceOfMethodID    = []byte{0x70, 0xa0, 0x82, 0x31} // balanceOf(address)
	allowanceMethodID    = []byte{0xdd, 0x62, 0xed, 0x3e} // allowance(address,address)
	approveMethodID      = []byte{0x09, 0x5e, 0xa7, 0xb3} // approve(address,uint256)
	balanceOf1155MethodID = []byte{0x00, 0xfd, 0xd5, 0x8e} // balanceOf(address,uint256)
)

// GetPOLBalance returns the POL (Polygon native token) balance
func (c *StandardClient) GetPOLBalance() (*big.Int, error) {
	ctx := context.Background()
	balance, err := c.client.BalanceAt(ctx, c.address, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get POL balance: %w", err)
	}
	return balance, nil
}

// GetUSDCBalance returns the USDC (ERC-20) balance for an address
func (c *StandardClient) GetUSDCBalance(address common.Address) (*big.Int, error) {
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
func (c *StandardClient) GetTokenBalance(tokenID *big.Int, address common.Address) (*big.Int, error) {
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
func (c *StandardClient) GetUSDCAllowance(owner, spender common.Address) (*big.Int, error) {
	ctx := context.Background()

	// Encode allowance(address, address) call
	addressTy, _ := abi.NewType("address", "", nil)
	arguments := abi.Arguments{
		{Type: addressTy},
		{Type: addressTy},
	}

	packed, err := arguments.Pack(owner, spender)
	if err != nil {
		return nil, fmt.Errorf("failed to pack arguments: %w", err)
	}

	data := append(allowanceMethodID, packed...)

	// Call contract
	msg := ethereum.CallMsg{
		To:   &c.config.CollateralAddress,
		Data: data,
	}

	result, err := c.client.CallContract(ctx, msg, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to call allowance: %w", err)
	}

	// Decode result
	allowance := new(big.Int).SetBytes(result)
	return allowance, nil
}

// ApproveUSDC approves a spender to use USDC
func (c *StandardClient) ApproveUSDC(spender common.Address, amount *big.Int) (*types.Receipt, error) {
	ctx := context.Background()

	// Encode approve(address, uint256) call
	addressTy, _ := abi.NewType("address", "", nil)
	uint256Ty, _ := abi.NewType("uint256", "", nil)

	arguments := abi.Arguments{
		{Type: addressTy},
		{Type: uint256Ty},
	}

	packed, err := arguments.Pack(spender, amount)
	if err != nil {
		return nil, fmt.Errorf("failed to pack arguments: %w", err)
	}

	data := append(approveMethodID, packed...)

	// Create and send transaction
	auth, err := c.newTransactor(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create transactor: %w", err)
	}

	tx := types.NewTransaction(
		auth.Nonce.Uint64(),
		c.config.CollateralAddress,
		big.NewInt(0), // No value transfer
		auth.GasLimit,
		auth.GasPrice,
		data,
	)

	signedTx, err := types.SignTx(tx, types.NewEIP155Signer(c.chainID), c.privateKey)
	if err != nil {
		return nil, fmt.Errorf("failed to sign transaction: %w", err)
	}

	err = c.client.SendTransaction(ctx, signedTx)
	if err != nil {
		return nil, fmt.Errorf("failed to send transaction: %w", err)
	}

	// Wait for confirmation
	receipt, err := c.waitForReceipt(ctx, signedTx.Hash())
	if err != nil {
		return nil, fmt.Errorf("approval transaction failed: %w", err)
	}

	return receipt, nil
}

// GetBalanceResult returns a formatted balance result
func (c *StandardClient) GetBalanceResult(tokenID *big.Int, address common.Address, decimals uint8) (*BalanceResult, error) {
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
func (c *StandardClient) GetAllBalances(tokenIDs []*big.Int) (map[string]*big.Int, error) {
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

// FormatBalance formats a balance value with proper decimals
func FormatBalance(balance *big.Int, decimals uint8) string {
	divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	whole := new(big.Int).Div(balance, divisor)
	remainder := new(big.Int).Mod(balance, divisor)

	if remainder.Sign() == 0 {
		return whole.String()
	}

	// Format with decimals
	return fmt.Sprintf("%s.%0*d", whole.String(), decimals, remainder)
}
