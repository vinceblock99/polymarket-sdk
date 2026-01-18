package polygon

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// CTF Exchange splitPosition function signature:
// function splitPosition(
//     IERC20 collateralToken,
//     bytes32 parentCollectionId,
//     bytes32 conditionId,
//     uint256[] calldata partition,
//     uint256 amount
// ) external

const splitPositionSignature = "splitPosition(address,bytes32,bytes32,uint256[],uint256)"

// SplitPositionGasless splits USDC into conditional tokens using Gasless mode
func (c *RelayerClient) SplitPositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error) {
	return c.splitPositionGaslessAt(conditionID, amount, c.config.ConditionalTokenAddress)
}

// SplitPositionGaslessNegRisk splits USDC into conditional tokens using the NegRisk adapter
func (c *RelayerClient) SplitPositionGaslessNegRisk(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error) {
	if c.config.NegRiskAdapterAddress == (common.Address{}) {
		return nil, fmt.Errorf("neg risk adapter address is required")
	}
	return c.splitPositionGaslessAt(conditionID, amount, c.config.NegRiskAdapterAddress)
}

func (c *RelayerClient) splitPositionGaslessAt(conditionID common.Hash, amount *big.Int, to common.Address) (*GaslessResponse, error) {
	// Validate inputs
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}

	// Check USDC balance in Proxy Wallet (gasless operates on Proxy Wallet)
	holderAddress := c.proxyWallet
	if holderAddress == (common.Address{}) {
		holderAddress = c.address // Fallback to EOA if no proxy wallet set
	}
	usdcBalance, err := c.GetUSDCBalance(holderAddress)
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

	// Execute gasless transaction
	return c.executeGaslessTransaction(to, data, "split")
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
		abi.Argument{Type: addressTy},
		abi.Argument{Type: bytes32Ty},
		abi.Argument{Type: bytes32Ty},
		abi.Argument{Type: uint256SliceTy},
		abi.Argument{Type: uint256Ty},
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
	methodID := crypto.Keccak256([]byte(splitPositionSignature))[:4]
	data := append(methodID, packed...)
	return data, nil
}
