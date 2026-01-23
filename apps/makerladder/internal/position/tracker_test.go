package position

import (
	"sync"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewTracker tests tracker initialization
func TestNewTracker_InitialState(t *testing.T) {
	tracker := NewTracker()

	require.NotNil(t, tracker)
	assert.Equal(t, int64(0), tracker.UpSize())
	assert.Equal(t, int64(0), tracker.DownSize())
	assert.True(t, tracker.UpAvg().IsZero())
	assert.True(t, tracker.DownAvg().IsZero())
	assert.Equal(t, int64(0), tracker.GetNetPosition())
	assert.True(t, tracker.IsBalanced())
}

// TestUpdateFromTrade_SingleBuy tests single buy trade
func TestUpdateFromTrade_SingleBuy(t *testing.T) {
	tracker := NewTracker()

	tracker.UpdateFromTrade("UP", 10, decimal.NewFromFloat(0.30))

	assert.Equal(t, int64(10), tracker.UpSize())
	assert.True(t, tracker.UpAvg().Equal(decimal.NewFromFloat(0.30)))
	assert.Equal(t, int64(0), tracker.DownSize())
}

// TestUpdateFromTrade_MultipleBuys tests weighted average calculation
func TestUpdateFromTrade_WeightedAverage(t *testing.T) {
	tracker := NewTracker()

	// First buy: 10 @ 0.30
	tracker.UpdateFromTrade("UP", 10, decimal.NewFromFloat(0.30))
	// Second buy: 5 @ 0.20
	tracker.UpdateFromTrade("UP", 5, decimal.NewFromFloat(0.20))

	assert.Equal(t, int64(15), tracker.UpSize())

	// Expected avg: (10*0.30 + 5*0.20) / 15 = (3.0 + 1.0) / 15 = 0.26666...
	expectedAvg := decimal.NewFromFloat(0.30).Mul(decimal.NewFromInt(10)).
		Add(decimal.NewFromFloat(0.20).Mul(decimal.NewFromInt(5))).
		Div(decimal.NewFromInt(15))

	assert.True(t, tracker.UpAvg().Equal(expectedAvg),
		"expected avg %s, got %s", expectedAvg.String(), tracker.UpAvg().String())
}

// TestApplyTrade_BuySell tests BUY and SELL operations
func TestApplyTrade_BuySell(t *testing.T) {
	tests := []struct {
		name   string
		trades []struct {
			outcome string
			side    string
			size    int64
			price   float64
		}
		wantUpSize   int64
		wantDownSize int64
	}{
		{
			name: "buy UP then sell partially",
			trades: []struct {
				outcome string
				side    string
				size    int64
				price   float64
			}{
				{"UP", "BUY", 10, 0.30},
				{"UP", "SELL", 3, 0.40},
			},
			wantUpSize:   7,
			wantDownSize: 0,
		},
		{
			name: "buy both sides",
			trades: []struct {
				outcome string
				side    string
				size    int64
				price   float64
			}{
				{"UP", "BUY", 10, 0.30},
				{"DOWN", "BUY", 10, 0.70},
			},
			wantUpSize:   10,
			wantDownSize: 10,
		},
		{
			name: "sell all",
			trades: []struct {
				outcome string
				side    string
				size    int64
				price   float64
			}{
				{"UP", "BUY", 10, 0.30},
				{"UP", "SELL", 10, 0.40},
			},
			wantUpSize:   0,
			wantDownSize: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tracker := NewTracker()

			for _, trade := range tt.trades {
				tracker.ApplyTrade(trade.outcome, trade.side, trade.size, decimal.NewFromFloat(trade.price))
			}

			assert.Equal(t, tt.wantUpSize, tracker.UpSize())
			assert.Equal(t, tt.wantDownSize, tracker.DownSize())
		})
	}
}

// TestApplyTrade_SellResetsAverage tests that selling all resets average price
func TestApplyTrade_SellResetsAverage(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.30))
	assert.False(t, tracker.UpAvg().IsZero())

	tracker.ApplyTrade("UP", "SELL", 10, decimal.NewFromFloat(0.50))

	assert.Equal(t, int64(0), tracker.UpSize())
	assert.True(t, tracker.UpAvg().IsZero(), "expected avg to reset to zero")
}

// TestApplyTrade_OverSell tests selling more than owned
func TestApplyTrade_OverSell(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", 5, decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("UP", "SELL", 10, decimal.NewFromFloat(0.40))

	assert.Equal(t, int64(0), tracker.UpSize())
	assert.True(t, tracker.UpAvg().IsZero())
}

// TestGetNetPosition tests net position calculation
func TestGetNetPosition(t *testing.T) {
	tests := []struct {
		name     string
		upSize   int64
		downSize int64
		wantNet  int64
		wantBal  bool
	}{
		{
			name:     "zero position",
			upSize:   0,
			downSize: 0,
			wantNet:  0,
			wantBal:  true,
		},
		{
			name:     "balanced position",
			upSize:   10,
			downSize: 10,
			wantNet:  0,
			wantBal:  true,
		},
		{
			name:     "long UP",
			upSize:   15,
			downSize: 10,
			wantNet:  5,
			wantBal:  false,
		},
		{
			name:     "long DOWN",
			upSize:   5,
			downSize: 15,
			wantNet:  -10,
			wantBal:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tracker := NewTracker()

			if tt.upSize > 0 {
				tracker.UpdateFromTrade("UP", tt.upSize, decimal.NewFromFloat(0.30))
			}
			if tt.downSize > 0 {
				tracker.UpdateFromTrade("DOWN", tt.downSize, decimal.NewFromFloat(0.70))
			}

			assert.Equal(t, tt.wantNet, tracker.GetNetPosition())
			assert.Equal(t, tt.wantBal, tracker.IsBalanced())
		})
	}
}

// TestSyncFromBalances tests balance synchronization
func TestSyncFromBalances_PreservesAverage(t *testing.T) {
	tracker := NewTracker()

	// Build position with known average
	tracker.UpdateFromTrade("UP", 10, decimal.NewFromFloat(0.25))
	originalAvg := tracker.UpAvg()

	// Sync with larger balance (simulating external buy)
	tracker.SyncFromBalances(15, 0)

	assert.Equal(t, int64(15), tracker.UpSize())
	assert.True(t, tracker.UpAvg().Equal(originalAvg),
		"average should be preserved on sync")
}

// TestSyncFromBalances_ResetsOnZero tests that zero balance resets average
func TestSyncFromBalances_ResetsOnZero(t *testing.T) {
	tracker := NewTracker()

	tracker.UpdateFromTrade("UP", 10, decimal.NewFromFloat(0.25))
	assert.False(t, tracker.UpAvg().IsZero())

	tracker.SyncFromBalances(0, 0)

	assert.Equal(t, int64(0), tracker.UpSize())
	assert.True(t, tracker.UpAvg().IsZero())
}

// TestSyncFromBalances_Tolerance tests that small differences are ignored
func TestSyncFromBalances_Tolerance(t *testing.T) {
	tracker := NewTracker()

	tracker.UpdateFromTrade("UP", 10, decimal.NewFromFloat(0.25))

	// Difference of 1 is within tolerance (syncTolerance = 1), so it's ignored
	tracker.SyncFromBalances(11, 0)

	// Size should NOT update because abs(diff) <= tolerance
	assert.Equal(t, int64(10), tracker.UpSize())

	// Difference of 2 should be applied
	tracker.SyncFromBalances(12, 0)
	assert.Equal(t, int64(12), tracker.UpSize())
}

// TestReduceBoth tests merge operation reducing both sides
func TestReduceBoth(t *testing.T) {
	tracker := NewTracker()

	tracker.UpdateFromTrade("UP", 20, decimal.NewFromFloat(0.30))
	tracker.UpdateFromTrade("DOWN", 20, decimal.NewFromFloat(0.70))

	tracker.ReduceBoth(10)

	assert.Equal(t, int64(10), tracker.UpSize())
	assert.Equal(t, int64(10), tracker.DownSize())
}

// TestReduceBoth_ToZero tests reducing to zero resets averages
func TestReduceBoth_ToZero(t *testing.T) {
	tracker := NewTracker()

	tracker.UpdateFromTrade("UP", 10, decimal.NewFromFloat(0.30))
	tracker.UpdateFromTrade("DOWN", 10, decimal.NewFromFloat(0.70))

	tracker.ReduceBoth(10)

	assert.Equal(t, int64(0), tracker.UpSize())
	assert.Equal(t, int64(0), tracker.DownSize())
	assert.True(t, tracker.UpAvg().IsZero())
	assert.True(t, tracker.DownAvg().IsZero())
}

// TestReduceBoth_OverReduce tests reducing more than available
func TestReduceBoth_OverReduce(t *testing.T) {
	tracker := NewTracker()

	tracker.UpdateFromTrade("UP", 5, decimal.NewFromFloat(0.30))
	tracker.UpdateFromTrade("DOWN", 5, decimal.NewFromFloat(0.70))

	tracker.ReduceBoth(10)

	assert.Equal(t, int64(0), tracker.UpSize())
	assert.Equal(t, int64(0), tracker.DownSize())
	assert.True(t, tracker.UpAvg().IsZero())
	assert.True(t, tracker.DownAvg().IsZero())
}

// TestReset tests complete position reset
func TestReset(t *testing.T) {
	tracker := NewTracker()

	tracker.UpdateFromTrade("UP", 100, decimal.NewFromFloat(0.30))
	tracker.UpdateFromTrade("DOWN", 50, decimal.NewFromFloat(0.70))

	tracker.Reset()

	assert.Equal(t, int64(0), tracker.UpSize())
	assert.Equal(t, int64(0), tracker.DownSize())
	assert.True(t, tracker.UpAvg().IsZero())
	assert.True(t, tracker.DownAvg().IsZero())
	assert.True(t, tracker.IsBalanced())
}

// TestWeightedAvg_EdgeCases tests weighted average edge cases
func TestWeightedAvg_EdgeCases(t *testing.T) {
	tests := []struct {
		name     string
		oldAvg   float64
		oldSize  int64
		price    float64
		newSize  int64
		wantZero bool
	}{
		{
			name:     "zero total size",
			oldAvg:   0.30,
			oldSize:  0,
			price:    0.40,
			newSize:  0,
			wantZero: true,
		},
		{
			name:     "zero old size",
			oldAvg:   0,
			oldSize:  0,
			price:    0.40,
			newSize:  10,
			wantZero: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := weightedAvg(
				decimal.NewFromFloat(tt.oldAvg),
				tt.oldSize,
				decimal.NewFromFloat(tt.price),
				tt.newSize,
			)

			if tt.wantZero {
				assert.True(t, result.IsZero())
			} else {
				assert.False(t, result.IsZero())
			}
		})
	}
}

// TestTracker_ConcurrentAccess tests thread safety
func TestTracker_ConcurrentAccess(t *testing.T) {
	tracker := NewTracker()

	const numGoroutines = 100
	const tradesPerGoroutine = 100

	var wg sync.WaitGroup
	wg.Add(numGoroutines * 2)

	// Concurrent writes
	for i := 0; i < numGoroutines; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < tradesPerGoroutine; j++ {
				tracker.UpdateFromTrade("UP", 1, decimal.NewFromFloat(0.30))
			}
		}()

		go func() {
			defer wg.Done()
			for j := 0; j < tradesPerGoroutine; j++ {
				tracker.UpdateFromTrade("DOWN", 1, decimal.NewFromFloat(0.70))
			}
		}()
	}

	wg.Wait()

	assert.Equal(t, int64(numGoroutines*tradesPerGoroutine), tracker.UpSize())
	assert.Equal(t, int64(numGoroutines*tradesPerGoroutine), tracker.DownSize())
	assert.True(t, tracker.IsBalanced())
}

// TestTracker_ConcurrentReadWrite tests concurrent reads and writes
func TestTracker_ConcurrentReadWrite(t *testing.T) {
	tracker := NewTracker()

	// Pre-populate
	tracker.UpdateFromTrade("UP", 100, decimal.NewFromFloat(0.30))
	tracker.UpdateFromTrade("DOWN", 100, decimal.NewFromFloat(0.70))

	var wg sync.WaitGroup

	// Writers
	wg.Add(10)
	for i := 0; i < 10; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				tracker.ApplyTrade("UP", "BUY", 1, decimal.NewFromFloat(0.30))
			}
		}()
	}

	// Readers
	wg.Add(10)
	for i := 0; i < 10; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_ = tracker.GetNetPosition()
				_ = tracker.UpAvg()
				_ = tracker.DownAvg()
				_ = tracker.IsBalanced()
			}
		}()
	}

	wg.Wait()

	// Should not panic or deadlock
	assert.NotNil(t, tracker)
}
