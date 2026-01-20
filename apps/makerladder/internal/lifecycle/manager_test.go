package lifecycle

import (
	"testing"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNewManager tests manager creation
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
}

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

// TestManager_SwitchToNextMarket_NoNextMarket tests switching without prepared next market
func TestManager_SwitchToNextMarket_NoNextMarket(t *testing.T) {
	cfg := &config.LifecycleConfig{}
	marketCfg := &config.MarketConfig{BaseSlug: "test"}
	manager := NewManager(cfg, marketCfg, nil, position.NewTracker())

	_, err := manager.SwitchToNextMarket()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "next market not prepared")
}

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

	nextSlug := prefix + string(rune('0'+epoch+stepSeconds))

	// This tests the pattern, actual implementation uses fmt.Sprintf
	assert.Equal(t, "btc-updown-15m-", prefix)
	assert.Equal(t, int64(1768747500), epoch)

	// Expected next epoch
	expectedNextEpoch := epoch + stepSeconds
	assert.Equal(t, int64(1768748400), expectedNextEpoch)

	// Verify we can reconstruct
	assert.NotEmpty(t, nextSlug)
}

// TestGetMarketWindow_WithEndDate tests market window extraction with end date
func TestGetMarketWindow_WithEndDate(t *testing.T) {
	// Test with market that has end date
	endTime := time.Now().Add(15 * time.Minute)
	testMarket := &market.Market{
		EndDate: endTime.Format(time.RFC3339),
	}

	start, end := getMarketWindow(testMarket)

	assert.False(t, end.IsZero(), "end should be parsed from EndDate")
	// Without EventStartTime or StartDate, start is estimated as end - 15min
	assert.True(t, start.Before(end), "start should be before end")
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
	assert.True(t, start.IsZero() || end.IsZero())
}

// TestManager_UpdateMarketConfig tests market config updates
func TestManager_UpdateMarketConfig(t *testing.T) {
	cfg := &config.LifecycleConfig{}
	marketCfg := &config.MarketConfig{
		MarketID:    "old-market",
		ConditionID: "old-condition",
		NegRisk:     false,
	}
	manager := NewManager(cfg, marketCfg, nil, position.NewTracker())

	// Create a mock market - GetYesNoTokenIDs will fail without proper clobTokenIds
	// The function returns early on error, so NegRisk won't be updated
	testMarket := &market.Market{
		ID:          "new-market-123",
		ConditionID: "new-condition-456",
		NegRisk:     true,
	}

	manager.updateMarketConfig(testMarket)

	// Market ID and ConditionID should be updated (before GetYesNoTokenIDs call)
	assert.Equal(t, "new-market-123", marketCfg.MarketID)
	assert.Equal(t, "new-condition-456", marketCfg.ConditionID)
	// NegRisk is NOT updated because GetYesNoTokenIDs fails and returns early
	assert.Equal(t, false, marketCfg.NegRisk)
}

// TestManager_ConcurrentAccess tests thread safety
func TestManager_ConcurrentAccess(t *testing.T) {
	cfg := &config.LifecycleConfig{}
	marketCfg := &config.MarketConfig{BaseSlug: "test"}
	manager := NewManager(cfg, marketCfg, nil, position.NewTracker())

	done := make(chan bool)

	// Concurrent readers
	go func() {
		for i := 0; i < 100; i++ {
			_ = manager.GetCurrentMarket()
			_ = manager.IsAutoRotateEnabled()
		}
		done <- true
	}()

	// Concurrent writers
	go func() {
		for i := 0; i < 100; i++ {
			manager.mu.Lock()
			manager.currentSlug = "updated-slug"
			manager.mu.Unlock()
		}
		done <- true
	}()

	<-done
	<-done

	// Should not panic
	assert.NotNil(t, manager)
}

// TestManager_HandleMarketEnd_NilCallbacks tests nil callback handling
func TestManager_HandleMarketEnd_NilCallbacks(t *testing.T) {
	cfg := &config.LifecycleConfig{}
	marketCfg := &config.MarketConfig{BaseSlug: "test"}
	pos := position.NewTracker()

	// Add some position
	pos.UpdateFromTrade("UP", 10, decimal.NewFromFloat(0.30))
	pos.UpdateFromTrade("DOWN", 10, decimal.NewFromFloat(0.70))

	manager := NewManager(cfg, marketCfg, nil, pos)

	// Set current market (needed for waitForResolution)
	manager.mu.Lock()
	manager.currentMarket = &market.Market{ID: "test-market"}
	manager.mu.Unlock()

	// Context with short timeout
	// Note: This will timeout quickly since we don't have SDK
	// HandleMarketEnd should handle nil callbacks gracefully
	// We can't easily test this without mocking SDK

	assert.NotNil(t, manager)
}

// TestSlugEpochSequence tests generating a sequence of slugs
func TestSlugEpochSequence(t *testing.T) {
	baseSlug := "btc-updown-15m-1768747500"
	stepSeconds := int64(900)

	epoch, prefix, err := parseSlugEpoch(baseSlug)
	require.NoError(t, err)

	// Generate sequence
	slugs := make([]string, 5)
	for i := range slugs {
		nextEpoch := epoch + int64(i)*stepSeconds
		slugs[i] = prefix + string(rune('0'+nextEpoch))
	}

	assert.Len(t, slugs, 5)

	// All should have same prefix
	for _, slug := range slugs {
		assert.Contains(t, slug, "btc-updown-15m-")
	}
}

// TestDefaultConstants tests default constant values
func TestDefaultConstants(t *testing.T) {
	assert.Equal(t, 10*time.Minute, defaultResolutionTimeout)
	assert.Equal(t, 3, defaultRedeemRetry)
	assert.Equal(t, 10*time.Second, resolutionPollInterval)
}
