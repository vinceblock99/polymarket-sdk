package tracker

import (
	"testing"
	"time"

	"github.com/polymarket/go-sdk/internal/websocket"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

// ============================================================================
// parseTimestamp 测试
// ============================================================================

func TestParseTimestamp(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantUnix int64
	}{
		{
			name:     "秒级时间戳 (10位)",
			input:    "1704067200",
			wantUnix: 1704067200,
		},
		{
			name:     "毫秒级时间戳 (13位)",
			input:    "1704067200000",
			wantUnix: 1704067200,
		},
		{
			name:     "空字符串返回当前时间",
			input:    "",
			wantUnix: 0, // 特殊标记，不检查具体值
		},
		{
			name:     "无效字符串返回当前时间",
			input:    "invalid",
			wantUnix: 0, // 特殊标记，不检查具体值
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := parseTimestamp(tt.input)
			if tt.wantUnix != 0 {
				assert.Equal(t, tt.wantUnix, result.Unix())
			} else {
				// 检查返回的时间是否是近期的（1分钟内）
				assert.True(t, time.Since(result) < time.Minute, "应该返回接近当前的时间")
			}
		})
	}
}

// ============================================================================
// parseSize 测试
// ============================================================================

func TestParseSize(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  decimal.Decimal
	}{
		{"整数", "100", decimal.NewFromInt(100)},
		{"带小数（保留精度）", "100.5", decimal.NewFromFloat(100.5)},
		{"零", "0", decimal.Zero},
		{"负数", "-10", decimal.NewFromInt(-10)},
		{"空字符串", "", decimal.Zero},
		{"无效字符串", "abc", decimal.Zero},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseSize(tt.input)
			assert.True(t, tt.want.Equal(got), "expected %s, got %s", tt.want, got)
		})
	}
}

// ============================================================================
// parsePrice 测试
// ============================================================================

func TestParsePrice(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"正常价格", "0.35", "0.35"},
		{"整数价格", "1", "1"},
		{"小数价格", "0.12345", "0.12345"},
		{"零", "0", "0"},
		{"空字符串", "", "0"},
		{"无效字符串", "abc", "0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parsePrice(tt.input)
			assert.Equal(t, tt.want, got.String())
		})
	}
}

// ============================================================================
// normalizeOutcome 测试
// ============================================================================

func TestNormalizeOutcome(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"UP", "UP"},
		{"up", "UP"},
		{"Up", "UP"},
		{" up ", "UP"},
		{"YES", "UP"},
		{"yes", "UP"},
		{"DOWN", "DOWN"},
		{"down", "DOWN"},
		{"Down", "DOWN"},
		{" down ", "DOWN"},
		{"NO", "DOWN"},
		{"no", "DOWN"},
		{"INVALID", ""},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := normalizeOutcome(tt.input)
			assert.Equal(t, tt.want, got)
		})
	}
}

// ============================================================================
// FillTracker 核心功能测试
// ============================================================================

func TestFillTracker_MakerFill(t *testing.T) {
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	upTokenID := "token-up-123"
	downTokenID := "token-down-456"
	tracker.SetTokenOutcomes(upTokenID, downTokenID)

	var receivedFill *Fill

	tracker.SetOnFill(func(fill Fill) {
		receivedFill = &fill
	})

	// 1. 模拟订单创建
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:           "order-001",
		Type:         websocket.OrderActionPlacement,
		Side:         websocket.SideBuy,
		Price:        "0.35",
		OriginalSize: "100",
		SizeMatched:  "0",
		AssetID:      upTokenID,
	})

	// 2. 模拟 Maker 成交 (Order UPDATE)
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:              "order-001",
		Type:            websocket.OrderActionUpdate,
		Side:            websocket.SideBuy,
		Price:           "0.35",
		OriginalSize:    "100",
		SizeMatched:     "50", // 部分成交
		AssetID:         upTokenID,
		AssociateTrades: []string{"trade-001"},
		Timestamp:       "1704067200",
	})

	// 验证收到了 Fill
	assert.NotNil(t, receivedFill)
	assert.Equal(t, "order-001", receivedFill.OrderID)
	assert.Equal(t, "UP", receivedFill.Outcome)
	assert.Equal(t, "BUY", receivedFill.Side)
	assert.True(t, receivedFill.Price.Equal(decimal.NewFromFloat(0.35)))
	assert.True(t, receivedFill.Size.Equal(decimal.NewFromInt(50)))
	assert.True(t, receivedFill.IsMaker)

	// 3. 再次成交，检查增量计算
	receivedFill = nil
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:              "order-001",
		Type:            websocket.OrderActionUpdate,
		Side:            websocket.SideBuy,
		Price:           "0.35",
		OriginalSize:    "100",
		SizeMatched:     "80", // 又成交了 30
		AssetID:         upTokenID,
		AssociateTrades: []string{"trade-002"},
		Timestamp:       "1704067300",
	})

	assert.NotNil(t, receivedFill)
	assert.True(t, receivedFill.Size.Equal(decimal.NewFromInt(30)), "应该是增量 80-50=30")
}

func TestFillTracker_TakerFill(t *testing.T) {
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	upTokenID := "token-up-123"
	downTokenID := "token-down-456"
	tracker.SetTokenOutcomes(upTokenID, downTokenID)

	var receivedFill *Fill
	tracker.SetOnFill(func(fill Fill) {
		receivedFill = &fill
	})

	// 1. 模拟订单创建
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:           "order-taker-001",
		Type:         websocket.OrderActionPlacement,
		Side:         websocket.SideBuy,
		Price:        "0.40",
		OriginalSize: "50",
		SizeMatched:  "0",
		AssetID:      upTokenID,
	})

	// 2. 模拟 Taker 成交 (Trade MATCHED)
	tracker.HandleTradeMessage(&websocket.TradeMessage{
		ID:           "trade-taker-001",
		Status:       websocket.TradeStatusMatched,
		TakerOrderID: "order-taker-001",
		AssetID:      upTokenID,
		Side:         websocket.SideBuy,
		Price:        "0.40",
		Size:         "50",
		Timestamp:    "1704067200",
	})

	// 验证收到了 Fill
	assert.NotNil(t, receivedFill)
	assert.Equal(t, "order-taker-001", receivedFill.OrderID)
	assert.Equal(t, "trade-taker-001", receivedFill.TradeID)
	assert.Equal(t, "UP", receivedFill.Outcome)
	assert.Equal(t, "BUY", receivedFill.Side)
	assert.True(t, receivedFill.Price.Equal(decimal.NewFromFloat(0.40)))
	assert.True(t, receivedFill.Size.Equal(decimal.NewFromInt(50)))
	assert.False(t, receivedFill.IsMaker)
}

func TestFillTracker_IgnoreMakerTrade(t *testing.T) {
	// 测试：我们是 Maker 时，Trade 消息应该被忽略
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	upTokenID := "token-up-123"
	tracker.SetTokenOutcomes(upTokenID, "token-down-456")

	fillCount := 0
	tracker.SetOnFill(func(fill Fill) {
		fillCount++
	})

	// 1. 订单创建
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:           "order-maker-001",
		Type:         websocket.OrderActionPlacement,
		Side:         websocket.SideSell,
		Price:        "0.60",
		OriginalSize: "100",
		AssetID:      upTokenID,
	})

	// 2. 收到 Trade 消息，但我们是 Maker（在 MakerOrders 中）
	tracker.HandleTradeMessage(&websocket.TradeMessage{
		ID:           "trade-001",
		Status:       websocket.TradeStatusMatched,
		TakerOrderID: "someone-else-order",
		MakerOrders: []websocket.MakerOrderInfo{
			{OrderID: "order-maker-001"},
		},
		AssetID: upTokenID,
		Side:    websocket.SideBuy, // 对手方是 BUY
		Price:   "0.60",
		Size:    "30",
	})

	assert.Equal(t, 0, fillCount, "Maker Trade 消息应该被忽略，等待 Order UPDATE")

	// 3. 收到 Order UPDATE，这时才应该触发 Fill
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:              "order-maker-001",
		Type:            websocket.OrderActionUpdate,
		Side:            websocket.SideSell,
		Price:           "0.60",
		OriginalSize:    "100",
		SizeMatched:     "30",
		AssetID:         upTokenID,
		AssociateTrades: []string{"trade-001"},
	})

	assert.Equal(t, 1, fillCount, "Order UPDATE 应该触发一次 Fill")
}

func TestFillTracker_PendingTrade(t *testing.T) {
	// 测试：Trade MATCHED 先于 Order PLACEMENT 到达的场景
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	upTokenID := "token-up-123"
	tracker.SetTokenOutcomes(upTokenID, "token-down-456")

	var receivedFill *Fill
	tracker.SetOnFill(func(fill Fill) {
		receivedFill = &fill
	})

	// 1. 先收到 Trade MATCHED（订单还没创建）
	tracker.HandleTradeMessage(&websocket.TradeMessage{
		ID:           "trade-pending-001",
		Status:       websocket.TradeStatusMatched,
		TakerOrderID: "order-pending-001",
		AssetID:      upTokenID,
		Side:         websocket.SideBuy,
		Price:        "0.45",
		Size:         "25",
	})

	// 此时还没有 Fill
	assert.Nil(t, receivedFill, "订单未创建时不应该触发 Fill")

	// 2. 后收到 Order PLACEMENT
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:           "order-pending-001",
		Type:         websocket.OrderActionPlacement,
		Side:         websocket.SideBuy,
		Price:        "0.45",
		OriginalSize: "25",
		SizeMatched:  "0",
		AssetID:      upTokenID,
	})

	// 现在应该处理待处理的 Trade
	assert.NotNil(t, receivedFill, "Order PLACEMENT 后应该处理待处理的 Trade")
	assert.Equal(t, "order-pending-001", receivedFill.OrderID)
	assert.True(t, receivedFill.Size.Equal(decimal.NewFromInt(25)))
}

func TestFillTracker_RegisterTakerOrder_ProcessesPendingTrades(t *testing.T) {
	// 测试：Taker 订单场景 - Trade MATCHED 先于 RegisterTakerOrder 到达
	// Taker 订单没有 PLACEMENT 消息，只能通过 RegisterTakerOrder 处理 pendingTrades
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	upTokenID := "token-up-123"
	tracker.SetTokenOutcomes(upTokenID, "token-down-456")

	var receivedFill *Fill
	tracker.SetOnFill(func(fill Fill) {
		receivedFill = &fill
	})

	orderID := "taker-order-001"

	// 1. 先收到 Trade MATCHED（Taker 订单还没注册）
	tracker.HandleTradeMessage(&websocket.TradeMessage{
		ID:           "trade-taker-001",
		Status:       websocket.TradeStatusMatched,
		TakerOrderID: orderID,
		AssetID:      upTokenID,
		Side:         websocket.SideBuy,
		Price:        "0.50",
		Size:         "30",
	})

	// 此时还没有 Fill（订单未注册）
	assert.Nil(t, receivedFill, "订单未注册时不应该触发 Fill")

	// 验证 Trade 进入了 pendingTrades
	tracker.mu.Lock()
	_, hasPending := tracker.pendingTrades[orderID]
	tracker.mu.Unlock()
	assert.True(t, hasPending, "Trade 应该进入 pendingTrades")

	// 2. 调用 RegisterTakerOrder（模拟 API 返回后注册）
	// 对于 Taker 订单，不会有 PLACEMENT 消息，只能通过这个方法处理 pendingTrades
	tracker.RegisterTakerOrder(orderID)

	// 现在应该处理待处理的 Trade
	assert.NotNil(t, receivedFill, "RegisterTakerOrder 后应该处理待处理的 Trade")
	assert.Equal(t, orderID, receivedFill.OrderID)
	assert.True(t, receivedFill.Size.Equal(decimal.NewFromInt(30)))
	assert.Equal(t, "UP", receivedFill.Outcome)

	// 验证 pendingTrades 已清理
	tracker.mu.Lock()
	_, stillPending := tracker.pendingTrades[orderID]
	tracker.mu.Unlock()
	assert.False(t, stillPending, "pendingTrades 应该被清理")
}

func TestFillTracker_MinedCallback(t *testing.T) {
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	upTokenID := "token-up-123"
	tracker.SetTokenOutcomes(upTokenID, "token-down-456")

	var minedOutcome, minedSide string
	var minedSize decimal.Decimal

	tracker.SetOnMined(func(outcome string, side string, size decimal.Decimal) {
		minedOutcome = outcome
		minedSide = side
		minedSize = size
	})

	// 发送 MINED 消息
	tracker.HandleTradeMessage(&websocket.TradeMessage{
		ID:      "trade-mined-001",
		Status:  websocket.TradeStatusMined,
		AssetID: upTokenID,
		Side:    websocket.SideBuy,
		Size:    "100",
	})

	assert.Equal(t, "UP", minedOutcome)
	assert.Equal(t, "BUY", minedSide)
	assert.Equal(t, decimal.NewFromInt(100), minedSize)
}

func TestFillTracker_Reset(t *testing.T) {
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	upTokenID := "token-up-123"
	tracker.SetTokenOutcomes(upTokenID, "token-down-456")

	// 添加一些数据
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:   "order-001",
		Type: websocket.OrderActionPlacement,
	})

	tracker.mu.Lock()
	assert.Equal(t, 1, len(tracker.orderFilled))
	tracker.mu.Unlock()

	// Reset
	tracker.Reset()

	tracker.mu.Lock()
	assert.Equal(t, 0, len(tracker.orderFilled))
	assert.Equal(t, 0, len(tracker.processedTrades))
	// tokenOutcomes 应该保留
	assert.Equal(t, 2, len(tracker.tokenOutcomes))
	tracker.mu.Unlock()

	// ClearTokenOutcomes 应该清理 tokenOutcomes
	tracker.ClearTokenOutcomes()

	tracker.mu.Lock()
	assert.Equal(t, 0, len(tracker.tokenOutcomes))
	tracker.mu.Unlock()
}

func TestFillTracker_OrderEventCallback(t *testing.T) {
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	var events []struct {
		orderID      string
		eventType    string
		originalSize int64
		sizeMatched  int64
	}

	tracker.SetOnOrderEvent(func(orderID string, eventType string, originalSize, sizeMatched int64) {
		events = append(events, struct {
			orderID      string
			eventType    string
			originalSize int64
			sizeMatched  int64
		}{orderID, eventType, originalSize, sizeMatched})
	})

	// PLACEMENT
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:           "order-001",
		Type:         websocket.OrderActionPlacement,
		OriginalSize: "100",
		SizeMatched:  "0",
	})

	assert.Equal(t, 1, len(events))
	assert.Equal(t, "order-001", events[0].orderID)
	assert.Equal(t, "PLACEMENT", events[0].eventType)
	assert.Equal(t, int64(100), events[0].originalSize)
	assert.Equal(t, int64(0), events[0].sizeMatched)

	// UPDATE
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:           "order-001",
		Type:         websocket.OrderActionUpdate,
		OriginalSize: "100",
		SizeMatched:  "50",
	})

	assert.Equal(t, 2, len(events))
	assert.Equal(t, "UPDATE", events[1].eventType)
	assert.Equal(t, int64(50), events[1].sizeMatched)

	// CANCELLATION
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:   "order-001",
		Type: websocket.OrderActionCancellation,
	})

	assert.Equal(t, 3, len(events))
	assert.Equal(t, "CANCELLATION", events[2].eventType)
}

// ============================================================================
// 防重复处理测试
// ============================================================================

func TestFillTracker_NoDuplicateFill(t *testing.T) {
	tracker := NewFillTracker(nil)
	defer tracker.Stop()

	upTokenID := "token-up-123"
	tracker.SetTokenOutcomes(upTokenID, "token-down-456")

	fillCount := 0
	tracker.SetOnFill(func(fill Fill) {
		fillCount++
	})

	// 创建订单
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:           "order-001",
		Type:         websocket.OrderActionPlacement,
		Side:         websocket.SideBuy,
		AssetID:      upTokenID,
		OriginalSize: "100",
	})

	// 发送 Order UPDATE（会标记 AssociateTrades 为已处理）
	tracker.HandleOrderMessage(&websocket.OrderMessage{
		ID:              "order-001",
		Type:            websocket.OrderActionUpdate,
		Side:            websocket.SideBuy,
		Price:           "0.35",
		AssetID:         upTokenID,
		OriginalSize:    "100",
		SizeMatched:     "50",
		AssociateTrades: []string{"trade-001"},
	})

	assert.Equal(t, 1, fillCount)

	// 发送同一个 Trade MATCHED（应该被跳过）
	tracker.HandleTradeMessage(&websocket.TradeMessage{
		ID:           "trade-001",
		Status:       websocket.TradeStatusMatched,
		TakerOrderID: "someone-else",
		MakerOrders: []websocket.MakerOrderInfo{
			{OrderID: "order-001"},
		},
		AssetID: upTokenID,
		Side:    websocket.SideBuy,
		Price:   "0.35",
		Size:    "50",
	})

	assert.Equal(t, 1, fillCount, "重复的 Trade 不应该触发额外的 Fill")
}
