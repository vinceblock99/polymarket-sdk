package polygon

import (
	"bytes"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
)

func TestEncodeSplitPositionMatchesABI(t *testing.T) {
	conditionID := common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111")
	amount := big.NewInt(1000000)

	got, err := encodeSplitPosition(
		common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
		common.Hash{},
		conditionID,
		[]uint256{1, 2},
		amount,
	)
	if err != nil {
		t.Fatalf("encodeSplitPosition error: %v", err)
	}

	ctfABI := `[{"inputs":[{"name":"collateralToken","type":"address"},{"name":"parentCollectionId","type":"bytes32"},{"name":"conditionId","type":"bytes32"},{"name":"partition","type":"uint256[]"},{"name":"amount","type":"uint256"}],"name":"splitPosition","outputs":[],"stateMutability":"nonpayable","type":"function"}]`
	parsed, err := abi.JSON(strings.NewReader(ctfABI))
	if err != nil {
		t.Fatalf("abi parse error: %v", err)
	}
	want, err := parsed.Pack(
		"splitPosition",
		common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
		common.Hash{},
		conditionID,
		[]*big.Int{big.NewInt(1), big.NewInt(2)},
		amount,
	)
	if err != nil {
		t.Fatalf("abi pack error: %v", err)
	}

	if !bytes.Equal(got, want) {
		t.Fatalf("splitPosition calldata mismatch")
	}
}

func TestEncodeMergePositionMatchesABI(t *testing.T) {
	conditionID := common.HexToHash("0x2222222222222222222222222222222222222222222222222222222222222222")
	amount := big.NewInt(500000)

	got, err := encodeMergePosition(
		common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
		common.Hash{},
		conditionID,
		[]uint256{1, 2},
		amount,
	)
	if err != nil {
		t.Fatalf("encodeMergePosition error: %v", err)
	}

	ctfABI := `[{"inputs":[{"name":"collateralToken","type":"address"},{"name":"parentCollectionId","type":"bytes32"},{"name":"conditionId","type":"bytes32"},{"name":"partition","type":"uint256[]"},{"name":"amount","type":"uint256"}],"name":"mergePositions","outputs":[],"stateMutability":"nonpayable","type":"function"}]`
	parsed, err := abi.JSON(strings.NewReader(ctfABI))
	if err != nil {
		t.Fatalf("abi parse error: %v", err)
	}
	want, err := parsed.Pack(
		"mergePositions",
		common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
		common.Hash{},
		conditionID,
		[]*big.Int{big.NewInt(1), big.NewInt(2)},
		amount,
	)
	if err != nil {
		t.Fatalf("abi pack error: %v", err)
	}

	if !bytes.Equal(got, want) {
		t.Fatalf("mergePositions calldata mismatch")
	}
}

func TestEncodeRedeemPositionMatchesABI(t *testing.T) {
	conditionID := common.HexToHash("0x3333333333333333333333333333333333333333333333333333333333333333")
	indexSets := []*big.Int{big.NewInt(1), big.NewInt(2)}

	got, err := encodeRedeemPosition(
		common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
		common.Hash{},
		conditionID,
		indexSets,
	)
	if err != nil {
		t.Fatalf("encodeRedeemPosition error: %v", err)
	}

	ctfABI := `[{"inputs":[{"name":"collateralToken","type":"address"},{"name":"parentCollectionId","type":"bytes32"},{"name":"conditionId","type":"bytes32"},{"name":"indexSets","type":"uint256[]"}],"name":"redeemPositions","outputs":[],"stateMutability":"nonpayable","type":"function"}]`
	parsed, err := abi.JSON(strings.NewReader(ctfABI))
	if err != nil {
		t.Fatalf("abi parse error: %v", err)
	}
	want, err := parsed.Pack(
		"redeemPositions",
		common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
		common.Hash{},
		conditionID,
		indexSets,
	)
	if err != nil {
		t.Fatalf("abi pack error: %v", err)
	}

	if !bytes.Equal(got, want) {
		t.Fatalf("redeemPositions calldata mismatch")
	}
}

func TestEncodeRedeemPositionNegRiskMatchesABI(t *testing.T) {
	conditionID := common.HexToHash("0x4444444444444444444444444444444444444444444444444444444444444444")
	amounts := []*big.Int{big.NewInt(10), big.NewInt(20)}

	got, err := encodeRedeemPositionNegRisk(conditionID, amounts)
	if err != nil {
		t.Fatalf("encodeRedeemPositionNegRisk error: %v", err)
	}

	negRiskABI := `[{"inputs":[{"name":"conditionId","type":"bytes32"},{"name":"amounts","type":"uint256[]"}],"name":"redeemPositions","outputs":[],"stateMutability":"nonpayable","type":"function"}]`
	parsed, err := abi.JSON(strings.NewReader(negRiskABI))
	if err != nil {
		t.Fatalf("abi parse error: %v", err)
	}
	want, err := parsed.Pack(
		"redeemPositions",
		conditionID,
		amounts,
	)
	if err != nil {
		t.Fatalf("abi pack error: %v", err)
	}

	if !bytes.Equal(got, want) {
		t.Fatalf("neg risk redeemPositions calldata mismatch")
	}
}
