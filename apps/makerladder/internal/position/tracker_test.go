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
	assert.True(t, tracker.UpSize().IsZero())
	assert.True(t, tracker.DownSize().IsZero())
	assert.True(t, tracker.UpAvg().IsZero())
	assert.True(t, tracker.DownAvg().IsZero())
	assert.True(t, tracker.GetNetPosition().IsZero())
	assert.True(t, tracker.IsBalanced())
}

// TestApplyTrade_SingleBuy tests single buy trade
func TestApplyTrade_SingleBuy(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.30))

	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(10)))
	assert.True(t, tracker.UpAvg().Equal(decimal.NewFromFloat(0.30)))
	assert.True(t, tracker.DownSize().IsZero())
}

// TestApplyTrade_WeightedAverage tests weighted average calculation
func TestApplyTrade_WeightedAverage(t *testing.T) {
	tracker := NewTracker()

	// First buy: 10 @ 0.30
	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.30))
	// Second buy: 5 @ 0.20
	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(5), decimal.NewFromFloat(0.20))

	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(15)))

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
				tracker.ApplyTrade(trade.outcome, trade.side, decimal.NewFromInt(trade.size), decimal.NewFromFloat(trade.price))
			}

			assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(tt.wantUpSize)))
			assert.True(t, tracker.DownSize().Equal(decimal.NewFromInt(tt.wantDownSize)))
		})
	}
}

// TestApplyTrade_SellResetsAverage tests that selling all resets average price
func TestApplyTrade_SellResetsAverage(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.30))
	assert.False(t, tracker.UpAvg().IsZero())

	tracker.ApplyTrade("UP", "SELL", decimal.NewFromInt(10), decimal.NewFromFloat(0.50))

	assert.True(t, tracker.UpSize().IsZero())
	assert.True(t, tracker.UpAvg().IsZero(), "expected avg to reset to zero")
}

// TestApplyTrade_OverSell tests selling more than owned
func TestApplyTrade_OverSell(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(5), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("UP", "SELL", decimal.NewFromInt(10), decimal.NewFromFloat(0.40))

	assert.True(t, tracker.UpSize().IsZero())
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
				tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(tt.upSize), decimal.NewFromFloat(0.30))
			}
			if tt.downSize > 0 {
				tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(tt.downSize), decimal.NewFromFloat(0.70))
			}

			assert.True(t, tracker.GetNetPosition().Equal(decimal.NewFromInt(tt.wantNet)))
			assert.Equal(t, tt.wantBal, tracker.IsBalanced())
		})
	}
}

// TestSyncFromBalances tests balance synchronization
func TestSyncFromBalances_OnlyUpdatesMined(t *testing.T) {
	tracker := NewTracker()

	// Build MATCHED position with known average
	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.25))
	tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(5), decimal.NewFromFloat(0.75))
	originalUpAvg := tracker.UpAvg()
	originalDownAvg := tracker.DownAvg()

	// Sync with chain balance (simulating only partial MINED)
	tracker.SyncFromBalances(decimal.NewFromInt(7), decimal.NewFromInt(3))

	// MATCHED 仓位和均价应该保持不变
	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(10)),
		"MATCHED UP size should not change")
	assert.True(t, tracker.DownSize().Equal(decimal.NewFromInt(5)),
		"MATCHED DOWN size should not change")
	assert.True(t, tracker.UpAvg().Equal(originalUpAvg),
		"UP average should be preserved")
	assert.True(t, tracker.DownAvg().Equal(originalDownAvg),
		"DOWN average should be preserved")

	// MINED 仓位应该更新为链上余额
	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(7)),
		"MINED UP size should update to chain balance")
	assert.True(t, tracker.MinedDownSize().Equal(decimal.NewFromInt(3)),
		"MINED DOWN size should update to chain balance")
}

// TestSyncFromBalances_ZeroBalance tests syncing with zero balance
func TestSyncFromBalances_ZeroBalance(t *testing.T) {
	tracker := NewTracker()

	// Build position
	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.25))
	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(10))
	assert.False(t, tracker.UpAvg().IsZero())

	// Sync with zero balance
	tracker.SyncFromBalances(decimal.Zero, decimal.Zero)

	// MATCHED 仓位和均价应该保持不变
	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(10)),
		"MATCHED size should not change")
	assert.True(t, tracker.UpAvg().Equal(decimal.NewFromFloat(0.25)),
		"average should be preserved")

	// MINED 仓位应该为 0
	assert.True(t, tracker.MinedUpSize().IsZero(),
		"MINED size should be zero")
	assert.True(t, tracker.MinedDownSize().IsZero(),
		"MINED size should be zero")
}

// TestSyncFromBalances_NoTolerance tests that all values are synced immediately
func TestSyncFromBalances_NoTolerance(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.25))
	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(10))

	// 链上余额即使只差 1 也会立即同步到 MINED
	tracker.SyncFromBalances(decimal.NewFromInt(11), decimal.Zero)

	// MATCHED 仓位不变
	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(10)),
		"MATCHED size should not change")

	// MINED 仓位立即更新（无容差）
	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(11)),
		"MINED size should update immediately")

	// 再次同步，差异为 2
	tracker.SyncFromBalances(decimal.NewFromInt(12), decimal.Zero)

	// MATCHED 仓位仍然不变
	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(10)))

	// MINED 仓位更新
	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(12)))
}

// TestReduceBoth tests merge operation reducing both sides
func TestReduceBoth(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(20), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(20), decimal.NewFromFloat(0.70))

	tracker.ReduceBoth(decimal.NewFromInt(10))

	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(10)))
	assert.True(t, tracker.DownSize().Equal(decimal.NewFromInt(10)))
}

// TestReduceBoth_ToZero tests reducing to zero resets averages
func TestReduceBoth_ToZero(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.70))

	tracker.ReduceBoth(decimal.NewFromInt(10))

	assert.True(t, tracker.UpSize().IsZero())
	assert.True(t, tracker.DownSize().IsZero())
	assert.True(t, tracker.UpAvg().IsZero())
	assert.True(t, tracker.DownAvg().IsZero())
}

// TestReduceBoth_OverReduce tests reducing more than available
func TestReduceBoth_OverReduce(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(5), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(5), decimal.NewFromFloat(0.70))

	tracker.ReduceBoth(decimal.NewFromInt(10))

	assert.True(t, tracker.UpSize().IsZero())
	assert.True(t, tracker.DownSize().IsZero())
	assert.True(t, tracker.UpAvg().IsZero())
	assert.True(t, tracker.DownAvg().IsZero())
}

// TestReset tests complete position reset
func TestReset(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(100), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(50), decimal.NewFromFloat(0.70))

	tracker.Reset()

	assert.True(t, tracker.UpSize().IsZero())
	assert.True(t, tracker.DownSize().IsZero())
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
				decimal.NewFromInt(tt.oldSize),
				decimal.NewFromFloat(tt.price),
				decimal.NewFromInt(tt.newSize),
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
				tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(1), decimal.NewFromFloat(0.30))
			}
		}()

		go func() {
			defer wg.Done()
			for j := 0; j < tradesPerGoroutine; j++ {
				tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(1), decimal.NewFromFloat(0.70))
			}
		}()
	}

	wg.Wait()

	expectedSize := decimal.NewFromInt(int64(numGoroutines * tradesPerGoroutine))
	assert.True(t, tracker.UpSize().Equal(expectedSize))
	assert.True(t, tracker.DownSize().Equal(expectedSize))
	assert.True(t, tracker.IsBalanced())
}

// TestTracker_ConcurrentReadWrite tests concurrent reads and writes
func TestTracker_ConcurrentReadWrite(t *testing.T) {
	tracker := NewTracker()

	// Pre-populate
	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(100), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(100), decimal.NewFromFloat(0.70))

	var wg sync.WaitGroup

	// Writers
	wg.Add(10)
	for i := 0; i < 10; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(1), decimal.NewFromFloat(0.30))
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

// ============================================================================
// MINED 仓位测试
// ============================================================================

// TestApplyMinedTrade_Buy tests MINED buy trades
func TestApplyMinedTrade_Buy(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(10))
	tracker.ApplyMinedTrade("DOWN", "BUY", decimal.NewFromInt(5))

	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(10)))
	assert.True(t, tracker.MinedDownSize().Equal(decimal.NewFromInt(5)))
}

// TestApplyMinedTrade_Sell tests MINED sell trades
func TestApplyMinedTrade_Sell(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(20))
	tracker.ApplyMinedTrade("UP", "SELL", decimal.NewFromInt(5))

	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(15)))
}

// TestApplyMinedTrade_OverSell tests selling more than owned
func TestApplyMinedTrade_OverSell(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(5))
	tracker.ApplyMinedTrade("UP", "SELL", decimal.NewFromInt(10))

	assert.True(t, tracker.MinedUpSize().IsZero(), "should not go negative")
}

// TestApplyMinedTrade_InvalidSize tests that zero/negative size is ignored
func TestApplyMinedTrade_InvalidSize(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(10))
	tracker.ApplyMinedTrade("UP", "BUY", decimal.Zero)
	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(-5))

	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(10)), "zero/negative size should be ignored")
}

// TestGetMinedNetPosition tests MINED net position calculation
func TestGetMinedNetPosition(t *testing.T) {
	tests := []struct {
		name         string
		minedUp      int64
		minedDown    int64
		wantNet      int64
		wantMergable int64
	}{
		{
			name:         "balanced",
			minedUp:      10,
			minedDown:    10,
			wantNet:      0,
			wantMergable: 10,
		},
		{
			name:         "long UP",
			minedUp:      15,
			minedDown:    5,
			wantNet:      10,
			wantMergable: 5,
		},
		{
			name:         "long DOWN",
			minedUp:      5,
			minedDown:    15,
			wantNet:      -10,
			wantMergable: 5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tracker := NewTracker()
			tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(tt.minedUp))
			tracker.ApplyMinedTrade("DOWN", "BUY", decimal.NewFromInt(tt.minedDown))

			assert.True(t, tracker.GetMinedNetPosition().Equal(decimal.NewFromInt(tt.wantNet)))
			assert.True(t, tracker.MergeableSize().Equal(decimal.NewFromInt(tt.wantMergable)))
		})
	}
}

// TestReduceMinedBoth tests reducing only MINED positions
func TestReduceMinedBoth(t *testing.T) {
	tracker := NewTracker()

	// 设置 MATCHED 和 MINED 仓位
	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(20), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(20), decimal.NewFromFloat(0.70))
	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(20))
	tracker.ApplyMinedTrade("DOWN", "BUY", decimal.NewFromInt(20))

	// 只减少 MINED
	tracker.ReduceMinedBoth(decimal.NewFromInt(10))

	// MATCHED 应该不变
	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(20)))
	assert.True(t, tracker.DownSize().Equal(decimal.NewFromInt(20)))

	// MINED 应该减少
	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(10)))
	assert.True(t, tracker.MinedDownSize().Equal(decimal.NewFromInt(10)))
}

// TestReduceMinedBoth_InvalidSize tests that zero/negative size is ignored
func TestReduceMinedBoth_InvalidSize(t *testing.T) {
	tracker := NewTracker()
	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(10))
	tracker.ApplyMinedTrade("DOWN", "BUY", decimal.NewFromInt(10))

	tracker.ReduceMinedBoth(decimal.Zero)
	tracker.ReduceMinedBoth(decimal.NewFromInt(-5))

	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(10)))
	assert.True(t, tracker.MinedDownSize().Equal(decimal.NewFromInt(10)))
}

// ============================================================================
// 快照测试
// ============================================================================

// TestGetSnapshot tests consistent snapshot
func TestGetSnapshot(t *testing.T) {
	tracker := NewTracker()

	// 设置各种仓位
	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(100), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(80), decimal.NewFromFloat(0.70))
	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(90))
	tracker.ApplyMinedTrade("DOWN", "BUY", decimal.NewFromInt(70))

	snap := tracker.GetSnapshot()

	// MATCHED 状态
	assert.True(t, snap.UpSize.Equal(decimal.NewFromInt(100)))
	assert.True(t, snap.DownSize.Equal(decimal.NewFromInt(80)))
	assert.True(t, snap.UpAvg.Equal(decimal.NewFromFloat(0.30)))
	assert.True(t, snap.DownAvg.Equal(decimal.NewFromFloat(0.70)))

	// MINED 状态
	assert.True(t, snap.MinedUpSize.Equal(decimal.NewFromInt(90)))
	assert.True(t, snap.MinedDownSize.Equal(decimal.NewFromInt(70)))

	// 计算值
	assert.True(t, snap.NetPosition.Equal(decimal.NewFromInt(20)))      // 100 - 80
	assert.True(t, snap.MinedNetPosition.Equal(decimal.NewFromInt(20))) // 90 - 70
	assert.True(t, snap.MergeableSize.Equal(decimal.NewFromInt(70)))    // min(90, 70)
}

// ============================================================================
// ApplyTrade 验证测试
// ============================================================================

// TestApplyTrade_InvalidSize tests that zero/negative size is ignored
func TestApplyTrade_InvalidSize(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("UP", "BUY", decimal.Zero, decimal.NewFromFloat(0.40))
	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(-5), decimal.NewFromFloat(0.50))

	assert.True(t, tracker.UpSize().Equal(decimal.NewFromInt(10)), "zero/negative size should be ignored")
	assert.True(t, tracker.UpAvg().Equal(decimal.NewFromFloat(0.30)), "avg should not change")
}

// TestApplyTrade_InvalidSide tests that invalid side is ignored
func TestApplyTrade_InvalidSide(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "HOLD", decimal.NewFromInt(10), decimal.NewFromFloat(0.30))

	assert.True(t, tracker.UpSize().IsZero())
}

// ============================================================================
// Reset 测试 (包含 MINED)
// ============================================================================

// TestReset_IncludesMined tests that reset clears MINED positions too
func TestReset_IncludesMined(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", decimal.NewFromInt(100), decimal.NewFromFloat(0.30))
	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(80))
	tracker.ApplyMinedTrade("DOWN", "BUY", decimal.NewFromInt(50))

	tracker.Reset()

	assert.True(t, tracker.UpSize().IsZero())
	assert.True(t, tracker.MinedUpSize().IsZero())
	assert.True(t, tracker.MinedDownSize().IsZero())
	assert.True(t, tracker.GetMinedNetPosition().IsZero())
	assert.True(t, tracker.MergeableSize().IsZero())
}

// ============================================================================
// SyncFromBalances MINED 测试
// ============================================================================

// TestSyncFromBalances_UpdatesMined tests that sync updates MINED positions
func TestSyncFromBalances_UpdatesMined(t *testing.T) {
	tracker := NewTracker()

	// 初始 MINED 仓位
	tracker.ApplyMinedTrade("UP", "BUY", decimal.NewFromInt(10))
	tracker.ApplyMinedTrade("DOWN", "BUY", decimal.NewFromInt(10))

	// 同步后 MINED 应该被链上余额覆盖
	tracker.SyncFromBalances(decimal.NewFromInt(50), decimal.NewFromInt(30))

	assert.True(t, tracker.MinedUpSize().Equal(decimal.NewFromInt(50)))
	assert.True(t, tracker.MinedDownSize().Equal(decimal.NewFromInt(30)))
}
