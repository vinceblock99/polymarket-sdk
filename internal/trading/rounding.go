package trading

import (
	"math/big"
	"strings"

	"github.com/shopspring/decimal"
)

// RoundConfig defines precision for rounding.
type RoundConfig struct {
	Price  int32
	Size   int32
	Amount int32
}

var roundingConfig = map[string]RoundConfig{
	"0.1":    {Price: 1, Size: 2, Amount: 3},
	"0.01":   {Price: 2, Size: 2, Amount: 4},
	"0.001":  {Price: 3, Size: 2, Amount: 5},
	"0.0001": {Price: 4, Size: 2, Amount: 6},
}

func roundConfigForTickSize(tickSize decimal.Decimal) (RoundConfig, bool) {
	key := tickSize.String()
	if cfg, ok := roundingConfig[key]; ok {
		return cfg, true
	}

	if exp := tickSize.Exponent(); exp < 0 {
		key = tickSize.StringFixed(int32(-exp))
		if cfg, ok := roundingConfig[key]; ok {
			return cfg, true
		}
	}

	return RoundConfig{}, false
}

func roundDown(value decimal.Decimal, places int32) decimal.Decimal {
	factor := decimal.New(1, places)
	return value.Mul(factor).Floor().Div(factor)
}

func roundUp(value decimal.Decimal, places int32) decimal.Decimal {
	factor := decimal.New(1, places)
	return value.Mul(factor).Ceil().Div(factor)
}

func roundNormal(value decimal.Decimal, places int32) decimal.Decimal {
	return value.Round(places)
}

func decimalPlaces(value decimal.Decimal) int32 {
	text := value.String()
	if dot := strings.IndexByte(text, '.'); dot >= 0 {
		return int32(len(text) - dot - 1)
	}
	return 0
}

func toTokenDecimals(value decimal.Decimal) *big.Int {
	scaled := value.Mul(decimal.NewFromInt(Decimal6))
	if decimalPlaces(scaled) > 0 {
		scaled = scaled.Round(0)
	}
	return scaled.BigInt()
}
