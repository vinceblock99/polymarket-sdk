package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/tracker"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

// ============================================================================
// 测试辅助函数
// ============================================================================

// parseTradeNumbers 解析交易数量和价格字符串
// 用于测试数据处理逻辑
func parseTradeNumbers(sizeStr, priceStr string) (int64, decimal.Decimal, bool) {
	sizeDec, err := decimal.NewFromString(sizeStr)
	if err != nil {
		return 0, decimal.Zero, false
	}
	priceDec, err := decimal.NewFromString(priceStr)
	if err != nil {
		return 0, decimal.Zero, false
	}
	sizeInt := sizeDec.IntPart()
	if sizeInt <= 0 {
		return 0, decimal.Zero, false
	}
	return sizeInt, priceDec, true
}

// normalizeOutcome 标准化 outcome 字符串
// 用于测试数据处理逻辑
func normalizeOutcome(outcome string) string {
	switch strings.ToLower(strings.TrimSpace(outcome)) {
	case "up", "yes":
		return "UP"
	case "down", "no":
		return "DOWN"
	default:
		return ""
	}
}

// ============================================================================
// parseTradeNumbers 测试
// ============================================================================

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

// ============================================================================
// normalizeOutcome 测试
// ============================================================================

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

// ============================================================================
// validateFill 测试
// ============================================================================

func TestValidateFill(t *testing.T) {
	// 创建最小化的 Engine 用于测试
	e := &Engine{}

	tests := []struct {
		name    string
		outcome string
		side    string
		size    int64
		price   decimal.Decimal
		want    bool
	}{
		{
			name:    "有效的 UP BUY",
			outcome: "UP",
			side:    "BUY",
			size:    10,
			price:   decimal.NewFromFloat(0.35),
			want:    true,
		},
		{
			name:    "有效的 DOWN SELL",
			outcome: "DOWN",
			side:    "SELL",
			size:    5,
			price:   decimal.NewFromFloat(0.60),
			want:    true,
		},
		{
			name:    "无效 outcome",
			outcome: "INVALID",
			side:    "BUY",
			size:    10,
			price:   decimal.NewFromFloat(0.35),
			want:    false,
		},
		{
			name:    "空 outcome",
			outcome: "",
			side:    "BUY",
			size:    10,
			price:   decimal.NewFromFloat(0.35),
			want:    false,
		},
		{
			name:    "无效 side",
			outcome: "UP",
			side:    "HOLD",
			size:    10,
			price:   decimal.NewFromFloat(0.35),
			want:    false,
		},
		{
			name:    "零 size",
			outcome: "UP",
			side:    "BUY",
			size:    0,
			price:   decimal.NewFromFloat(0.35),
			want:    false,
		},
		{
			name:    "负 size",
			outcome: "UP",
			side:    "BUY",
			size:    -10,
			price:   decimal.NewFromFloat(0.35),
			want:    false,
		},
		{
			name:    "零 price",
			outcome: "UP",
			side:    "BUY",
			size:    10,
			price:   decimal.Zero,
			want:    false,
		},
		{
			name:    "负 price",
			outcome: "UP",
			side:    "BUY",
			size:    10,
			price:   decimal.NewFromFloat(-0.35),
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fill := tracker.Fill{
				Outcome: tt.outcome,
				Side:    tt.side,
				Size:    tt.size,
				Price:   tt.price,
			}
			got := e.validateFill(fill)
			assert.Equal(t, tt.want, got)
		})
	}
}

// ============================================================================
// Engine 状态机测试
// ============================================================================

func TestEngineStateTransitionBasic(t *testing.T) {
	// 测试基本的状态转换逻辑
	tests := []struct {
		name        string
		from        State
		to          State
		shouldAllow bool
	}{
		// Init 状态可以转换到的状态
		{"Init -> Opening", StateInit, StateOpening, true},
		{"Init -> WaitingNextMarket", StateInit, StateWaitingNextMarket, true},
		{"Init -> Stopped", StateInit, StateStopped, true},
		{"Init -> Running", StateInit, StateRunning, false},
		{"Init -> Hedging", StateInit, StateHedging, false},

		// Opening 状态可以转换到的状态
		{"Opening -> Running", StateOpening, StateRunning, true},
		{"Opening -> Hedging", StateOpening, StateHedging, true},
		{"Opening -> EndGame", StateOpening, StateEndGame, true},
		{"Opening -> Stopped", StateOpening, StateStopped, true},

		// Running 状态可以转换到的状态
		{"Running -> Hedging", StateRunning, StateHedging, true},
		{"Running -> EndGame", StateRunning, StateEndGame, true},
		{"Running -> Stopped", StateRunning, StateStopped, true},
		{"Running -> Opening", StateRunning, StateOpening, false},

		// Hedging 状态可以转换到的状态
		{"Hedging -> Running", StateHedging, StateRunning, true},
		{"Hedging -> EndGame", StateHedging, StateEndGame, true},
		{"Hedging -> Stopped", StateHedging, StateStopped, true},
		{"Hedging -> Opening", StateHedging, StateOpening, false},

		// EndGame 状态可以转换到的状态
		{"EndGame -> MarketSwitch", StateEndGame, StateMarketSwitch, true},
		{"EndGame -> Stopped", StateEndGame, StateStopped, true},
		{"EndGame -> Running", StateEndGame, StateRunning, false},

		// MarketSwitch 状态可以转换到的状态
		{"MarketSwitch -> Init", StateMarketSwitch, StateInit, true},
		{"MarketSwitch -> Stopped", StateMarketSwitch, StateStopped, true},

		// WaitingNextMarket 状态可以转换到的状态
		{"WaitingNextMarket -> MarketSwitch", StateWaitingNextMarket, StateMarketSwitch, true},
		{"WaitingNextMarket -> Stopped", StateWaitingNextMarket, StateStopped, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.from.CanTransitionTo(tt.to)
			assert.Equal(t, tt.shouldAllow, got, "from=%s to=%s", tt.from, tt.to)
		})
	}
}

// TestEngineStateFlow 测试完整的状态流转
func TestEngineStateFlow(t *testing.T) {
	t.Log("正常流程: Init → Opening → Running → Hedging → Running → EndGame → MarketSwitch → Init")

	// 模拟状态转换
	states := []State{StateInit, StateOpening, StateRunning, StateHedging, StateRunning, StateEndGame, StateMarketSwitch, StateInit}

	for i := 0; i < len(states)-1; i++ {
		from := states[i]
		to := states[i+1]
		assert.True(t, from.CanTransitionTo(to), "Step %d: %s -> %s should be allowed", i+1, from, to)
		t.Logf("Step %d: %s → %s ✓", i+1, from, to)
	}
}

// TestEngineLatestartScenario 测试晚启动场景
func TestEngineLatestartScenario(t *testing.T) {
	t.Log("晚启动场景: Init → WaitingNextMarket → MarketSwitch → Init → Opening")

	states := []State{StateInit, StateWaitingNextMarket, StateMarketSwitch, StateInit, StateOpening}

	for i := 0; i < len(states)-1; i++ {
		from := states[i]
		to := states[i+1]
		assert.True(t, from.CanTransitionTo(to), "Step %d: %s -> %s should be allowed", i+1, from, to)
		t.Logf("Step %d: %s → %s ✓", i+1, from, to)
	}
}

// ============================================================================
// recordFailure / recordSuccess 测试
// ============================================================================

func TestRecordFailureAndSuccess(t *testing.T) {
	// 测试失败记录和熔断机制
	t.Run("连续失败触发熔断", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		e := &Engine{
			ctx:    ctx,
			cancel: cancel,
		}

		// 记录 2 次失败，不触发熔断
		e.recordFailure("test", nil)
		assert.Equal(t, 1, e.failures)
		assert.False(t, e.paused)

		e.recordFailure("test", nil)
		assert.Equal(t, 2, e.failures)
		assert.False(t, e.paused)

		// 第 3 次失败触发熔断
		e.recordFailure("test", nil)
		assert.Equal(t, 3, e.failures)
		assert.True(t, e.paused, "应该触发熔断")
	})

	t.Run("成功后重置失败计数", func(t *testing.T) {
		e := &Engine{failures: 2}

		e.recordSuccess()
		assert.Equal(t, 0, e.failures, "成功后应该重置失败计数")
	})
}

// ============================================================================
// Stats 测试
// ============================================================================

func TestEngineStats(t *testing.T) {
	e := &Engine{}

	// 测试订单统计
	e.addOrdersPlaced(5)
	assert.Equal(t, 5, e.stats.OrdersPlaced)

	e.addOrdersPlaced(3)
	assert.Equal(t, 8, e.stats.OrdersPlaced)

	// 测试对冲订单统计
	e.addHedgeOrdersPlaced(2)
	assert.Equal(t, 2, e.stats.HedgeOrdersPlaced)

	// 测试成交统计
	e.addTradesProcessed(10)
	assert.Equal(t, 10, e.stats.TradesProcessed)

	// 测试边界情况：负数和零
	e.addOrdersPlaced(0)
	assert.Equal(t, 8, e.stats.OrdersPlaced, "0 不应该增加计数")

	e.addOrdersPlaced(-1)
	assert.Equal(t, 8, e.stats.OrdersPlaced, "负数不应该增加计数")
}
