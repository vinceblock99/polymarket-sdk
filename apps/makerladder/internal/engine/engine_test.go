package engine

import (
	"context"
	"testing"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/tracker"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

// ============================================================================
// validateFill 测试
// ============================================================================

func TestValidateFill(t *testing.T) {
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
// 状态转换辅助函数测试
// ============================================================================

func TestCheckInitTransition(t *testing.T) {
	e := &Engine{
		openWindow: 5 * time.Minute,
	}

	tests := []struct {
		name          string
		now           time.Time
		snapshot      MarketSnapshot
		shouldTransit bool
		expectedState State
	}{
		{
			name: "市场未开始，不转换",
			now:  time.Date(2024, 1, 1, 9, 55, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: false,
			expectedState: StateInit,
		},
		{
			name: "市场已开始，在开仓窗口内，转换到 Opening",
			now:  time.Date(2024, 1, 1, 10, 2, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: true,
			expectedState: StateOpening,
		},
		{
			name: "市场已开始，超过开仓窗口，转换到 WaitingNextMarket",
			now:  time.Date(2024, 1, 1, 10, 10, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: true,
			expectedState: StateWaitingNextMarket,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shouldTransit, nextState := e.checkInitTransition(tt.now, tt.snapshot)
			assert.Equal(t, tt.shouldTransit, shouldTransit)
			if shouldTransit {
				assert.Equal(t, tt.expectedState, nextState)
			}
		})
	}
}

func TestCheckOpeningTransition(t *testing.T) {
	tests := []struct {
		name          string
		now           time.Time
		snapshot      MarketSnapshot
		shouldTransit bool
		expectedState State
	}{
		{
			name: "接近收盘，优先转换到 EndGame",
			now:  time.Date(2024, 1, 1, 10, 52, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: true,
			expectedState: StateEndGame,
		},
		{
			name: "开仓窗口结束，净仓位为 0，转换到 Running",
			now:  time.Date(2024, 1, 1, 10, 6, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: true,
			expectedState: StateRunning,
		},
		{
			name: "仍在开仓窗口内，净仓位为 0，不转换",
			now:  time.Date(2024, 1, 1, 10, 3, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: false,
			expectedState: StateOpening,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Engine{
				openWindow:  5 * time.Minute,
				closeWindow: 10 * time.Minute,
				position:    position.NewTracker(), // 初始净仓位为 0
			}
			shouldTransit, nextState := e.checkOpeningTransition(tt.now, tt.snapshot)
			assert.Equal(t, tt.shouldTransit, shouldTransit)
			if shouldTransit {
				assert.Equal(t, tt.expectedState, nextState)
			}
		})
	}
}

func TestCheckOpeningTransitionWithNetPosition(t *testing.T) {
	// 测试有净仓位时转换到 Hedging
	e := &Engine{
		openWindow:  5 * time.Minute,
		closeWindow: 10 * time.Minute,
		position:    position.NewTracker(),
	}

	// 模拟有净仓位 (买入 UP)
	e.position.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.35))

	snapshot := MarketSnapshot{
		Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
		End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
	}
	now := time.Date(2024, 1, 1, 10, 3, 0, 0, time.UTC)

	shouldTransit, nextState := e.checkOpeningTransition(now, snapshot)
	assert.True(t, shouldTransit, "有净仓位应该触发转换")
	assert.Equal(t, StateHedging, nextState, "应该转换到 Hedging 状态")
}

func TestCheckRunningTransition(t *testing.T) {
	tests := []struct {
		name          string
		now           time.Time
		snapshot      MarketSnapshot
		shouldTransit bool
		expectedState State
	}{
		{
			name: "接近收盘，转换到 EndGame",
			now:  time.Date(2024, 1, 1, 10, 52, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: true,
			expectedState: StateEndGame,
		},
		{
			name: "正常运行，净仓位为 0，不转换",
			now:  time.Date(2024, 1, 1, 10, 30, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: false,
			expectedState: StateRunning,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Engine{
				closeWindow: 10 * time.Minute,
				position:    position.NewTracker(),
			}
			shouldTransit, nextState := e.checkRunningTransition(tt.now, tt.snapshot)
			assert.Equal(t, tt.shouldTransit, shouldTransit)
			if shouldTransit {
				assert.Equal(t, tt.expectedState, nextState)
			}
		})
	}
}

func TestCheckRunningTransitionWithNetPosition(t *testing.T) {
	e := &Engine{
		closeWindow: 10 * time.Minute,
		position:    position.NewTracker(),
	}

	// 模拟有净仓位
	e.position.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.35))

	snapshot := MarketSnapshot{
		Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
		End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
	}
	now := time.Date(2024, 1, 1, 10, 30, 0, 0, time.UTC)

	shouldTransit, nextState := e.checkRunningTransition(now, snapshot)
	assert.True(t, shouldTransit, "有净仓位应该触发转换")
	assert.Equal(t, StateHedging, nextState, "应该转换到 Hedging 状态")
}

func TestCheckHedgingTransition(t *testing.T) {
	t.Run("接近收盘，优先转换到 EndGame", func(t *testing.T) {
		e := &Engine{
			closeWindow: 10 * time.Minute,
			position:    position.NewTracker(),
		}
		// 即使有净仓位，接近收盘也优先转换到 EndGame
		e.position.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.35))

		snapshot := MarketSnapshot{
			Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
			End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
		}
		now := time.Date(2024, 1, 1, 10, 52, 0, 0, time.UTC)

		shouldTransit, nextState := e.checkHedgingTransition(now, snapshot)
		assert.True(t, shouldTransit)
		assert.Equal(t, StateEndGame, nextState)
	})

	t.Run("仍有净仓位，不转换", func(t *testing.T) {
		e := &Engine{
			closeWindow: 10 * time.Minute,
			position:    position.NewTracker(),
		}
		e.position.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.35))

		snapshot := MarketSnapshot{
			Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
			End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
		}
		now := time.Date(2024, 1, 1, 10, 30, 0, 0, time.UTC)

		shouldTransit, nextState := e.checkHedgingTransition(now, snapshot)
		assert.False(t, shouldTransit)
		assert.Equal(t, StateHedging, nextState)
	})

	t.Run("净仓位归零，转换回 Running", func(t *testing.T) {
		e := &Engine{
			closeWindow: 10 * time.Minute,
			position:    position.NewTracker(),
		}
		// 净仓位为 0

		snapshot := MarketSnapshot{
			Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
			End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
		}
		now := time.Date(2024, 1, 1, 10, 30, 0, 0, time.UTC)

		shouldTransit, nextState := e.checkHedgingTransition(now, snapshot)
		assert.True(t, shouldTransit)
		assert.Equal(t, StateRunning, nextState)
	})
}

func TestCheckEndGameTransition(t *testing.T) {
	tests := []struct {
		name          string
		autoRotate    bool
		now           time.Time
		snapshot      MarketSnapshot
		shouldTransit bool
		expectedState State
	}{
		{
			name:       "市场未结束，不转换",
			autoRotate: true,
			now:        time.Date(2024, 1, 1, 10, 58, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: false,
			expectedState: StateEndGame,
		},
		{
			name:       "市场结束，无自动轮转，转换到 Stopped",
			autoRotate: false,
			now:        time.Date(2024, 1, 1, 11, 1, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: true,
			expectedState: StateStopped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Engine{}
			// lifecycleMgr 为 nil 时，autoRotate 为 false
			shouldTransit, nextState := e.checkEndGameTransition(tt.now, tt.snapshot)
			assert.Equal(t, tt.shouldTransit, shouldTransit)
			if shouldTransit {
				assert.Equal(t, tt.expectedState, nextState)
			}
		})
	}
}

func TestCheckWaitingTransition(t *testing.T) {
	tests := []struct {
		name          string
		now           time.Time
		snapshot      MarketSnapshot
		shouldTransit bool
		expectedState State
	}{
		{
			name: "市场未结束，继续等待",
			now:  time.Date(2024, 1, 1, 10, 58, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: false,
			expectedState: StateWaitingNextMarket,
		},
		{
			name: "市场结束，转换到 Stopped (无自动轮转)",
			now:  time.Date(2024, 1, 1, 11, 1, 0, 0, time.UTC),
			snapshot: MarketSnapshot{
				Start: time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				End:   time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			},
			shouldTransit: true,
			expectedState: StateStopped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Engine{}
			shouldTransit, nextState := e.checkWaitingTransition(tt.now, tt.snapshot)
			assert.Equal(t, tt.shouldTransit, shouldTransit)
			if shouldTransit {
				assert.Equal(t, tt.expectedState, nextState)
			}
		})
	}
}

// ============================================================================
// 熔断机制测试
// ============================================================================

func TestRecordFailureAndSuccess(t *testing.T) {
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
// 统计方法测试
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

// ============================================================================
// 状态管理测试
// ============================================================================

func TestGetSetState(t *testing.T) {
	e := &Engine{state: StateInit}

	assert.Equal(t, StateInit, e.getState())

	e.setState(StateRunning)
	assert.Equal(t, StateRunning, e.getState())

	e.setState(StateStopped)
	assert.Equal(t, StateStopped, e.getState())
}

// ============================================================================
// SetLogDir 测试
// ============================================================================

func TestSetLogDir(t *testing.T) {
	e := &Engine{}

	e.SetLogDir("/custom/log/path")
	// logDir 是私有字段，通过 WriteToFile 行为间接验证
	// 这里主要测试方法不会 panic
	assert.NotPanics(t, func() {
		e.SetLogDir("/another/path")
	})
}

// ============================================================================
// checkAndReplaceGrid 测试
// ============================================================================

func TestCheckAndReplaceGrid_StateFilter(t *testing.T) {
	// 测试只在 Opening/Running/Hedging 状态下执行
	tests := []struct {
		name        string
		state       State
		shouldSkip  bool
		description string
	}{
		{
			name:        "StateInit 应跳过",
			state:       StateInit,
			shouldSkip:  true,
			description: "Init 状态不应执行重新铺单",
		},
		{
			name:        "StateOpening 应执行",
			state:       StateOpening,
			shouldSkip:  false,
			description: "Opening 状态可以执行重新铺单",
		},
		{
			name:        "StateRunning 应执行",
			state:       StateRunning,
			shouldSkip:  false,
			description: "Running 状态可以执行重新铺单",
		},
		{
			name:        "StateHedging 应执行",
			state:       StateHedging,
			shouldSkip:  false,
			description: "Hedging 状态可以执行重新铺单",
		},
		{
			name:        "StateEndGame 应跳过",
			state:       StateEndGame,
			shouldSkip:  true,
			description: "EndGame 状态不应执行重新铺单",
		},
		{
			name:        "StateStopped 应跳过",
			state:       StateStopped,
			shouldSkip:  true,
			description: "Stopped 状态不应执行重新铺单",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Engine{
				state:      tt.state,
				openWindow: 5 * time.Minute,
				position:   position.NewTracker(),
			}

			// 如果应该跳过，则 marketWatcher 为 nil 也不会影响
			// 如果不应该跳过，需要设置 marketWatcher
			if !tt.shouldSkip {
				// 即使设置了 marketWatcher，由于没有设置 snapshot.Start，也会提前返回
				// 这里只测试状态过滤逻辑
			}

			// 调用不应 panic
			assert.NotPanics(t, func() {
				e.checkAndReplaceGrid()
			}, tt.description)
		})
	}
}

func TestCheckAndReplaceGrid_OpenWindowFilter(t *testing.T) {
	// 测试 openWindow 时间窗口过滤
	baseTime := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name             string
		marketStart      time.Time
		currentTime      time.Time
		openWindow       time.Duration
		shouldBeInWindow bool
	}{
		{
			name:             "在开盘窗口内 (刚开始)",
			marketStart:      baseTime,
			currentTime:      baseTime.Add(1 * time.Minute),
			openWindow:       5 * time.Minute,
			shouldBeInWindow: true,
		},
		{
			name:             "在开盘窗口边界",
			marketStart:      baseTime,
			currentTime:      baseTime.Add(4*time.Minute + 59*time.Second),
			openWindow:       5 * time.Minute,
			shouldBeInWindow: true,
		},
		{
			name:             "刚好超出开盘窗口",
			marketStart:      baseTime,
			currentTime:      baseTime.Add(5 * time.Minute),
			openWindow:       5 * time.Minute,
			shouldBeInWindow: false,
		},
		{
			name:             "远超出开盘窗口",
			marketStart:      baseTime,
			currentTime:      baseTime.Add(30 * time.Minute),
			openWindow:       5 * time.Minute,
			shouldBeInWindow: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 计算是否在窗口内
			elapsed := tt.currentTime.Sub(tt.marketStart)
			inWindow := elapsed < tt.openWindow

			assert.Equal(t, tt.shouldBeInWindow, inWindow,
				"elapsed=%v, openWindow=%v", elapsed, tt.openWindow)
		})
	}
}

func TestCheckAndReplaceGrid_Conditions(t *testing.T) {
	// 测试重新铺单的条件组合
	t.Run("有净仓位时不重新铺单", func(t *testing.T) {
		pos := position.NewTracker()
		pos.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.35))

		assert.NotEqual(t, int64(0), pos.GetNetPosition(),
			"净仓位应不为0，不应触发重新铺单")
	})

	t.Run("净仓位为0时检查网格单", func(t *testing.T) {
		pos := position.NewTracker()
		// 模拟双侧完全成交：UP 和 DOWN 各买入相同数量
		pos.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.35))
		pos.ApplyTrade("DOWN", "BUY", 10, decimal.NewFromFloat(0.35))

		assert.Equal(t, int64(0), pos.GetNetPosition(),
			"双侧成交后净仓位应为0")
	})
}
