package polygon

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// CTF Exchange redeemPositions function signature:
// function redeemPositions(
//     IERC20 collateralToken,
//     bytes32 parentCollectionId,
//     bytes32 conditionId,
//     uint256[] calldata indexSets
// ) external

var (
	// redeemPositionsMethodID is the 4-byte method ID for redeemPositions
	redeemPositionsMethodID = []byte{0x3b, 0x56, 0xd8, 0x4f} // Placeholder
)

// RedeemPosition redeems winning conditional tokens for USDC after market resolution
// indexSets: Array of position IDs to redeem (e.g., [1] for YES, [2] for NO)
//
// Example:
//   - Market resolved: YES wins
//   - User holds 5 YES tokens
//   - Call RedeemPosition(conditionID, []*big.Int{big.NewInt(1)})
//   - Receives 5 USDC (minus 0.8% fee = 4.96 USDC)
func (c *StandardClient) RedeemPosition(conditionID common.Hash, indexSets []*big.Int) (*types.Receipt, error) {
	ctx := context.Background()

	// Validate inputs
	if len(indexSets) == 0 {
		return nil, fmt.Errorf("indexSets cannot be empty")
	}

	// Check if condition is resolved
	// In a real implementation, query the CTF contract to verify resolution
	// For now, we'll proceed assuming the caller knows the market is resolved

	// Prepare transaction data
	data, err := encodeRedeemPosition(
		c.config.CollateralAddress,
		common.Hash{}, // parentCollectionId
		conditionID,
		indexSets,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to encode transaction: %w", err)
	}

	// Create and send transaction
	auth, err := c.newTransactor(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create transactor: %w", err)
	}

	tx := types.NewTransaction(
		auth.Nonce.Uint64(),
		c.config.CTFExchangeAddress,
		auth.Value,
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
		return nil, fmt.Errorf("transaction failed: %w", err)
	}

	return receipt, nil
}

// encodeRedeemPosition encodes the redeemPositions function call
func encodeRedeemPosition(
	collateralToken common.Address,
	parentCollectionID common.Hash,
	conditionID common.Hash,
	indexSets []*big.Int,
) ([]byte, error) {
	addressTy, _ := abi.NewType("address", "", nil)
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	uint256SliceTy, _ := abi.NewType("uint256[]", "", nil)

	arguments := abi.Arguments{
		{Type: addressTy},
		{Type: bytes32Ty},
		{Type: bytes32Ty},
		{Type: uint256SliceTy},
	}

	packed, err := arguments.Pack(
		collateralToken,
		parentCollectionID,
		conditionID,
		indexSets,
	)
	if err != nil {
		return nil, err
	}

	data := append(redeemPositionsMethodID, packed...)
	return data, nil
}

// RedeemYES is a convenience function to redeem YES tokens
func (c *StandardClient) RedeemYES(conditionID common.Hash) (*types.Receipt, error) {
	return c.RedeemPosition(conditionID, []*big.Int{big.NewInt(1)})
}

// RedeemNO is a convenience function to redeem NO tokens
func (c *StandardClient) RedeemNO(conditionID common.Hash) (*types.Receipt, error) {
	return c.RedeemPosition(conditionID, []*big.Int{big.NewInt(2)})
}

// RedeemBoth redeems both YES and NO tokens (for unredeemed merged positions)
func (c *StandardClient) RedeemBoth(conditionID common.Hash) (*types.Receipt, error) {
	return c.RedeemPosition(conditionID, []*big.Int{big.NewInt(1), big.NewInt(2)})
}

// CalculateRedeemAmount calculates expected USDC after redeem (with 0.8% fee)
func CalculateRedeemAmount(tokenAmount *big.Int) *big.Int {
	// Fee = 0.8% = 80 basis points
	// Net = amount - (amount * 80 / 10000)

	fee := new(big.Int).Mul(tokenAmount, big.NewInt(80))
	fee.Div(fee, big.NewInt(10000))

	netAmount := new(big.Int).Sub(tokenAmount, fee)
	return netAmount
}

// EstimateRedeemFee estimates the redeem fee (0.8%)
func EstimateRedeemFee(tokenAmount *big.Int) *big.Int {
	fee := new(big.Int).Mul(tokenAmount, big.NewInt(80))
	fee.Div(fee, big.NewInt(10000))
	return fee
}
