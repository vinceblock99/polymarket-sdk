package merge

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ============================================================================
// 测试辅助函数
// ============================================================================

// createTestManager 创建测试用 Manager (无 SDK)
func createTestManager(threshold int64) *Manager {
	cfg := &config.MergeConfig{
		MergeThreshold: threshold,
	}
	marketInfo := &types.MarketInfo{
		ConditionID: "0x1234567890abcdef1234567890abcdef1234567890abcdef1234567890abcdef",
		UpTokenID:   "12345",
		DownTokenID: "67890",
		NegRisk:     false,
	}
	pos := position.NewTracker()

	return NewManager(cfg, marketInfo, nil, pos, common.Address{})
}

// ============================================================================
// NewManager 测试
// ============================================================================

// TestNewManager_Basic tests manager creation
func TestNewManager_Basic(t *testing.T) {
	manager := createTestManager(50)

	require.NotNil(t, manager)
	assert.NotNil(t, manager.requestCh)
	assert.NotNil(t, manager.resultCh)
	assert.NotNil(t, manager.closeCh)
	assert.Equal(t, int64(0), manager.PendingSize())
	assert.Equal(t, int64(50), manager.mergeThreshold)
}

// TestNewManager_DefaultThreshold tests default threshold when config is zero
func TestNewManager_DefaultThreshold(t *testing.T) {
	cfg := &config.MergeConfig{
		MergeThreshold: 0, // Should use default
	}
	marketInfo := &types.MarketInfo{
		ConditionID: "0x1234",
		UpTokenID:   "12345",
		DownTokenID: "67890",
	}

	manager := NewManager(cfg, marketInfo, nil, position.NewTracker(), common.Address{})

	require.NotNil(t, manager)
	assert.Equal(t, int64(defaultMergeThreshold), manager.mergeThreshold)
}

// ============================================================================
// UpdateMarketInfo 测试
// ============================================================================

// TestManager_UpdateMarketInfo tests market info update
func TestManager_UpdateMarketInfo(t *testing.T) {
	manager := createTestManager(50)

	// Add some pending size
	manager.QueueMerge(20, false)
	assert.Equal(t, int64(20), manager.PendingSize())

	// Update market info
	newMarket := &types.MarketInfo{
		ConditionID: "0xnewcondition",
		UpTokenID:   "11111",
		DownTokenID: "22222",
		NegRisk:     true,
	}
	manager.UpdateMarketInfo(newMarket)

	// Verify market info is updated
	assert.Equal(t, newMarket, manager.market)
	assert.Equal(t, common.HexToHash("0xnewcondition"), manager.conditionID)

	// Pending size should be reset after market switch
	assert.Equal(t, int64(0), manager.PendingSize())
}

// TestManager_UpdateMarketInfo_Nil tests nil market info handling
func TestManager_UpdateMarketInfo_Nil(t *testing.T) {
	manager := createTestManager(50)
	originalMarket := manager.market

	manager.UpdateMarketInfo(nil)

	// Should not change anything
	assert.Equal(t, originalMarket, manager.market)
}

// ============================================================================
// QueueMerge 测试
// ============================================================================

// TestManager_QueueMerge_BelowThreshold tests that small merges are deferred
func TestManager_QueueMerge_BelowThreshold(t *testing.T) {
	manager := createTestManager(50)

	// Queue merge below threshold
	queued := manager.QueueMerge(10, false)

	assert.False(t, queued, "should not queue merge below threshold")
	assert.Equal(t, int64(10), manager.PendingSize())
}

// TestManager_QueueMerge_AtThreshold tests merging at threshold
func TestManager_QueueMerge_AtThreshold(t *testing.T) {
	manager := createTestManager(50)

	// Queue merges up to threshold
	manager.QueueMerge(30, false)
	assert.Equal(t, int64(30), manager.PendingSize())

	queued := manager.QueueMerge(20, false) // Total = 50, meets threshold

	assert.True(t, queued, "should queue merge at threshold")
	assert.Equal(t, int64(0), manager.PendingSize(), "pending should be reset after queuing")
}

// TestManager_QueueMerge_Force tests forced merge ignoring threshold
func TestManager_QueueMerge_Force(t *testing.T) {
	manager := createTestManager(100)

	// Queue small amount
	manager.QueueMerge(10, false)
	assert.Equal(t, int64(10), manager.PendingSize())

	// Force merge despite not meeting threshold
	queued := manager.QueueMerge(5, true)

	assert.True(t, queued, "should queue merge when forced")
	assert.Equal(t, int64(0), manager.PendingSize())
}

// TestManager_QueueMerge_ZeroSize tests zero size rejection
func TestManager_QueueMerge_ZeroSize(t *testing.T) {
	manager := createTestManager(50)

	queued := manager.QueueMerge(0, false)

	assert.False(t, queued, "should not queue zero size merge")
	assert.Equal(t, int64(0), manager.PendingSize())
}

// TestManager_QueueMerge_NegativeSize tests negative size rejection
func TestManager_QueueMerge_NegativeSize(t *testing.T) {
	manager := createTestManager(50)

	queued := manager.QueueMerge(-10, false)

	assert.False(t, queued, "should not queue negative size merge")
	assert.Equal(t, int64(0), manager.PendingSize())
}

// ============================================================================
// ForceFlush 测试
// ============================================================================

// TestManager_ForceFlush tests force flush with pending size
func TestManager_ForceFlush(t *testing.T) {
	manager := createTestManager(100)

	// Accumulate some pending
	manager.QueueMerge(30, false)
	manager.QueueMerge(20, false)
	assert.Equal(t, int64(50), manager.PendingSize())

	// Force flush - it calls QueueMerge(0, true)
	flushed := manager.ForceFlush()

	// ForceFlush should queue a merge and clear pending size
	assert.True(t, flushed)
	assert.Equal(t, int64(0), manager.PendingSize())
}

// TestManager_ForceFlush_NoPending tests force flush with no pending
func TestManager_ForceFlush_NoPending(t *testing.T) {
	manager := createTestManager(50)

	flushed := manager.ForceFlush()

	assert.False(t, flushed, "should not flush when nothing is pending")
}

// ============================================================================
// Stats 测试
// ============================================================================

// TestManager_Stats_Initial tests initial statistics
func TestManager_Stats_Initial(t *testing.T) {
	manager := createTestManager(50)

	totalMerged, totalProfit, mergeCount := manager.Stats()

	assert.Equal(t, int64(0), totalMerged)
	assert.True(t, totalProfit.IsZero())
	assert.Equal(t, 0, mergeCount)
}

// ============================================================================
// 生命周期测试
// ============================================================================

// TestManager_Stop tests graceful shutdown
func TestManager_Stop(t *testing.T) {
	manager := createTestManager(50)

	// Stop should be idempotent
	manager.Stop()
	manager.Stop()

	// Should not panic
	assert.NotNil(t, manager)
}

// TestManager_Results_Channel tests result channel access
func TestManager_Results(t *testing.T) {
	manager := createTestManager(50)

	resultCh := manager.Results()

	assert.NotNil(t, resultCh)
}

// ============================================================================
// 类型测试
// ============================================================================

// TestRequest_Fields tests Request struct
func TestRequest_Fields(t *testing.T) {
	now := time.Now()
	req := Request{
		Size:      100,
		Timestamp: now,
	}

	assert.Equal(t, int64(100), req.Size)
	assert.Equal(t, now, req.Timestamp)
}

// TestResult_Fields tests Result struct
func TestResult_Fields(t *testing.T) {
	now := time.Now()
	result := Result{
		TxHash:    "0xabcdef",
		Size:      100,
		Profit:    decimal.NewFromFloat(5.5),
		Timestamp: now,
		Err:       nil,
	}

	assert.Equal(t, "0xabcdef", result.TxHash)
	assert.Equal(t, int64(100), result.Size)
	assert.True(t, result.Profit.Equal(decimal.NewFromFloat(5.5)))
	assert.Equal(t, now, result.Timestamp)
	assert.Nil(t, result.Err)
}

// TestResult_WithError tests Result with error
func TestResult_WithError(t *testing.T) {
	result := Result{
		Size: 100,
		Err:  ErrPolygonNotInitialized,
	}

	assert.Error(t, result.Err)
	assert.Equal(t, ErrPolygonNotInitialized, result.Err)
}

// ============================================================================
// calcProfit 测试
// ============================================================================

// TestManager_CalcProfit tests profit calculation
func TestManager_CalcProfit(t *testing.T) {
	manager := createTestManager(50)

	// Set up position with known averages
	manager.position.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.30))
	manager.position.ApplyTrade("DOWN", "BUY", 10, decimal.NewFromFloat(0.60))

	profit := manager.calcProfit(10)

	// Profit = revenue - cost = size - (upAvg + downAvg) * size
	// = 10 - (0.30 + 0.60) * 10 = 10 - 9 = 1
	expectedProfit := decimal.NewFromInt(10).Sub(
		decimal.NewFromFloat(0.90).Mul(decimal.NewFromInt(10)),
	)

	assert.True(t, profit.Equal(expectedProfit),
		"expected profit %s, got %s", expectedProfit.String(), profit.String())
}

// TestManager_CalcProfit_ZeroAverage tests profit when average is zero
func TestManager_CalcProfit_ZeroAverage(t *testing.T) {
	manager := createTestManager(50)

	// Position tracker has zero averages
	profit := manager.calcProfit(10)

	assert.True(t, profit.IsZero(), "profit should be zero when averages are zero")
}

// TestManager_CalcProfit_Profitable tests profitable merge
func TestManager_CalcProfit_Profitable(t *testing.T) {
	manager := createTestManager(50)

	// Total cost < 1.0 means profit
	manager.position.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.40))
	manager.position.ApplyTrade("DOWN", "BUY", 10, decimal.NewFromFloat(0.40))

	profit := manager.calcProfit(10)

	// Profit = 10 - (0.40 + 0.40) * 10 = 10 - 8 = 2
	assert.True(t, profit.GreaterThan(decimal.Zero),
		"merge should be profitable when total cost < 1.0")
}

// TestManager_CalcProfit_Unprofitable tests unprofitable merge
func TestManager_CalcProfit_Unprofitable(t *testing.T) {
	manager := createTestManager(50)

	// Total cost > 1.0 means loss
	manager.position.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.60))
	manager.position.ApplyTrade("DOWN", "BUY", 10, decimal.NewFromFloat(0.60))

	profit := manager.calcProfit(10)

	// Profit = 10 - (0.60 + 0.60) * 10 = 10 - 12 = -2
	assert.True(t, profit.LessThan(decimal.Zero),
		"merge should be unprofitable when total cost > 1.0")
}

// ============================================================================
// executeMerge 测试
// ============================================================================

// TestManager_ExecuteMerge_NoSDK tests merge execution without SDK
func TestManager_ExecuteMerge_NoSDK(t *testing.T) {
	manager := createTestManager(50)

	result := manager.executeMerge(context.Background(), 10, false)

	assert.Error(t, result.Err)
	assert.Equal(t, ErrPolygonNotInitialized, result.Err)
	assert.Equal(t, int64(10), result.Size)
}

// ============================================================================
// handleResult 测试
// ============================================================================

// TestManager_HandleResult_Success tests successful result handling
func TestManager_HandleResult_Success(t *testing.T) {
	manager := createTestManager(50)

	// Set up position
	manager.position.ApplyTrade("UP", "BUY", 20, decimal.NewFromFloat(0.40))
	manager.position.ApplyTrade("DOWN", "BUY", 20, decimal.NewFromFloat(0.40))

	result := Result{
		TxHash:    "0xabcdef",
		Size:      10,
		Profit:    decimal.NewFromFloat(2.0),
		Timestamp: time.Now(),
		Err:       nil,
	}

	manager.handleResult(result)

	totalMerged, totalProfit, mergeCount := manager.Stats()
	assert.Equal(t, int64(10), totalMerged)
	assert.True(t, totalProfit.Equal(decimal.NewFromFloat(2.0)))
	assert.Equal(t, 1, mergeCount)

	// Position should be reduced
	assert.Equal(t, int64(10), manager.position.UpSize())
	assert.Equal(t, int64(10), manager.position.DownSize())
}

// TestManager_HandleResult_Error tests error result handling
// After fix: failed merge size is NOT added back to pendingSize to prevent infinite retry loop
func TestManager_HandleResult_Error(t *testing.T) {
	manager := createTestManager(50)

	// Add some pending
	manager.QueueMerge(10, false)
	initialPending := manager.PendingSize()

	result := Result{
		Size: 20,
		Err:  ErrPolygonNotInitialized,
	}

	manager.handleResult(result)

	// After fix: failed size is NOT returned to pending (prevents infinite loop)
	assert.Equal(t, initialPending, manager.PendingSize())

	// Stats should not change
	totalMerged, _, mergeCount := manager.Stats()
	assert.Equal(t, int64(0), totalMerged)
	assert.Equal(t, 0, mergeCount)
}

// ============================================================================
// 并发测试
// ============================================================================

// TestManager_ConcurrentQueueMerge tests concurrent merge queueing
func TestManager_ConcurrentQueueMerge(t *testing.T) {
	manager := createTestManager(1000) // High threshold to avoid triggering

	const numGoroutines = 100
	const sizePerGoroutine = 5

	var wg sync.WaitGroup
	wg.Add(numGoroutines)

	for range numGoroutines {
		go func() {
			defer wg.Done()
			manager.QueueMerge(sizePerGoroutine, false)
		}()
	}

	wg.Wait()

	// Should accumulate all pending sizes
	assert.Equal(t, int64(numGoroutines*sizePerGoroutine), manager.PendingSize())
}

// TestManager_ConcurrentStats tests concurrent stats access
func TestManager_ConcurrentStats(t *testing.T) {
	manager := createTestManager(50)

	var wg sync.WaitGroup
	wg.Add(100)

	for range 100 {
		go func() {
			defer wg.Done()
			_, _, _ = manager.Stats()
		}()
	}

	wg.Wait()

	// Should not panic
	assert.NotNil(t, manager)
}

// TestManager_StartStop tests start and stop lifecycle
func TestManager_StartStop(t *testing.T) {
	manager := createTestManager(50)

	ctx, cancel := context.WithCancel(context.Background())

	manager.Start(ctx)

	// Give workers time to start
	time.Sleep(10 * time.Millisecond)

	cancel()
	manager.Stop()

	// Should not panic or deadlock
	assert.NotNil(t, manager)
}

// ============================================================================
// 错误测试
// ============================================================================

// TestErrors tests error constants
func TestErrors(t *testing.T) {
	assert.Error(t, ErrPolygonNotInitialized)
	assert.Error(t, ErrMergeTimeout)

	assert.Contains(t, ErrPolygonNotInitialized.Error(), "polygon")
	assert.Contains(t, ErrMergeTimeout.Error(), "timed out")
}
