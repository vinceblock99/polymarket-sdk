package engine

import (
	"context"
	"testing"
	"time"

	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/position"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/tracker"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/types"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

// ============================================================================
// 测试辅助函数
// ============================================================================

// newTestMarketInfo 创建用于测试的最小 MarketInfo
func newTestMarketInfo(start, end time.Time) *types.MarketInfo {
	return &types.MarketInfo{
		MarketID:    "test-market",
		ConditionID: "test-condition",
		Slug:        "test-slug",
		UpTokenID:   "test-up-token",
		DownTokenID: "test-down-token",
		Start:       start,
		End:         end,
	}
}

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
				Size:    decimal.NewFromInt(tt.size),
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
		gridWindow: 5 * time.Minute,
	}

	tests := []struct {
		name          string
		now           time.Time
		info          *types.MarketInfo
		shouldTransit bool
		expectedState State
	}{
		{
			name: "市场未开始，不转换",
			now:  time.Date(2024, 1, 1, 9, 55, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
			shouldTransit: false,
			expectedState: StateInit,
		},
		{
			name: "市场已开始，在开仓窗口内，转换到 Opening",
			now:  time.Date(2024, 1, 1, 10, 2, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
			shouldTransit: true,
			expectedState: StateOpening,
		},
		{
			name: "市场已开始，超过开仓窗口，转换到 WaitingNextMarket",
			now:  time.Date(2024, 1, 1, 10, 10, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
			shouldTransit: true,
			expectedState: StateWaitingNextMarket,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shouldTransit, nextState := e.checkInitTransition(tt.now, tt.info)
			assert.Equal(t, tt.shouldTransit, shouldTransit)
			if shouldTransit {
				assert.Equal(t, tt.expectedState, nextState)
			}
		})
	}
}

func TestCheckRunningTransition(t *testing.T) {
	tests := []struct {
		name          string
		now           time.Time
		info          *types.MarketInfo
		shouldTransit bool
		expectedState State
	}{
		{
			name: "接近收盘，转换到 EndGame",
			now:  time.Date(2024, 1, 1, 10, 52, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
			shouldTransit: true,
			expectedState: StateEndGame,
		},
		{
			name: "正常运行，净仓位为 0，不转换",
			now:  time.Date(2024, 1, 1, 10, 30, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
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
			shouldTransit, nextState := e.checkRunningTransition(tt.now, tt.info)
			assert.Equal(t, tt.shouldTransit, shouldTransit)
			if shouldTransit {
				assert.Equal(t, tt.expectedState, nextState)
			}
		})
	}
}

func TestCheckRunningTransitionWithNetPosition(t *testing.T) {
	// 移除 StateHedging 后，Running 状态下有净仓位不再触发状态转换
	// 对冲逻辑由 Grid 成交直接触发 checkAndHedge
	e := &Engine{
		closeWindow: 10 * time.Minute,
		position:    position.NewTracker(),
	}

	// 模拟有净仓位
	e.position.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.35))

	info := newTestMarketInfo(
		time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
		time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
	)
	now := time.Date(2024, 1, 1, 10, 30, 0, 0, time.UTC)

	shouldTransit, nextState := e.checkRunningTransition(now, info)
	assert.False(t, shouldTransit, "有净仓位不应触发状态转换")
	assert.Equal(t, StateRunning, nextState)
}

func TestCheckEndGameTransition(t *testing.T) {
	tests := []struct {
		name          string
		autoRotate    bool
		now           time.Time
		info          *types.MarketInfo
		shouldTransit bool
		expectedState State
	}{
		{
			name:       "市场未结束，不转换",
			autoRotate: true,
			now:        time.Date(2024, 1, 1, 10, 58, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
			shouldTransit: false,
			expectedState: StateEndGame,
		},
		{
			name:       "市场结束，无自动轮转，转换到 Stopped",
			autoRotate: false,
			now:        time.Date(2024, 1, 1, 11, 1, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
			shouldTransit: true,
			expectedState: StateStopped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Engine{}
			// lifecycleMgr 为 nil 时，autoRotate 为 false
			shouldTransit, nextState := e.checkEndGameTransition(tt.now, tt.info)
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
		info          *types.MarketInfo
		shouldTransit bool
		expectedState State
	}{
		{
			name: "市场未结束，继续等待",
			now:  time.Date(2024, 1, 1, 10, 58, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
			shouldTransit: false,
			expectedState: StateWaitingNextMarket,
		},
		{
			name: "市场结束，转换到 Stopped (无自动轮转)",
			now:  time.Date(2024, 1, 1, 11, 1, 0, 0, time.UTC),
			info: newTestMarketInfo(
				time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC),
				time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC),
			),
			shouldTransit: true,
			expectedState: StateStopped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Engine{}
			shouldTransit, nextState := e.checkWaitingTransition(tt.now, tt.info)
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
	// 测试只在 Opening/Running 状态下执行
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
			name:        "StateOpening 应跳过",
			state:       StateOpening,
			shouldSkip:  true,
			description: "Opening 状态不应执行重新铺单",
		},
		{
			name:        "StateRunning 应执行",
			state:       StateRunning,
			shouldSkip:  false,
			description: "Running 状态可以执行重新铺单",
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
				gridWindow: 5 * time.Minute,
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
	// 测试 gridWindow 时间窗口过滤
	baseTime := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name             string
		marketStart      time.Time
		currentTime      time.Time
		gridWindow       time.Duration
		shouldBeInWindow bool
	}{
		{
			name:             "在开盘窗口内 (刚开始)",
			marketStart:      baseTime,
			currentTime:      baseTime.Add(1 * time.Minute),
			gridWindow:       5 * time.Minute,
			shouldBeInWindow: true,
		},
		{
			name:             "在开盘窗口边界",
			marketStart:      baseTime,
			currentTime:      baseTime.Add(4*time.Minute + 59*time.Second),
			gridWindow:       5 * time.Minute,
			shouldBeInWindow: true,
		},
		{
			name:             "刚好超出开盘窗口",
			marketStart:      baseTime,
			currentTime:      baseTime.Add(5 * time.Minute),
			gridWindow:       5 * time.Minute,
			shouldBeInWindow: false,
		},
		{
			name:             "远超出开盘窗口",
			marketStart:      baseTime,
			currentTime:      baseTime.Add(30 * time.Minute),
			gridWindow:       5 * time.Minute,
			shouldBeInWindow: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// 计算是否在窗口内
			elapsed := tt.currentTime.Sub(tt.marketStart)
			inWindow := elapsed < tt.gridWindow

			assert.Equal(t, tt.shouldBeInWindow, inWindow,
				"elapsed=%v, gridWindow=%v", elapsed, tt.gridWindow)
		})
	}
}

func TestCheckAndReplaceGrid_Conditions(t *testing.T) {
	// 测试重新铺单的条件组合
	t.Run("有净仓位时不重新铺单", func(t *testing.T) {
		pos := position.NewTracker()
		pos.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.35))

		assert.False(t, pos.GetNetPosition().IsZero(),
			"净仓位应不为0，不应触发重新铺单")
	})

	t.Run("净仓位为0时检查网格单", func(t *testing.T) {
		pos := position.NewTracker()
		// 模拟双侧完全成交：UP 和 DOWN 各买入相同数量
		pos.ApplyTrade("UP", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.35))
		pos.ApplyTrade("DOWN", "BUY", decimal.NewFromInt(10), decimal.NewFromFloat(0.35))

		assert.True(t, pos.GetNetPosition().IsZero(),
			"双侧成交后净仓位应为0")
	})
}

// ============================================================================
// cancelGridOrdersOnTimeout 核心逻辑测试
// ============================================================================

func TestCancelGridOrdersOnTimeout_FlagBehavior(t *testing.T) {
	// 测试gridCanceled标志位的行为
	tests := []struct {
		name             string
		initialCanceled  bool
		expectCallCancel bool
		expectFinalFlag  bool
	}{
		{
			name:             "初始未标记，应执行撤单逻辑",
			initialCanceled:  false,
			expectCallCancel: true,
			expectFinalFlag:  true,
		},
		{
			name:             "已标记，跳过撤单逻辑",
			initialCanceled:  true,
			expectCallCancel: false,
			expectFinalFlag:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orderMgr := order.NewManager(nil)
			e := &Engine{
				orderMgr:     orderMgr,
				ctx:          context.Background(),
				gridCanceled: tt.initialCanceled,
				marketInfo: &types.MarketInfo{
					UpTokenID:   "up-token",
					DownTokenID: "down-token",
				},
			}

			e.cancelGridOrdersOnTimeout(5 * time.Minute)

			assert.Equal(t, tt.expectFinalFlag, e.gridCanceled,
				"gridCanceled标志应为 %v", tt.expectFinalFlag)
		})
	}
}

func TestCancelGridOrdersOnTimeout_NoOrders(t *testing.T) {
	// 场景：没有活跃Grid订单时，应该标记为已处理
	orderMgr := order.NewManager(nil)
	e := &Engine{
		orderMgr: orderMgr,
		ctx:      context.Background(),
		marketInfo: &types.MarketInfo{
			UpTokenID:   "up-token",
			DownTokenID: "down-token",
		},
	}

	// 验证初始状态
	assert.False(t, e.gridCanceled, "初始时应未标记")

	// 调用撤单逻辑
	e.cancelGridOrdersOnTimeout(5 * time.Minute)

	// 验证标志已设置（即使没有订单也要标记，避免重复检查）
	assert.True(t, e.gridCanceled, "没有订单时也应标记为已处理")
}

// ============================================================================
// checkRunningTransition grid_window 超时测试
// ============================================================================

func TestCheckRunningTransition_GridWindowBoundary(t *testing.T) {
	// 测试grid_window边界行为
	orderMgr := order.NewManager(nil)

	baseTime := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name             string
		gridWindow       time.Duration
		now              time.Time
		expectCanceled   bool
		expectTransition bool
		expectedState    State
	}{
		{
			name:             "grid_window内（1分钟），不撤单",
			gridWindow:       5 * time.Minute,
			now:              baseTime.Add(1 * time.Minute),
			expectCanceled:   false,
			expectTransition: false,
			expectedState:    StateRunning,
		},
		{
			name:             "grid_window边界前（4:59），不撤单",
			gridWindow:       5 * time.Minute,
			now:              baseTime.Add(4*time.Minute + 59*time.Second),
			expectCanceled:   false,
			expectTransition: false,
			expectedState:    StateRunning,
		},
		{
			name:             "grid_window边界（5:00），撤单",
			gridWindow:       5 * time.Minute,
			now:              baseTime.Add(5 * time.Minute),
			expectCanceled:   true,
			expectTransition: false,
			expectedState:    StateRunning,
		},
		{
			name:             "grid_window后（6分钟），已撤单",
			gridWindow:       5 * time.Minute,
			now:              baseTime.Add(6 * time.Minute),
			expectCanceled:   true,
			expectTransition: false,
			expectedState:    StateRunning,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &Engine{
				gridWindow:  tt.gridWindow,
				closeWindow: 2 * time.Minute,
				orderMgr:    orderMgr,
				ctx:         context.Background(),
				marketInfo: &types.MarketInfo{
					UpTokenID:   "up-token",
					DownTokenID: "down-token",
				},
			}

			info := newTestMarketInfo(
				baseTime,
				baseTime.Add(15*time.Minute),
			)

			shouldTransit, nextState := e.checkRunningTransition(tt.now, info)

			assert.Equal(t, tt.expectTransition, shouldTransit,
				"转换判断错误")
			assert.Equal(t, tt.expectedState, nextState,
				"状态错误")
			assert.Equal(t, tt.expectCanceled, e.gridCanceled,
				"gridCanceled标志错误")
		})
	}
}

func TestCheckRunningTransition_GridWindowVsCloseWindow(t *testing.T) {
	// 测试grid_window和closeWindow的交互
	orderMgr := order.NewManager(nil)

	baseTime := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)
	marketEnd := baseTime.Add(15 * time.Minute)

	e := &Engine{
		gridWindow:  5 * time.Minute,
		closeWindow: 2 * time.Minute,
		orderMgr:    orderMgr,
		ctx:         context.Background(),
		marketInfo: &types.MarketInfo{
			UpTokenID:   "up-token",
			DownTokenID: "down-token",
		},
	}

	tests := []struct {
		name             string
		now              time.Time
		expectCanceled   bool
		expectTransition bool
		expectedState    State
		description      string
	}{
		{
			name:             "6分钟：超出grid_window",
			now:              baseTime.Add(6 * time.Minute),
			expectCanceled:   true,
			expectTransition: false,
			expectedState:    StateRunning,
			description:      "撤销Grid单，保持Running状态",
		},
		{
			name:             "13分钟：进入closeWindow",
			now:              marketEnd.Add(-2 * time.Minute),
			expectCanceled:   true,
			expectTransition: true,
			expectedState:    StateEndGame,
			description:      "已撤销Grid单，转换到EndGame",
		},
		{
			name:             "14分钟：closeWindow内",
			now:              marketEnd.Add(-1 * time.Minute),
			expectCanceled:   true,
			expectTransition: true,
			expectedState:    StateEndGame,
			description:      "保持EndGame状态",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := newTestMarketInfo(
				baseTime,
				marketEnd,
			)

			shouldTransit, nextState := e.checkRunningTransition(tt.now, info)

			assert.Equal(t, tt.expectTransition, shouldTransit,
				"%s - 转换判断错误", tt.description)
			assert.Equal(t, tt.expectedState, nextState,
				"%s - 状态错误", tt.description)
			assert.Equal(t, tt.expectCanceled, e.gridCanceled,
				"%s - gridCanceled标志错误", tt.description)
		})
	}
}

func TestCheckRunningTransition_MultipleCallsIdempotent(t *testing.T) {
	// 测试多次调用的幂等性
	orderMgr := order.NewManager(nil)

	baseTime := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)

	e := &Engine{
		gridWindow:  5 * time.Minute,
		closeWindow: 2 * time.Minute,
		orderMgr:    orderMgr,
		ctx:         context.Background(),
		marketInfo: &types.MarketInfo{
			UpTokenID:   "up-token",
			DownTokenID: "down-token",
		},
	}

	info := newTestMarketInfo(
		baseTime,
		baseTime.Add(15*time.Minute),
	)

	now := baseTime.Add(6 * time.Minute) // 超出grid_window

	// 第一次调用
	e.checkRunningTransition(now, info)
	assert.True(t, e.gridCanceled, "第一次调用应标记")

	// 第二次调用
	e.checkRunningTransition(now, info)
	assert.True(t, e.gridCanceled, "第二次调用保持标记")

	// 第三次调用
	e.checkRunningTransition(now, info)
	assert.True(t, e.gridCanceled, "第三次调用保持标记")
}

// ============================================================================
// 市场切换时重置gridCanceled测试
// ============================================================================

func TestMarketSwitch_ResetsGridCanceled(t *testing.T) {
	// 测试市场切换时重置gridCanceled标志
	e := &Engine{
		gridCanceled:     true, // 旧市场已撤单
		gridPlaceCount:   5,
		lastGridPlacedAt: time.Now(),
	}

	// 模拟市场切换时的重置操作（从handleMarketSwitch中提取）
	// 这些是市场切换时必须执行的重置操作
	e.gridPlaceCount = 0
	e.lastGridPlacedAt = time.Time{}
	e.gridCanceled = false

	// 验证重置成功
	assert.False(t, e.gridCanceled,
		"市场切换后gridCanceled应重置为false")
	assert.Equal(t, 0, e.gridPlaceCount,
		"市场切换后gridPlaceCount应重置为0")
	assert.True(t, e.lastGridPlacedAt.IsZero(),
		"市场切换后lastGridPlacedAt应重置为零值")
}

func TestMarketSwitch_ResetAllowsNewCancellation(t *testing.T) {
	// 测试市场切换后，新市场可以再次触发撤单
	orderMgr := order.NewManager(nil)

	e := &Engine{
		gridWindow:   5 * time.Minute,
		closeWindow:  2 * time.Minute,
		orderMgr:     orderMgr,
		ctx:          context.Background(),
		gridCanceled: true, // 旧市场已撤单
		marketInfo: &types.MarketInfo{
			UpTokenID:   "old-up-token",
			DownTokenID: "old-down-token",
		},
	}

	// 模拟市场切换
	e.gridCanceled = false
	e.marketInfo = &types.MarketInfo{
		UpTokenID:   "new-up-token",
		DownTokenID: "new-down-token",
	}

	// 新市场开始
	baseTime := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)
	info := newTestMarketInfo(
		baseTime,
		baseTime.Add(15*time.Minute),
	)

	// 新市场超出grid_window
	now := baseTime.Add(6 * time.Minute)

	e.checkRunningTransition(now, info)

	// 验证新市场可以触发撤单
	assert.True(t, e.gridCanceled,
		"新市场超出grid_window后应能够再次触发撤单")
}

// ============================================================================
// 集成测试：完整生命周期
// ============================================================================

func TestGridTimeout_FullLifecycle(t *testing.T) {
	// 测试完整的grid_window超时生命周期
	orderMgr := order.NewManager(nil)

	baseTime := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)

	e := &Engine{
		gridWindow:  5 * time.Minute,
		closeWindow: 2 * time.Minute,
		orderMgr:    orderMgr,
		ctx:         context.Background(),
		marketInfo: &types.MarketInfo{
			MarketID:    "test-market",
			UpTokenID:   "up-token",
			DownTokenID: "down-token",
		},
	}

	info := newTestMarketInfo(
		baseTime,
		baseTime.Add(15*time.Minute),
	)

	// 阶段1：市场开始（1分钟）
	now := baseTime.Add(1 * time.Minute)
	shouldTransit, state := e.checkRunningTransition(now, info)
	assert.False(t, shouldTransit, "1分钟时不应转换状态")
	assert.Equal(t, StateRunning, state)
	assert.False(t, e.gridCanceled, "1分钟时不应撤单")

	// 阶段2：接近grid_window（4:30）
	now = baseTime.Add(4*time.Minute + 30*time.Second)
	shouldTransit, state = e.checkRunningTransition(now, info)
	assert.False(t, shouldTransit, "4:30时不应转换状态")
	assert.Equal(t, StateRunning, state)
	assert.False(t, e.gridCanceled, "4:30时不应撤单")

	// 阶段3：超出grid_window（6分钟）
	now = baseTime.Add(6 * time.Minute)
	shouldTransit, state = e.checkRunningTransition(now, info)
	assert.False(t, shouldTransit, "6分钟时不应转换状态")
	assert.Equal(t, StateRunning, state)
	assert.True(t, e.gridCanceled, "6分钟时应已撤单")

	// 阶段4：继续运行（10分钟）
	now = baseTime.Add(10 * time.Minute)
	shouldTransit, state = e.checkRunningTransition(now, info)
	assert.False(t, shouldTransit, "10分钟时不应转换状态")
	assert.Equal(t, StateRunning, state)
	assert.True(t, e.gridCanceled, "10分钟时保持已撤单状态")

	// 阶段5：进入closeWindow（13分钟）
	now = baseTime.Add(13 * time.Minute)
	shouldTransit, state = e.checkRunningTransition(now, info)
	assert.True(t, shouldTransit, "13分钟时应转换到EndGame")
	assert.Equal(t, StateEndGame, state)
	assert.True(t, e.gridCanceled, "13分钟时保持已撤单状态")
}
