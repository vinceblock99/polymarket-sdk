package polygon

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// CTF Exchange mergePositions function signature:
// function mergePositions(
//     IERC20 collateralToken,
//     bytes32 parentCollectionId,
//     bytes32 conditionId,
//     uint256[] calldata partition,
//     uint256 amount
// ) external

const mergePositionsSignature = "mergePositions(address,bytes32,bytes32,uint256[],uint256)"

// MergePositionGaslessWithTokens merges conditional tokens to USDC using Gasless mode
// Use this method when you have the actual token IDs from the Polymarket market
// yesTokenID and noTokenID are the actual token IDs used by the market (not calculated from conditionID)
func (c *RelayerClient) MergePositionGaslessWithTokens(conditionID common.Hash, amount *big.Int, yesTokenID, noTokenID *big.Int) (*GaslessResponse, error) {
	return c.mergePositionGaslessWithTokensAt(conditionID, amount, yesTokenID, noTokenID, c.config.ConditionalTokenAddress)
}

// MergePositionGaslessWithTokensNegRisk merges conditional tokens to USDC using the NegRisk adapter
func (c *RelayerClient) MergePositionGaslessWithTokensNegRisk(conditionID common.Hash, amount *big.Int, yesTokenID, noTokenID *big.Int) (*GaslessResponse, error) {
	if c.config.NegRiskAdapterAddress == (common.Address{}) {
		return nil, fmt.Errorf("neg risk adapter address is required")
	}
	return c.mergePositionGaslessWithTokensAt(conditionID, amount, yesTokenID, noTokenID, c.config.NegRiskAdapterAddress)
}

func (c *RelayerClient) mergePositionGaslessWithTokensAt(conditionID common.Hash, amount *big.Int, yesTokenID, noTokenID *big.Int, to common.Address) (*GaslessResponse, error) {
	// Validate inputs
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}

	// Use Proxy Wallet address for balance checks (tokens are held in Proxy Wallet, not EOA)
	holderAddress := c.proxyWallet
	if holderAddress == (common.Address{}) {
		holderAddress = c.address // Fallback to EOA if no proxy wallet set
	}

	// Check balances at the Proxy Wallet address
	yesBalance, err := c.GetTokenBalance(yesTokenID, holderAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to check YES balance: %w", err)
	}
	if yesBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient YES token balance: have %s, need %s", yesBalance.String(), amount.String())
	}

	noBalance, err := c.GetTokenBalance(noTokenID, holderAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to check NO balance: %w", err)
	}
	if noBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient NO token balance: have %s, need %s", noBalance.String(), amount.String())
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

	// Execute gasless transaction
	return c.executeGaslessTransaction(to, data, "merge")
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
		abi.Argument{Type: addressTy},
		abi.Argument{Type: bytes32Ty},
		abi.Argument{Type: bytes32Ty},
		abi.Argument{Type: uint256SliceTy},
		abi.Argument{Type: uint256Ty},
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

	methodID := crypto.Keccak256([]byte(mergePositionsSignature))[:4]
	data := append(methodID, packed...)
	return data, nil
}
