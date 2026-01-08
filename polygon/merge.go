package polygon

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// CTF Exchange mergePositions function signature:
// function mergePositions(
//     IERC20 collateralToken,
//     bytes32 parentCollectionId,
//     bytes32 conditionId,
//     uint256[] calldata partition,
//     uint256 amount
// ) external

var (
	// mergePositionsMethodID is the 4-byte method ID for mergePositions
	mergePositionsMethodID = []byte{0x7f, 0x1b, 0x8e, 0x37} // Placeholder
)

// MergePosition merges conditional tokens (YES + NO) back to USDC
// amount: Amount in base units (6 decimals)
// Requires holding equal amounts of YES and NO tokens
func (c *StandardClient) MergePosition(conditionID common.Hash, amount *big.Int) (*types.Receipt, error) {
	ctx := context.Background()

	// Validate inputs
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}

	// Get token IDs for YES and NO
	yesTokenID, noTokenID, err := c.getOutcomeTokenIDs(conditionID)
	if err != nil {
		return nil, fmt.Errorf("failed to get token IDs: %w", err)
	}

	// Check YES token balance
	yesBalance, err := c.GetTokenBalance(yesTokenID, c.address)
	if err != nil {
		return nil, fmt.Errorf("failed to check YES balance: %w", err)
	}
	if yesBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient YES token balance: have %s, need %s", yesBalance.String(), amount.String())
	}

	// Check NO token balance
	noBalance, err := c.GetTokenBalance(noTokenID, c.address)
	if err != nil {
		return nil, fmt.Errorf("failed to check NO balance: %w", err)
	}
	if noBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient NO token balance: have %s, need %s", noBalance.String(), amount.String())
	}

	// Prepare transaction data
	data, err := encodeMergePosition(
		c.config.CollateralAddress,
		common.Hash{}, // parentCollectionId
		conditionID,
		[]uint256{1, 2}, // partition: binary outcome
		amount,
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

// encodeMergePosition encodes the mergePositions function call
func encodeMergePosition(
	collateralToken common.Address,
	parentCollectionID common.Hash,
	conditionID common.Hash,
	partition []uint256,
	amount *big.Int,
) ([]byte, error) {
	// Same structure as split, but different method ID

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

	data := append(mergePositionsMethodID, packed...)
	return data, nil
}

// getOutcomeTokenIDs calculates the ERC-1155 token IDs for YES and NO outcomes
func (c *StandardClient) getOutcomeTokenIDs(conditionID common.Hash) (*big.Int, *big.Int, error) {
	// Token ID calculation for conditional tokens:
	// tokenId = uint256(keccak256(abi.encodePacked(collectionId, positionId)))
	//
	// For binary outcomes:
	// collectionId = keccak256(abi.encodePacked(parentCollectionId, conditionId))
	// positionId = indexSet (1 for YES, 2 for NO)

	// This is a simplified placeholder
	// Actual implementation requires proper Solidity keccak256 and encodePacked

	parentCollectionID := common.Hash{} // Empty for simple splits

	// Placeholder calculation - INCORRECT
	// Real implementation needs exact Solidity encoding
	yesTokenID := new(big.Int).SetBytes(conditionID[:])
	yesTokenID.Add(yesTokenID, big.NewInt(1))

	noTokenID := new(big.Int).SetBytes(conditionID[:])
	noTokenID.Add(noTokenID, big.NewInt(2))

	return yesTokenID, noTokenID, nil
}

// CalculateCollectionID calculates the collection ID for a condition
func CalculateCollectionID(parentCollectionID, conditionID common.Hash) common.Hash {
	// collection ID = keccak256(abi.encodePacked(parentCollectionId, conditionId))
	// This is a placeholder implementation
	return conditionID
}

// CalculatePositionID calculates the position ID for an index set
func CalculatePositionID(indexSet *big.Int) common.Hash {
	// For binary markets: 1 (YES) or 2 (NO)
	// This is a placeholder implementation
	return common.BigToHash(indexSet)
}
