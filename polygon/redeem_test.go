package polygon

import (
	"math/big"
	"testing"
)

func TestCalculateRedeemAmount(t *testing.T) {
	tests := []struct {
		name           string
		tokenAmount    *big.Int
		expectedNet    *big.Int
		expectedFee    *big.Int
		description    string
	}{
		{
			name:        "5 USDC redeem",
			tokenAmount: big.NewInt(5000000), // 5.0 USDC (6 decimals)
			expectedNet: big.NewInt(4960000), // 4.96 USDC (after 0.8% fee)
			expectedFee: big.NewInt(40000),   // 0.04 USDC fee
			description: "Real transaction example from analysis",
		},
		{
			name:        "1 USDC redeem",
			tokenAmount: big.NewInt(1000000),
			expectedNet: big.NewInt(992000),  // 0.992 USDC
			expectedFee: big.NewInt(8000),    // 0.008 USDC fee
			description: "Small amount",
		},
		{
			name:        "100 USDC redeem",
			tokenAmount: big.NewInt(100000000),
			expectedNet: big.NewInt(99200000), // 99.2 USDC
			expectedFee: big.NewInt(800000),   // 0.8 USDC fee
			description: "Large amount",
		},
		{
			name:        "10000 USDC redeem",
			tokenAmount: big.NewInt(10000000000),
			expectedNet: big.NewInt(9920000000), // 9920 USDC
			expectedFee: big.NewInt(80000000),   // 80 USDC fee
			description: "Very large amount",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Test net amount calculation
			netAmount := CalculateRedeemAmount(tt.tokenAmount)
			if netAmount.Cmp(tt.expectedNet) != 0 {
				t.Errorf("%s: expected net %s, got %s",
					tt.description,
					formatUSDC(tt.expectedNet),
					formatUSDC(netAmount))
			}

			// Test fee calculation
			fee := EstimateRedeemFee(tt.tokenAmount)
			if fee.Cmp(tt.expectedFee) != 0 {
				t.Errorf("%s: expected fee %s, got %s",
					tt.description,
					formatUSDC(tt.expectedFee),
					formatUSDC(fee))
			}

			// Verify fee = 0.8%
			expectedFeeFromNet := new(big.Int).Sub(tt.tokenAmount, netAmount)
			if fee.Cmp(expectedFeeFromNet) != 0 {
				t.Errorf("%s: fee calculation inconsistency", tt.description)
			}

			// Verify total = net + fee
			total := new(big.Int).Add(netAmount, fee)
			if total.Cmp(tt.tokenAmount) != 0 {
				t.Errorf("%s: total mismatch: net + fee != amount", tt.description)
			}
		})
	}
}

func TestRedeemFeePercentage(t *testing.T) {
	// Verify fee is exactly 0.8% (80 basis points)
	amount := big.NewInt(10000000) // 10 USDC

	fee := EstimateRedeemFee(amount)

	// Fee should be 80,000 (0.08 USDC)
	expectedFee := big.NewInt(80000)
	if fee.Cmp(expectedFee) != 0 {
		t.Errorf("fee should be 0.8%% of amount: expected %s, got %s",
			formatUSDC(expectedFee),
			formatUSDC(fee))
	}

	// Verify percentage
	// fee / amount * 10000 should equal 80 (0.8%)
	percentage := new(big.Int).Mul(fee, big.NewInt(10000))
	percentage.Div(percentage, amount)

	if percentage.Int64() != 80 {
		t.Errorf("fee percentage should be 80 basis points, got %d", percentage.Int64())
	}
}

func TestZeroAmountRedeem(t *testing.T) {
	zeroAmount := big.NewInt(0)

	netAmount := CalculateRedeemAmount(zeroAmount)
	fee := EstimateRedeemFee(zeroAmount)

	if netAmount.Sign() != 0 {
		t.Errorf("net amount for zero should be zero, got %s", netAmount.String())
	}

	if fee.Sign() != 0 {
		t.Errorf("fee for zero should be zero, got %s", fee.String())
	}
}

func TestSmallAmountPrecision(t *testing.T) {
	// Test with very small amounts to verify precision
	smallAmount := big.NewInt(1000) // 0.001 USDC

	fee := EstimateRedeemFee(smallAmount)
	netAmount := CalculateRedeemAmount(smallAmount)

	// Fee = 1000 * 80 / 10000 = 8
	expectedFee := big.NewInt(8)
	if fee.Cmp(expectedFee) != 0 {
		t.Errorf("small amount fee precision error: expected %s, got %s", expectedFee.String(), fee.String())
	}

	// Net = 1000 - 8 = 992
	expectedNet := big.NewInt(992)
	if netAmount.Cmp(expectedNet) != 0 {
		t.Errorf("small amount net precision error: expected %s, got %s", expectedNet.String(), netAmount.String())
	}
}

func TestRedeemExamples(t *testing.T) {
	// Real-world examples from documentation
	examples := []struct {
		shares      float64
		pricePerShare float64
		expectedGross float64
		expectedNet float64
		expectedFee float64
	}{
		{
			shares:        5.0,
			pricePerShare: 1.00,
			expectedGross: 5.00,
			expectedNet:   4.96,
			expectedFee:   0.04,
		},
		{
			shares:        100.0,
			pricePerShare: 1.00,
			expectedGross: 100.00,
			expectedNet:   99.20,
			expectedFee:   0.80,
		},
		{
			shares:        1000.0,
			pricePerShare: 1.00,
			expectedGross: 1000.00,
			expectedNet:   992.00,
			expectedFee:   8.00,
		},
	}

	for _, ex := range examples {
		t.Run("example", func(t *testing.T) {
			// Convert to base units (6 decimals)
			grossAmount := floatToUSDC(ex.expectedGross)

			netAmount := CalculateRedeemAmount(grossAmount)
			fee := EstimateRedeemFee(grossAmount)

			netUSDC := usdcToFloat(netAmount)
			feeUSDC := usdcToFloat(fee)

			if !floatEqual(netUSDC, ex.expectedNet, 0.000001) {
				t.Errorf("expected net %.2f USDC, got %.6f USDC", ex.expectedNet, netUSDC)
			}

			if !floatEqual(feeUSDC, ex.expectedFee, 0.000001) {
				t.Errorf("expected fee %.2f USDC, got %.6f USDC", ex.expectedFee, feeUSDC)
			}
		})
	}
}

// Helper functions for tests

func formatUSDC(amount *big.Int) string {
	return FormatBalance(amount, 6) + " USDC"
}

func floatToUSDC(amount float64) *big.Int {
	// Convert float to USDC base units (6 decimals)
	scaled := amount * 1000000
	return big.NewInt(int64(scaled))
}

func usdcToFloat(amount *big.Int) float64 {
	// Convert USDC base units to float
	return float64(amount.Int64()) / 1000000.0
}

func floatEqual(a, b, epsilon float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff < epsilon
}
