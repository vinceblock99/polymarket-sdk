package lifecycle

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/slug"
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
		SlugPrefix:  "btc-updown-15m-",
		StepSeconds: 900,
	}
	pos := position.NewTracker()

	manager := NewManager(cfg, marketCfg, nil, pos)

	require.NotNil(t, manager)
	assert.Equal(t, "", manager.currentSlug) // 初始状态为空，需调用 FindCurrentMarket 填充
	assert.Nil(t, manager.currentMarket)
	assert.Nil(t, manager.nextMarket)
	assert.NotNil(t, manager.position)
}

// TestNewManager_NilConfig tests manager with nil lifecycle config
func TestNewManager_NilConfig(t *testing.T) {
	marketCfg := &config.MarketConfig{SlugPrefix: "test-slug"}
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
			marketCfg := &config.MarketConfig{SlugPrefix: "test"}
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
	marketCfg := &config.MarketConfig{SlugPrefix: "test"}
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
	marketCfg := &config.MarketConfig{SlugPrefix: "btc-updown-15m-"}
	manager := NewManager(nil, marketCfg, nil, position.NewTracker())

	// 初始状态 currentSlug 为空
	assert.Equal(t, "", manager.GetCurrentSlug())

	// Update slug
	manager.mu.Lock()
	manager.currentSlug = "btc-updown-15m-1768748400"
	manager.mu.Unlock()

	assert.Equal(t, "btc-updown-15m-1768748400", manager.GetCurrentSlug())
}

// TestManager_GetNextMarket tests getting next market
func TestManager_GetNextMarket(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{SlugPrefix: "test"}, nil, position.NewTracker())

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
	marketCfg := &config.MarketConfig{SlugPrefix: "test"}
	manager := NewManager(cfg, marketCfg, nil, position.NewTracker())

	_, err := manager.SwitchToNextMarket()

	assert.Error(t, err)
	assert.Contains(t, err.Error(), "next market not prepared")
}

// TestManager_SwitchToNextMarket_Success tests successful market switch
func TestManager_SwitchToNextMarket_Success(t *testing.T) {
	pos := position.NewTracker()
	pos.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.30))

	manager := NewManager(nil, &config.MarketConfig{SlugPrefix: "test"}, nil, pos)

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

	// Verify position is reset
	assert.True(t, pos.UpSize().IsZero())
}

// TestManager_SwitchToNextMarket_NoPreviousMarket tests switch without previous market
func TestManager_SwitchToNextMarket_NoPreviousMarket(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{SlugPrefix: "test"}, nil, position.NewTracker())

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

	// Verify current market is now next market
	assert.Equal(t, "next-market", manager.GetCurrentMarket().ID)
}

// ============================================================================
// HandleMarketEnd 测试
// ============================================================================

// TestManager_HandleMarketEnd_NilCallbacks tests nil callback handling
func TestManager_HandleMarketEnd_NilCallbacks(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{SlugPrefix: "test"}, nil, position.NewTracker())

	err := manager.HandleMarketEnd(context.Background(), nil, nil)

	assert.NoError(t, err)
}

// TestManager_HandleMarketEnd_WithCallbacks tests with actual callbacks
func TestManager_HandleMarketEnd_WithCallbacks(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{SlugPrefix: "test"}, nil, position.NewTracker())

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
	manager := NewManager(nil, &config.MarketConfig{SlugPrefix: "test"}, nil, position.NewTracker())

	cancelOrders := func(ctx context.Context) (*trading.CancelResponse, error) {
		return nil, fmt.Errorf("cancel failed")
	}

	// Should not return error, just log warning
	err := manager.HandleMarketEnd(context.Background(), cancelOrders, nil)

	assert.NoError(t, err)
}

// ============================================================================
// slug.ParseSlugEpoch 测试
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
			epoch, prefix, err := slug.ParseSlugEpoch(tt.slug)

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

	epoch, prefix, err := slug.ParseSlugEpoch(currentSlug)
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
	marketCfg := &config.MarketConfig{SlugPrefix: "test"}
	manager := NewManager(cfg, marketCfg, nil, position.NewTracker())

	var wg sync.WaitGroup
	wg.Add(3)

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

	// Concurrent writers
	go func() {
		defer wg.Done()
		for i := range 100 {
			manager.mu.Lock()
			manager.currentSlug = fmt.Sprintf("updated-slug-%d", i)
			manager.mu.Unlock()
		}
	}()

	wg.Wait()

	// Should not panic
	assert.NotNil(t, manager)
}

// TestManager_ConcurrentSwitchAndRead tests concurrent switch and read
func TestManager_ConcurrentSwitchAndRead(t *testing.T) {
	manager := NewManager(nil, &config.MarketConfig{SlugPrefix: "test"}, nil, position.NewTracker())

	var wg sync.WaitGroup
	wg.Add(2)

	// Reader
	go func() {
		defer wg.Done()
		for range 100 {
			_ = manager.GetCurrentMarket()
			_ = manager.GetNextMarket()
			_ = manager.IsAutoRotateEnabled()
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
// Slug 计算函数测试
// ============================================================================

func TestCalculateSlugForTime(t *testing.T) {
	tests := []struct {
		name        string
		prefix      string
		unixTime    int64
		stepSeconds int64
		wantSlug    string
	}{
		{
			name:        "整点时间",
			prefix:      "btc-updown-15m-",
			unixTime:    1705491000, // 已对齐到 900 秒边界
			stepSeconds: 900,
			wantSlug:    "btc-updown-15m-1705491000",
		},
		{
			name:        "非整点时间（向下取整）",
			prefix:      "btc-updown-15m-",
			unixTime:    1705490625, // 2024-01-17 10:03:45
			stepSeconds: 900,
			wantSlug:    "btc-updown-15m-1705490100", // 向下取整
		},
		{
			name:        "接近下一个周期",
			prefix:      "btc-updown-15m-",
			unixTime:    1705491899, // 接近下一个周期
			stepSeconds: 900,
			wantSlug:    "btc-updown-15m-1705491000", // 仍在当前周期
		},
		{
			name:        "刚好下一个周期",
			prefix:      "btc-updown-15m-",
			unixTime:    1705491900, // 刚好到下一个周期
			stepSeconds: 900,
			wantSlug:    "btc-updown-15m-1705491900",
		},
		{
			name:        "自定义前缀",
			prefix:      "eth-price-5m-",
			unixTime:    1705490400,
			stepSeconds: 300, // 5分钟
			wantSlug:    "eth-price-5m-1705490400",
		},
		{
			name:        "默认 stepSeconds",
			prefix:      "btc-updown-15m-",
			unixTime:    1705491000,
			stepSeconds: 0, // 使用默认值 900
			wantSlug:    "btc-updown-15m-1705491000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := slug.CalculateSlugForTime(tt.prefix, tt.unixTime, tt.stepSeconds)
			assert.Equal(t, tt.wantSlug, got)
		})
	}
}

func TestCalculateCurrentSlug(t *testing.T) {
	prefix := "btc-updown-15m-"
	stepSeconds := int64(900)

	result := slug.CalculateCurrentSlug(prefix, stepSeconds)

	// 验证格式正确
	assert.Contains(t, result, prefix)

	// 验证时间戳可解析
	_, extractedPrefix, err := slug.ParseSlugEpoch(result)
	assert.NoError(t, err)
	assert.Equal(t, prefix, extractedPrefix)
}

func TestCalculateNextSlug(t *testing.T) {
	tests := []struct {
		name        string
		currentSlug string
		stepSeconds int64
		wantSlug    string
		wantErr     bool
	}{
		{
			name:        "正常情况",
			currentSlug: "btc-updown-15m-1705490400",
			stepSeconds: 900,
			wantSlug:    "btc-updown-15m-1705491300",
			wantErr:     false,
		},
		{
			name:        "使用默认 stepSeconds",
			currentSlug: "btc-updown-15m-1705490400",
			stepSeconds: 0,
			wantSlug:    "btc-updown-15m-1705491300",
			wantErr:     false,
		},
		{
			name:        "自定义前缀和间隔",
			currentSlug: "eth-price-5m-1705490400",
			stepSeconds: 300,
			wantSlug:    "eth-price-5m-1705490700",
			wantErr:     false,
		},
		{
			name:        "无效 slug 格式",
			currentSlug: "invalid-slug",
			stepSeconds: 900,
			wantSlug:    "",
			wantErr:     true,
		},
		{
			name:        "空 slug",
			currentSlug: "",
			stepSeconds: 900,
			wantSlug:    "",
			wantErr:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := slug.CalculateNextSlug(tt.currentSlug, tt.stepSeconds)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, tt.wantSlug, got)
			}
		})
	}
}
