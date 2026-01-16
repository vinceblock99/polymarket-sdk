package polygon

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

// Conditional Tokens redeemPositions function signature:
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

// RedeemPositionGasless redeems winning conditional tokens for USDC after market resolution
// indexSets: Array of position IDs to redeem (e.g., [1] for YES, [2] for NO)
func (c *GaslessClient) RedeemPositionGasless(conditionID common.Hash, indexSets []*big.Int) (*GaslessResponse, error) {
	if len(indexSets) == 0 {
		return nil, fmt.Errorf("indexSets cannot be empty")
	}

	data, err := encodeRedeemPosition(
		c.config.CollateralAddress,
		common.Hash{}, // parentCollectionId
		conditionID,
		indexSets,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to encode transaction: %w", err)
	}

	return c.executeGaslessTransaction(c.config.ConditionalTokenAddress, data, "redeem")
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
