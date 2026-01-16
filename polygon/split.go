package polygon

import (
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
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
