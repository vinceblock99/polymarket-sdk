package strategy

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

// TestParseTradeNumbers tests trade number parsing
func TestParseTradeNumbers(t *testing.T) {
	tests := []struct {
		name      string
		sizeStr   string
		priceStr  string
		wantSize  int64
		wantPrice decimal.Decimal
		wantOk    bool
	}{
		{
			name:      "valid numbers",
			sizeStr:   "10",
			priceStr:  "0.35",
			wantSize:  10,
			wantPrice: decimal.NewFromFloat(0.35),
			wantOk:    true,
		},
		{
			name:      "decimal size truncated",
			sizeStr:   "10.5",
			priceStr:  "0.30",
			wantSize:  10,
			wantPrice: decimal.NewFromFloat(0.30),
			wantOk:    true,
		},
		{
			name:     "invalid size",
			sizeStr:  "abc",
			priceStr: "0.35",
			wantOk:   false,
		},
		{
			name:     "invalid price",
			sizeStr:  "10",
			priceStr: "xyz",
			wantOk:   false,
		},
		{
			name:     "zero size",
			sizeStr:  "0",
			priceStr: "0.35",
			wantOk:   false,
		},
		{
			name:     "negative size",
			sizeStr:  "-10",
			priceStr: "0.35",
			wantOk:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			size, price, ok := parseTradeNumbers(tt.sizeStr, tt.priceStr)
			assert.Equal(t, tt.wantOk, ok)
			if ok {
				assert.Equal(t, tt.wantSize, size)
				assert.True(t, price.Equal(tt.wantPrice))
			}
		})
	}
}

// TestNormalizeOutcome tests outcome normalization
func TestNormalizeOutcome(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"up", "UP"},
		{"UP", "UP"},
		{"Up", "UP"},
		{" up ", "UP"},
		{"down", "DOWN"},
		{"DOWN", "DOWN"},
		{"Down", "DOWN"},
		{" down ", "DOWN"},
		{"yes", "UP"},
		{"YES", "UP"},
		{"no", "DOWN"},
		{"NO", "DOWN"},
		{"invalid", ""},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := normalizeOutcome(tt.input)
			assert.Equal(t, tt.expected, result)
		})
	}
}

// TestSyncTradesFlow tests the syncTrades data flow conceptually
// Note: Full integration test requires mocking SDK, this tests the helper functions
func TestSyncTradesFlow(t *testing.T) {
	// Simulate trade data processing
	trades := []struct {
		ID      string
		Size    string
		Price   string
		Outcome string
		Side    string
	}{
		{"trade3", "5", "0.35", "Up", "BUY"},  // newest
		{"trade2", "10", "0.30", "Up", "BUY"}, // middle
		{"trade1", "15", "0.25", "Up", "BUY"}, // oldest (already seen)
	}

	lastSeenID := "trade1"
	var processedCount int

	// Process from oldest to newest (reverse order)
	for i := len(trades) - 1; i >= 0; i-- {
		trade := trades[i]

		// Skip already processed
		if trade.ID == lastSeenID {
			continue
		}

		size, price, ok := parseTradeNumbers(trade.Size, trade.Price)
		if !ok {
			continue
		}
		outcome := normalizeOutcome(trade.Outcome)
		if outcome == "" {
			continue
		}

		t.Logf("Processing trade: id=%s, outcome=%s, side=%s, size=%d, price=%s",
			trade.ID, outcome, trade.Side, size, price.String())
		processedCount++
	}

	assert.Equal(t, 2, processedCount, "Should process 2 new trades (trade2 and trade3)")
}
