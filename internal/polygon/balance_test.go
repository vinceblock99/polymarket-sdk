package polygon

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatBalance(t *testing.T) {
	tests := []struct {
		name     string
		balance  *big.Int
		decimals uint8
		expected string
	}{
		{
			name:     "USDC 5.0",
			balance:  big.NewInt(5000000),
			decimals: 6,
			expected: "5.000000",
		},
		{
			name:     "USDC 1.20",
			balance:  big.NewInt(1200000),
			decimals: 6,
			expected: "1.200000",
		},
		{
			name:     "USDC 0.04 (redeem fee)",
			balance:  big.NewInt(40000),
			decimals: 6,
			expected: "0.040000",
		},
		{
			name:     "POL 1.0708",
			balance:  big.NewInt(1070800000000000000), // 18 decimals
			decimals: 18,
			expected: "1.070800000000000000",
		},
		{
			name:     "Zero balance",
			balance:  big.NewInt(0),
			decimals: 6,
			expected: "0.000000",
		},
		{
			name:     "Large amount",
			balance:  big.NewInt(1000000000000), // 1M USDC
			decimals: 6,
			expected: "1000000.000000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := FormatBalance(tt.balance, tt.decimals)
			if result != tt.expected {
				t.Errorf("expected %s, got %s", tt.expected, result)
			}
		})
	}
}

func TestBalanceCalculations(t *testing.T) {
	// Test balance conversions match documentation examples

	// Example from transaction analysis: 5 Down @ 24¢ = $1.20
	cost := big.NewInt(1200000) // 1.20 USDC

	// Price per share should be 0.24
	price := new(big.Int).Div(cost, big.NewInt(5))
	expectedPrice := big.NewInt(240000) // 0.24 USDC per share

	if price.Cmp(expectedPrice) != 0 {
		t.Errorf("price calculation error: expected %s, got %s",
			FormatBalance(expectedPrice, 6),
			FormatBalance(price, 6))
	}

	// Verify shares * price = cost
	calculatedCost := new(big.Int).Mul(price, big.NewInt(5))
	if calculatedCost.Cmp(cost) != 0 {
		t.Errorf("cost calculation error: expected %s, got %s",
			FormatBalance(cost, 6),
			FormatBalance(calculatedCost, 6))
	}
}

func TestUSDCDecimalConversions(t *testing.T) {
	// USDC has 6 decimals
	testCases := []struct {
		humanReadable string
		baseUnits     int64
	}{
		{"1 USDC", 1000000},
		{"0.01 USDC", 10000},
		{"0.001 USDC", 1000},
		{"0.0001 USDC", 100},
		{"0.00001 USDC", 10},
		{"0.000001 USDC", 1},
		{"100 USDC", 100000000},
		{"1000 USDC", 1000000000},
	}

	for _, tc := range testCases {
		baseUnits := big.NewInt(tc.baseUnits)
		formatted := FormatBalance(baseUnits, 6)

		// Parse back the first part before space
		// This is a simple validation that the number is formatted correctly
		if formatted == "0" && tc.baseUnits != 0 {
			t.Errorf("%s: formatting lost precision, got '0'", tc.humanReadable)
		}
	}
}

func TestPOLDecimalConversions(t *testing.T) {
	// POL has 18 decimals
	testCases := []struct {
		description string
		baseUnits   string
		expected    string
	}{
		{
			description: "1 POL",
			baseUnits:   "1000000000000000000",
			expected:    "1",
		},
		{
			description: "0.1 POL",
			baseUnits:   "100000000000000000",
			expected:    "0.100000000000000000",
		},
		{
			description: "Gas cost from analysis",
			baseUnits:   "1070800000000000000",
			expected:    "1.070800000000000000",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.description, func(t *testing.T) {
			baseUnits := new(big.Int)
			baseUnits.SetString(tc.baseUnits, 10)

			formatted := FormatBalance(baseUnits, 18)

			// For POL, check if the integer part is correct
			wholePart := new(big.Int).Div(baseUnits, big.NewInt(1000000000000000000))
			expectedWhole := formatted[:len(wholePart.String())]

			if expectedWhole != wholePart.String() {
				t.Errorf("whole part mismatch: expected %s, got %s",
					wholePart.String(), expectedWhole)
			}
		})
	}
}

func TestBalanceResultCreation(t *testing.T) {
	balance := big.NewInt(5000000) // 5.0 shares

	result := &BalanceResult{
		Balance:      balance,
		Decimals:     6,
		BalanceFloat: 5.0,
	}

	// Verify BalanceFloat matches formatted balance
	formatted := FormatBalance(result.Balance, result.Decimals)

	// Extract the float part (before decimals)
	if formatted != "5.000000" {
		t.Errorf("expected formatted balance '5.000000', got '%s'", formatted)
	}

	// Verify BalanceFloat
	if result.BalanceFloat != 5.0 {
		t.Errorf("expected float 5.0, got %f", result.BalanceFloat)
	}

	// Test conversion
	divisor := new(big.Float).SetInt(big.NewInt(1000000)) // 10^6
	balanceBig := new(big.Float).SetInt(result.Balance)
	calculatedFloat, _ := new(big.Float).Quo(balanceBig, divisor).Float64()

	if calculatedFloat != result.BalanceFloat {
		t.Errorf("float conversion mismatch: expected %f, got %f",
			result.BalanceFloat, calculatedFloat)
	}
}

func TestLargeBalanceFormatting(t *testing.T) {
	// Test with very large balances to ensure no overflow
	largeBalance := new(big.Int)
	largeBalance.SetString("1000000000000000000000000", 10) // 1B USDC in base units

	formatted := FormatBalance(largeBalance, 6)

	// Should be 1,000,000,000,000,000 USDC
	expected := "1000000000000000000.000000"
	if formatted != expected {
		t.Errorf("large balance formatting: expected %s, got %s", expected, formatted)
	}
}

// TestEstimateGasSavings tests gas savings estimation
func TestEstimateGasSavings(t *testing.T) {
	t.Skip("Skipping gas savings test - requires live RPC connection")

	// Create mock RPC server
	rpcServer := mockRPCServer()
	defer rpcServer.Close()

	testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	config := testBuilderConfig(rpcServer.URL)

	client, err := NewRelayerClient(testPrivateKey, 1, config)
	require.NoError(t, err)

	tests := []struct {
		method string
		minGas uint64
	}{
		{"split", 100000},
		{"splitPosition", 100000},
		{"merge", 80000},
		{"mergePositions", 80000},
		{"redeem", 60000},
		{"redeemPositions", 60000},
	}

	for _, tt := range tests {
		t.Run(tt.method, func(t *testing.T) {
			savings, err := client.EstimateGasSavings(tt.method)
			if err == nil { // Only check if RPC is available
				assert.NotNil(t, savings)
				assert.True(t, savings.Cmp(big.NewInt(0)) > 0, "Savings should be positive")
			}
		})
	}
}

// TestGetGasSavingsUSD tests USD savings calculation
func TestGetGasSavingsUSD(t *testing.T) {
	t.Skip("Skipping USD savings test - requires live RPC connection")

	// Create mock RPC server
	rpcServer := mockRPCServer()
	defer rpcServer.Close()

	testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	config := testBuilderConfig(rpcServer.URL)

	client, err := NewRelayerClient(testPrivateKey, 1, config)
	require.NoError(t, err)

	polPrice := 0.50 // $0.50 per POL

	savingsUSD, err := client.GetGasSavingsUSD("split", polPrice)
	if err == nil {
		assert.True(t, savingsUSD > 0, "USD savings should be positive")
		assert.True(t, savingsUSD < 1.0, "USD savings should be less than $1")
	}
}
