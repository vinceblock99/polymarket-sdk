package polygon

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// Conditional Tokens redeemPositions function signature:
// function redeemPositions(
//     IERC20 collateralToken,
//     bytes32 parentCollectionId,
//     bytes32 conditionId,
//     uint256[] calldata indexSets
// ) external

const redeemPositionsSignature = "redeemPositions(address,bytes32,bytes32,uint256[])"
const redeemPositionsNegRiskSignature = "redeemPositions(bytes32,uint256[])"

// RedeemPositionGasless redeems both YES and NO positions for a binary market
func (c *RelayerClient) RedeemPositionGasless(conditionID common.Hash) (*GaslessResponse, error) {
	indexSets := []*big.Int{big.NewInt(1), big.NewInt(2)}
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

// RedeemPositionGaslessNegRisk redeems positions using the NegRisk adapter
func (c *RelayerClient) RedeemPositionGaslessNegRisk(conditionID common.Hash, amounts []*big.Int) (*GaslessResponse, error) {
	if len(amounts) == 0 {
		return nil, fmt.Errorf("amounts cannot be empty")
	}
	if c.config.NegRiskAdapterAddress == (common.Address{}) {
		return nil, fmt.Errorf("neg risk adapter address is required")
	}

	data, err := encodeRedeemPositionNegRisk(conditionID, amounts)
	if err != nil {
		return nil, fmt.Errorf("failed to encode neg risk redeem: %w", err)
	}

	return c.executeGaslessTransaction(c.config.NegRiskAdapterAddress, data, "redeem")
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
		abi.Argument{Type: addressTy},
		abi.Argument{Type: bytes32Ty},
		abi.Argument{Type: bytes32Ty},
		abi.Argument{Type: uint256SliceTy},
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

	methodID := crypto.Keccak256([]byte(redeemPositionsSignature))[:4]
	data := append(methodID, packed...)
	return data, nil
}

// encodeRedeemPositionNegRisk encodes the neg-risk redeemPositions function call
func encodeRedeemPositionNegRisk(conditionID common.Hash, amounts []*big.Int) ([]byte, error) {
	bytes32Ty, _ := abi.NewType("bytes32", "", nil)
	uint256SliceTy, _ := abi.NewType("uint256[]", "", nil)

	arguments := abi.Arguments{
		abi.Argument{Type: bytes32Ty},
		abi.Argument{Type: uint256SliceTy},
	}

	packed, err := arguments.Pack(
		conditionID,
		amounts,
	)
	if err != nil {
		return nil, err
	}

	methodID := crypto.Keccak256([]byte(redeemPositionsNegRiskSignature))[:4]
	data := append(methodID, packed...)
	return data, nil
}
