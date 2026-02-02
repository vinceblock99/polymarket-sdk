package tracker

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ============================================================================
// Watcher 基础测试
// ============================================================================

func TestWatcher_CreateAndClose(t *testing.T) {
	config := DefaultWatcherConfig()
	watcher := NewWatcher(config, nil, nil)

	assert.NotNil(t, watcher)
	assert.NotNil(t, watcher.tracker)
	assert.NotNil(t, watcher.userChannel)
	assert.NotNil(t, watcher.marketChannel)
	assert.False(t, watcher.started)
	assert.False(t, watcher.closed)

	// 关闭未启动的 watcher 应该正常工作
	watcher.Close()

	assert.True(t, watcher.closed)
}

func TestWatcher_InitialState(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	// 初始状态检查
	assert.False(t, watcher.IsConnected())
	assert.False(t, watcher.IsHealthy())
	assert.False(t, watcher.started)
}

func TestWatcher_SetTokenOutcomes(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	upToken := "test-up-token"
	downToken := "test-down-token"

	watcher.SetTokenOutcomes(upToken, downToken)

	watcher.mu.RLock()
	assert.Equal(t, upToken, watcher.upTokenID)
	assert.Equal(t, downToken, watcher.downTokenID)
	watcher.mu.RUnlock()
}

func TestWatcher_Callbacks(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	fillCallbackCalled := false
	orderEventCallbackCalled := false
	minedCallbackCalled := false

	watcher.SetOnFill(func(fill Fill) {
		fillCallbackCalled = true
	})

	watcher.SetOnOrderEvent(func(orderID string, eventType string, originalSize, sizeMatched int64) {
		orderEventCallbackCalled = true
	})

	watcher.SetOnMined(func(outcome string, side string, size decimal.Decimal) {
		minedCallbackCalled = true
	})

	watcher.SetOnDisconnect(func() {
		// 断连回调需要真实连接才能测试
	})

	// 验证回调已设置（通过触发 tracker 回调）
	watcher.tracker.onFill(Fill{})
	assert.True(t, fillCallbackCalled)

	watcher.tracker.onOrderEvent("test-order", "MATCHED", 10, 5)
	assert.True(t, orderEventCallbackCalled)

	watcher.tracker.onMined("UP", "BUY", decimal.NewFromInt(10))
	assert.True(t, minedCallbackCalled)

	// 断连回调需要真实连接才能测试，这里只验证设置成功
	watcher.mu.RLock()
	assert.NotNil(t, watcher.onDisconnect)
	watcher.mu.RUnlock()
}

func TestWatcher_SubscribeWithoutCredentials(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	// 没有凭证应该失败
	err := watcher.Subscribe([]string{"test-market"})
	assert.Error(t, err)
}

func TestWatcher_SubscribeEmptyMarkets(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	// 空市场列表应该失败
	err := watcher.Subscribe([]string{})
	assert.Equal(t, ErrEmptyMarkets, err)
}

func TestWatcher_SubscribeAfterClose(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	watcher.Close()

	// 关闭后订阅应该失败
	err := watcher.Subscribe([]string{"test-market"})
	assert.Equal(t, ErrWatcherClosed, err)
}

func TestWatcher_ResubscribeWithoutStart(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	// 未启动时重新订阅也应该失败（因为 userChannel 未连接）
	err := watcher.Resubscribe([]string{"test-market"})
	assert.Error(t, err)
}

func TestWatcher_ResetTracker(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	// 添加一些状态
	watcher.tracker.orderFilled["test-order"] = decimal.NewFromInt(10)
	watcher.tracker.processedTrades["test-trade"] = struct{}{}

	// 重置
	watcher.ResetTracker()

	// 验证状态已清空
	watcher.tracker.mu.Lock()
	assert.Empty(t, watcher.tracker.orderFilled)
	assert.Empty(t, watcher.tracker.processedTrades)
	watcher.tracker.mu.Unlock()
}

func TestWatcher_RegisterTakerOrder(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	orderID := "test-taker-order"

	// 注册 Taker 订单
	watcher.RegisterTakerOrder(orderID)

	// 验证订单已注册（通过检查 tracker）
	watcher.tracker.mu.Lock()
	_, exists := watcher.tracker.orderFilled[orderID]
	watcher.tracker.mu.Unlock()

	assert.True(t, exists)
}

func TestWatcher_ClearTokenOutcomes(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	// 设置 token outcomes
	watcher.SetTokenOutcomes("up-token", "down-token")

	// 清除
	watcher.ClearTokenOutcomes()

	// 验证已清除
	watcher.tracker.mu.Lock()
	assert.Empty(t, watcher.tracker.tokenOutcomes)
	watcher.tracker.mu.Unlock()
}

func TestWatcher_WaitForConnectionTimeout(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	ctx := context.Background()
	timeout := 100 * time.Millisecond

	// 未连接，应该超时
	err := watcher.WaitForConnection(ctx, timeout)
	assert.Equal(t, ErrConnectionTimeout, err)
}

func TestWatcher_WaitForConnectionCanceled(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 立即取消

	timeout := 1 * time.Second

	// context 已取消，应该立即返回
	err := watcher.WaitForConnection(ctx, timeout)
	assert.Equal(t, context.Canceled, err)
}

func TestWatcher_WaitForConnectionAfterClose(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	watcher.Close()

	ctx := context.Background()
	timeout := 1 * time.Second

	// watcher 已关闭，应该返回错误
	err := watcher.WaitForConnection(ctx, timeout)
	assert.Equal(t, ErrWatcherClosed, err)
}

func TestWatcher_MarketChannelQueries(t *testing.T) {
	watcher := NewWatcher(nil, nil, nil)
	defer watcher.Close()

	tokenID := "test-token"

	// 未连接时查询应该返回错误
	_, err := watcher.GetBestBid(tokenID)
	assert.Error(t, err)

	_, err = watcher.GetBestAsk(tokenID)
	assert.Error(t, err)

	_, err = watcher.GetMidPrice(tokenID)
	assert.Error(t, err)

	_, err = watcher.GetSpread(tokenID)
	assert.Error(t, err)
}

// ============================================================================
// UserChannel 基础测试
// ============================================================================

func TestUserChannel_CreateAndClose(t *testing.T) {
	config := DefaultWatcherConfig()
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	uc := NewUserChannel(config, nil, tracker, nil)

	assert.NotNil(t, uc)
	assert.NotNil(t, uc.tracker)
	assert.False(t, uc.started)
	assert.False(t, uc.closed)

	uc.Close()
	assert.True(t, uc.closed)
}

func TestUserChannel_InitialState(t *testing.T) {
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	uc := NewUserChannel(nil, nil, tracker, nil)
	defer uc.Close()

	assert.False(t, uc.IsConnected())
	assert.False(t, uc.IsHealthy())
}

func TestUserChannel_SubscribeWithoutCredentials(t *testing.T) {
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	uc := NewUserChannel(nil, nil, tracker, nil)
	defer uc.Close()

	err := uc.Subscribe([]string{"test-market"})
	assert.Error(t, err)
}

// ============================================================================
// MarketChannel 基础测试
// ============================================================================

func TestMarketChannel_CreateAndClose(t *testing.T) {
	config := DefaultWatcherConfig()
	mc := NewMarketChannel(config, nil)

	assert.NotNil(t, mc)
	assert.False(t, mc.started)
	assert.False(t, mc.closed)

	mc.Close()
	assert.True(t, mc.closed)
}

func TestMarketChannel_InitialState(t *testing.T) {
	mc := NewMarketChannel(nil, nil)
	defer mc.Close()

	assert.False(t, mc.IsConnected())
	assert.False(t, mc.IsHealthy())
}

func TestMarketChannel_SubscribeEmptyTokens(t *testing.T) {
	mc := NewMarketChannel(nil, nil)
	defer mc.Close()

	err := mc.Subscribe([]string{})
	assert.Equal(t, ErrEmptyMarkets, err)
}

func TestMarketChannel_QueriesWithoutClient(t *testing.T) {
	mc := NewMarketChannel(nil, nil)
	defer mc.Close()

	tokenID := "test-token"

	_, err := mc.GetBestBid(tokenID)
	assert.Error(t, err)

	_, err = mc.GetBestAsk(tokenID)
	assert.Error(t, err)

	_, err = mc.GetMidPrice(tokenID)
	assert.Error(t, err)

	_, err = mc.GetSpread(tokenID)
	assert.Error(t, err)
}

// ============================================================================
// WatcherConfig 测试
// ============================================================================

func TestDefaultWatcherConfig(t *testing.T) {
	config := DefaultWatcherConfig()

	require.NotNil(t, config)
	assert.Equal(t, 5, config.MaxReconnectRetries)
	assert.Equal(t, 5*time.Second, config.ReconnectInterval)
}
