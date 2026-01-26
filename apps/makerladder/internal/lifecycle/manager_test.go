package lifecycle

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ============================================================================
// NewManager 测试
// ============================================================================

// TestNewManager_Basic tests manager creation
func TestNewManager_Basic(t *testing.T) {
	cfg := &config.LifecycleConfig{
		AutoRotate: true,
	}
	marketCfg := &config.MarketConfig{
		BaseSlug:    "btc-updown-15m-1768747500",
		StepSeconds: 900,
	}
	pos := position.NewTracker()

	manager := NewManager(cfg, marketCfg, nil, pos)

	require.NotNil(t, manager)
	assert.Equal(t, "btc-updown-15m-1768747500", manager.currentSlug)
	assert.Nil(t, manager.currentMarket)
	assert.Nil(t, manager.nextMarket)
	assert.NotNil(t, manager.position)
}

// TestNewManager_NilConfig tests manager with nil lifecycle config
func TestNewManager_NilConfig(t *testing.T) {
	marketCfg := &config.MarketConfig{BaseSlug: "test-slug"}
	manager := NewManager(nil, marketCfg, nil, position.NewTracker())

	require.NotNil(t, manager)
	assert.Nil(t, manager.cfg)
	assert.False(t, manager.IsAutoRotateEnabled())
}

// ============================================================================
// IsAutoRotateEnabled 测试
// ============================================================================

// TestManager_IsAutoRotateEnabled tests auto-rotate configuration
func TestManager_IsAutoRotateEnabled(t *testing.T) {
	tests := []struct {
		name     string
		cfg      *config.LifecycleConfig
		expected bool
	}{
		{
			name:     "enabled",
			cfg:      &config.LifecycleConfig{AutoRotate: true},
			expected: true,
		},
		{
			name:     "disabled",
			cfg:      &config.LifecycleConfig{AutoRotate: false},
			expected: false,
		},
		{
			name:     "nil config",
			cfg:      nil,
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			marketCfg := &config.MarketConfig{BaseSlug: "test"}
			manager := NewManager(tt.cfg, marketCfg, nil, position.NewTracker())

			assert.Equal(t, tt.expected, manager.IsAutoRotateEnabled())
		})
	}
}

// ============================================================================
// GetCurrentMarket / GetCurrentSlug / GetNextMarket 测试
// ============================================================================

// TestManager_GetCurrentMarket tests getting current market
func TestManager_GetCurrentMarket(t *testing.T) {
	cfg := &config.LifecycleConfig{}
	marketCfg := &config.MarketConfig{BaseSlug: "test"}
	manager := NewManager(cfg, marketCfg, nil, position.NewTracker())

	// Initially nil
	assert.Nil(t, manager.GetCurrentMarket())

	// Set a market
	testMarket := &market.Market{ID: "market-123"}
	manager.mu.Lock()
	manager.currentMarket = testMarket
	manager.mu.Unlock()

	result := manager.GetCurrentMarket()
	assert.Equal(t, "market-123", result.ID)
}

// TestManager_GetCurrentSlug tests getting current slug
func TestManager_GetCurrentSlug(t *testing.T) {
	marketCfg := &config.MarketConfig{BaseSlug: "btc-updown-15m-1768747500"}
	manager := NewManager(nil, marketCfg, nil, position.NewTracker())

	assert.Equal(t, "btc-updown-15m-1768747500", manager.GetCurrentSlug())

	// Update slug
	manager.mu.Lock()
	manager.currentSlug = "btc-updown-15m-1768748400"
	manager.mu.Unlock()

	assert.Equal(t, "btc-updown-15m-1768748400", manager.GetCurrentSlug())
}

// TestManager_GetNextMarket tests getting next market
func TestManager_GetNextMarket(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	// Initially nil
	assert.Nil(t, manager.GetNextMarket())

	// Set next market
	nextMarket := &market.Market{ID: "next-market-123"}
	manager.mu.Lock()
	manager.nextMarket = nextMarket
	manager.mu.Unlock()

	result := manager.GetNextMarket()
	require.NotNil(t, result)
	assert.Equal(t, "next-market-123", result.ID)
}

// ============================================================================
// SwitchToNextMarket 测试
// ============================================================================

// TestManager_SwitchToNextMarket_NoNextMarket tests switching without prepared next market
func TestManager_SwitchToNextMarket_NoNextMarket(t *testing.T) {
	cfg := &config.LifecycleConfig{}
	marketCfg := &config.MarketConfig{BaseSlug: "test"}
	manager := NewManager(cfg, marketCfg, nil, position.NewTracker())

	_, err := manager.SwitchToNextMarket()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "next market not prepared")
}

// TestManager_SwitchToNextMarket_Success tests successful market switch
func TestManager_SwitchToNextMarket_Success(t *testing.T) {
	pos := position.NewTracker()
	pos.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.30))

	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, pos)

	// Set current market
	currentMarket := &market.Market{
		ID:           "current-market",
		ConditionID:  "0x1234567890abcdef",
		NegRisk:      true,
		Slug:         "btc-updown-15m-1768747500",
		ClobTokenIds: `["111111111111111111111","222222222222222222222"]`,
	}
	manager.mu.Lock()
	manager.currentMarket = currentMarket
	manager.currentInfo = &types.MarketInfo{
		MarketID:    "current-market",
		ConditionID: "0x1234567890abcdef",
		UpTokenID:   "111111111111111111111",
		DownTokenID: "222222222222222222222",
	}
	manager.mu.Unlock()

	// Set next market
	nextMarket := &market.Market{
		ID:           "next-market",
		ConditionID:  "0xabcdef1234567890",
		NegRisk:      false,
		Slug:         "btc-updown-15m-1768748400",
		EndDate:      time.Now().Add(15 * time.Minute).Format(time.RFC3339),
		ClobTokenIds: `["12345678901234567890","98765432109876543210"]`,
	}
	manager.mu.Lock()
	manager.nextMarket = nextMarket
	manager.mu.Unlock()

	// Switch
	info, err := manager.SwitchToNextMarket()

	require.NoError(t, err)
	require.NotNil(t, info)

	// Verify current market is now next market
	assert.Equal(t, "next-market", manager.GetCurrentMarket().ID)
	assert.Equal(t, "btc-updown-15m-1768748400", manager.GetCurrentSlug())

	// Verify next market is cleared
	assert.Nil(t, manager.GetNextMarket())

	// Verify previous condition ID is saved
	condID, negRisk := manager.GetPreviousConditionID()
	assert.Equal(t, "0x1234567890abcdef", condID)
	assert.True(t, negRisk)

	// Verify position is reset
	assert.Equal(t, int64(0), pos.UpSize())
}

// TestManager_SwitchToNextMarket_NoPreviousMarket tests switch without previous market
func TestManager_SwitchToNextMarket_NoPreviousMarket(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	// Only set next market (no current market)
	nextMarket := &market.Market{
		ID:           "next-market",
		Slug:         "btc-updown-15m-1768748400",
		EndDate:      time.Now().Add(15 * time.Minute).Format(time.RFC3339),
		ClobTokenIds: `["12345678901234567890","98765432109876543210"]`,
	}
	manager.mu.Lock()
	manager.nextMarket = nextMarket
	manager.mu.Unlock()

	_, err := manager.SwitchToNextMarket()

	require.NoError(t, err)

	// No previous condition ID should be saved
	condID, _ := manager.GetPreviousConditionID()
	assert.Empty(t, condID)
}

// ============================================================================
// HandleMarketEnd 测试
// ============================================================================

// TestManager_HandleMarketEnd_NilCallbacks tests nil callback handling
func TestManager_HandleMarketEnd_NilCallbacks(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	err := manager.HandleMarketEnd(context.Background(), nil, nil)

	assert.NoError(t, err)
}

// TestManager_HandleMarketEnd_WithCallbacks tests with actual callbacks
func TestManager_HandleMarketEnd_WithCallbacks(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	cancelCalled := false
	flushCalled := false

	cancelOrders := func(ctx context.Context) (*trading.CancelResponse, error) {
		cancelCalled = true
		return &trading.CancelResponse{
			Canceled:    []string{"order-1", "order-2"},
			NotCanceled: map[string]string{},
		}, nil
	}

	forceFlush := func() {
		flushCalled = true
	}

	err := manager.HandleMarketEnd(context.Background(), cancelOrders, forceFlush)

	assert.NoError(t, err)
	assert.True(t, cancelCalled)
	assert.True(t, flushCalled)
}

// TestManager_HandleMarketEnd_CancelError tests cancel error handling
func TestManager_HandleMarketEnd_CancelError(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	cancelOrders := func(ctx context.Context) (*trading.CancelResponse, error) {
		return nil, fmt.Errorf("cancel failed")
	}

	// Should not return error, just log warning
	err := manager.HandleMarketEnd(context.Background(), cancelOrders, nil)

	assert.NoError(t, err)
}

// ============================================================================
// GetPreviousConditionID / HasPreviousMarket 测试
// ============================================================================

// TestManager_GetPreviousConditionID tests getting previous condition ID
func TestManager_GetPreviousConditionID(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	// Initially empty
	condID, negRisk := manager.GetPreviousConditionID()
	assert.Empty(t, condID)
	assert.False(t, negRisk)

	// Set previous condition ID
	manager.mu.Lock()
	manager.prevConditionID = "0x1234567890abcdef"
	manager.prevNegRisk = true
	manager.mu.Unlock()

	condID, negRisk = manager.GetPreviousConditionID()
	assert.Equal(t, "0x1234567890abcdef", condID)
	assert.True(t, negRisk)
}

// TestManager_HasPreviousMarket tests checking for previous market
func TestManager_HasPreviousMarket(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	// Initially no previous market
	assert.False(t, manager.HasPreviousMarket())

	// Set previous condition ID
	manager.mu.Lock()
	manager.prevConditionID = "0x1234"
	manager.mu.Unlock()

	assert.True(t, manager.HasPreviousMarket())
}

// ============================================================================
// RedeemPreviousMarket 测试
// ============================================================================

// TestManager_RedeemPreviousMarket_NoPreviousMarket tests redeem with no previous market
func TestManager_RedeemPreviousMarket_NoPreviousMarket(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	err := manager.RedeemPreviousMarket(context.Background())

	assert.NoError(t, err)
}

// TestManager_RedeemPreviousMarket_NoSDK tests redeem without SDK
func TestManager_RedeemPreviousMarket_NoSDK(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	manager.mu.Lock()
	manager.prevConditionID = "0x1234"
	manager.mu.Unlock()

	// Should not return error, just log warning
	err := manager.RedeemPreviousMarket(context.Background())

	assert.NoError(t, err)
	// Previous condition ID should still be set
	assert.True(t, manager.HasPreviousMarket())
}

// ============================================================================
// parseSlugEpoch 测试
// ============================================================================

// TestParseSlugEpoch tests slug parsing
func TestParseSlugEpoch(t *testing.T) {
	tests := []struct {
		name        string
		slug        string
		wantEpoch   int64
		wantPrefix  string
		wantErr     bool
		errContains string
	}{
		{
			name:       "valid 15m slug",
			slug:       "btc-updown-15m-1768747500",
			wantEpoch:  1768747500,
			wantPrefix: "btc-updown-15m-",
			wantErr:    false,
		},
		{
			name:       "valid eth slug",
			slug:       "eth-updown-15m-1768747500",
			wantEpoch:  1768747500,
			wantPrefix: "eth-updown-15m-",
			wantErr:    false,
		},
		{
			name:       "valid 1h slug",
			slug:       "btc-updown-1h-1768747500",
			wantEpoch:  1768747500,
			wantPrefix: "btc-updown-1h-",
			wantErr:    false,
		},
		{
			name:        "empty slug",
			slug:        "",
			wantErr:     true,
			errContains: "empty",
		},
		{
			name:        "no dash",
			slug:        "invalidslug",
			wantErr:     true,
			errContains: "invalid slug format",
		},
		{
			name:        "only prefix with dash",
			slug:        "btc-updown-15m-",
			wantErr:     true,
			errContains: "invalid slug format",
		},
		{
			name:        "non-numeric epoch",
			slug:        "btc-updown-15m-abc",
			wantErr:     true,
			errContains: "invalid epoch",
		},
		{
			name:        "dash at start",
			slug:        "-1768747500",
			wantErr:     true,
			errContains: "invalid slug format",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			epoch, prefix, err := parseSlugEpoch(tt.slug)

			if tt.wantErr {
				assert.Error(t, err)
				if tt.errContains != "" {
					assert.Contains(t, err.Error(), tt.errContains)
				}
			} else {
				require.NoError(t, err)
				assert.Equal(t, tt.wantEpoch, epoch)
				assert.Equal(t, tt.wantPrefix, prefix)
			}
		})
	}
}

// TestParseSlugEpoch_GenerateNextSlug tests generating next market slug
func TestParseSlugEpoch_GenerateNextSlug(t *testing.T) {
	currentSlug := "btc-updown-15m-1768747500"
	stepSeconds := int64(900) // 15 minutes

	epoch, prefix, err := parseSlugEpoch(currentSlug)
	require.NoError(t, err)

	// Generate next slug using fmt.Sprintf like the actual implementation
	nextSlug := fmt.Sprintf("%s%d", prefix, epoch+stepSeconds)

	assert.Equal(t, "btc-updown-15m-", prefix)
	assert.Equal(t, int64(1768747500), epoch)
	assert.Equal(t, "btc-updown-15m-1768748400", nextSlug)
}

// ============================================================================
// getMarketWindow 测试
// ============================================================================

// TestGetMarketWindow_WithEndDate tests market window extraction with end date
func TestGetMarketWindow_WithEndDate(t *testing.T) {
	endTime := time.Now().Add(15 * time.Minute)
	testMarket := &market.Market{
		EndDate: endTime.Format(time.RFC3339),
	}

	start, end := getMarketWindow(testMarket)

	assert.False(t, end.IsZero(), "end should be parsed from EndDate")
	// Without EventStartTime or StartDate, start is estimated as end - 15min
	assert.True(t, start.Before(end), "start should be before end")
	assert.Equal(t, 15*time.Minute, end.Sub(start).Round(time.Minute))
}

// TestGetMarketWindow_WithEventStartTime tests window with event start time
func TestGetMarketWindow_WithEventStartTime(t *testing.T) {
	startTime := time.Now()
	endTime := startTime.Add(15 * time.Minute)

	testMarket := &market.Market{
		EventStartTime: startTime.Format(time.RFC3339),
		EndDate:        endTime.Format(time.RFC3339),
	}

	start, end := getMarketWindow(testMarket)

	assert.False(t, start.IsZero())
	assert.False(t, end.IsZero())
}

// TestGetMarketWindow_NoEndDate tests fallback when no end date
func TestGetMarketWindow_NoEndDate(t *testing.T) {
	testMarket := &market.Market{}

	start, end := getMarketWindow(testMarket)

	// Both should be zero time when no dates are set
	assert.True(t, start.IsZero())
	assert.True(t, end.IsZero())
}

// ============================================================================
// 并发测试
// ============================================================================

// TestManager_ConcurrentAccess tests thread safety
func TestManager_ConcurrentAccess(t *testing.T) {
	cfg := &config.LifecycleConfig{}
	marketCfg := &config.MarketConfig{BaseSlug: "test"}
	manager := NewManager(cfg, marketCfg, nil, position.NewTracker())

	var wg sync.WaitGroup
	wg.Add(4)

	// Concurrent readers - GetCurrentMarket
	go func() {
		defer wg.Done()
		for range 100 {
			_ = manager.GetCurrentMarket()
		}
	}()

	// Concurrent readers - GetCurrentSlug
	go func() {
		defer wg.Done()
		for range 100 {
			_ = manager.GetCurrentSlug()
		}
	}()

	// Concurrent readers - GetPreviousConditionID
	go func() {
		defer wg.Done()
		for range 100 {
			_, _ = manager.GetPreviousConditionID()
		}
	}()

	// Concurrent writers
	go func() {
		defer wg.Done()
		for i := range 100 {
			manager.mu.Lock()
			manager.currentSlug = fmt.Sprintf("updated-slug-%d", i)
			manager.prevConditionID = fmt.Sprintf("condition-%d", i)
			manager.mu.Unlock()
		}
	}()

	wg.Wait()

	// Should not panic
	assert.NotNil(t, manager)
}

// TestManager_ConcurrentSwitchAndRead tests concurrent switch and read
func TestManager_ConcurrentSwitchAndRead(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{BaseSlug: "test"}, nil, position.NewTracker())

	var wg sync.WaitGroup
	wg.Add(2)

	// Reader
	go func() {
		defer wg.Done()
		for range 100 {
			_ = manager.GetCurrentMarket()
			_ = manager.GetNextMarket()
			_ = manager.HasPreviousMarket()
		}
	}()

	// Writer (simulating switch preparation)
	go func() {
		defer wg.Done()
		for i := range 100 {
			manager.mu.Lock()
			manager.nextMarket = &market.Market{ID: fmt.Sprintf("market-%d", i)}
			manager.mu.Unlock()
		}
	}()

	wg.Wait()

	assert.NotNil(t, manager)
}

// ============================================================================
// 常量测试
// ============================================================================

// TestDefaultConstants tests default constant values
func TestDefaultConstants(t *testing.T) {
	assert.Equal(t, 1, defaultRedeemRetry)
}
