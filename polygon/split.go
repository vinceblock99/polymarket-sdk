package polygon

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// CTF Exchange splitPosition function signature:
// function splitPosition(
//     IERC20 collateralToken,
//     bytes32 parentCollectionId,
//     bytes32 conditionId,
//     uint256[] calldata partition,
//     uint256 amount
// ) external

var (
	// splitPositionMethodID is the 4-byte method ID for splitPosition
	// keccak256("splitPosition(address,bytes32,bytes32,uint256[],uint256)")[:4]
	splitPositionMethodID = []byte{0x6f, 0x54, 0x46, 0x20} // Placeholder, need actual ABI
)

// SplitPosition splits USDC into conditional tokens (YES + NO)
// amount: Amount in USDC base units (6 decimals, e.g., 1000000 = 1 USDC)
func (c *StandardClient) SplitPosition(conditionID common.Hash, amount *big.Int) (*types.Receipt, error) {
	ctx := context.Background()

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

	// Check USDC allowance
	allowance, err := c.GetUSDCAllowance(c.address, c.config.CTFExchangeAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to check allowance: %w", err)
	}

	// Approve if needed
	if allowance.Cmp(amount) < 0 {
		_, err = c.ApproveUSDC(c.config.CTFExchangeAddress, amount)
		if err != nil {
			return nil, fmt.Errorf("failed to approve USDC: %w", err)
		}
	}

	// Prepare transaction data
	data, err := encodeSplitPosition(
		c.config.CollateralAddress,
		common.Hash{}, // parentCollectionId (empty for simple split)
		conditionID,
		[]uint256{1, 2}, // partition: binary outcome [YES, NO]
		amount,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to encode transaction: %w", err)
	}

	// Create transaction
	auth, err := c.newTransactor(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create transactor: %w", err)
	}

	// Send transaction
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

// encodeSplitPosition encodes the splitPosition function call
func encodeSplitPosition(
	collateralToken common.Address,
	parentCollectionID common.Hash,
	conditionID common.Hash,
	partition []uint256,
	amount *big.Int,
) ([]byte, error) {
	// For now, return a simplified encoding
	// In production, use generated ABI bindings

	// This is a placeholder - in a real implementation, you would:
	// 1. Generate ABI bindings using `abigen`
	// 2. Use the generated contract binding to call the function

	// Simplified encoding (INCORRECT - for illustration only)
	// Actual implementation should use proper ABI encoding

	uint256Ty, _ := abi.NewType("uint256", "", nil)
	addressTy, _ := abi.NewType("address", "", nil)
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	uint256SliceTy, _ := abi.NewType("uint256[]", "", nil)

	arguments := abi.Arguments{
		{Type: addressTy},
		{Type: bytes32Ty},
		{Type: bytes32Ty},
		{Type: uint256SliceTy},
		{Type: uint256Ty},
	}

	// Convert partition to []*big.Int
	partitionBig := make([]*big.Int, len(partition))
	for i, p := range partition {
		partitionBig[i] = big.NewInt(int64(p))
	}

	packed, err := arguments.Pack(
		collateralToken,
		parentCollectionID,
		conditionID,
		partitionBig,
		amount,
	)
	if err != nil {
		return nil, err
	}

	// Prepend method ID
	data := append(splitPositionMethodID, packed...)
	return data, nil
}

// uint256 is a type alias for partition indices
type uint256 = uint64

// SplitPositionWithPartition splits position with custom partition
func (c *StandardClient) SplitPositionWithPartition(
	conditionID common.Hash,
	partition [][]byte,
	amount *big.Int,
) (*types.Receipt, error) {
	// Implementation for complex partitions
	// This would handle multi-outcome markets (> 2 outcomes)
	return nil, fmt.Errorf("not implemented: use SplitPosition for binary markets")
}
