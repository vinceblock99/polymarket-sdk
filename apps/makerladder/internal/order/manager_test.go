package order

import (
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ============================================================================
// ActiveOrder 测试
// ============================================================================

// TestActiveOrder_Fields tests ActiveOrder struct fields
func TestActiveOrder_Fields(t *testing.T) {
	now := time.Now().UTC()
	order := &ActiveOrder{
		OrderID:      "order-123",
		TokenID:      "token-456",
		Side:         "BUY",
		Price:        decimal.NewFromFloat(0.30),
		OriginalSize: decimal.NewFromInt(10),
		Size:         decimal.NewFromInt(10),
		SizeMatched:  decimal.Zero,
		Status:       "LIVE",
		Purpose:      PurposeGrid,
		CreatedAt:    now,
	}

	assert.Equal(t, "order-123", order.OrderID)
	assert.Equal(t, "token-456", order.TokenID)
	assert.Equal(t, "BUY", order.Side)
	assert.True(t, order.Price.Equal(decimal.NewFromFloat(0.30)))
	assert.True(t, order.OriginalSize.Equal(decimal.NewFromInt(10)))
	assert.True(t, order.Size.Equal(decimal.NewFromInt(10)))
	assert.True(t, order.SizeMatched.IsZero())
	assert.Equal(t, "LIVE", order.Status)
	assert.Equal(t, PurposeGrid, order.Purpose)
	assert.Equal(t, now, order.CreatedAt)
}

// ============================================================================
// Purpose 测试
// ============================================================================

// TestPurpose_Constants tests Purpose type constants
func TestPurpose_Constants(t *testing.T) {
	assert.Equal(t, Purpose("grid"), PurposeGrid)
	assert.Equal(t, Purpose("hedge"), PurposeHedge)
}

// ============================================================================
// CollectOrderIDs 测试
// ============================================================================

// TestCollectOrderIDs tests order ID collection
func TestCollectOrderIDs(t *testing.T) {
	tests := []struct {
		name    string
		orders  []*ActiveOrder
		wantIDs []string
	}{
		{
			name:    "empty orders",
			orders:  []*ActiveOrder{},
			wantIDs: []string{},
		},
		{
			name: "single order",
			orders: []*ActiveOrder{
				{OrderID: "order-1"},
			},
			wantIDs: []string{"order-1"},
		},
		{
			name: "multiple orders",
			orders: []*ActiveOrder{
				{OrderID: "order-1"},
				{OrderID: "order-2"},
				{OrderID: "order-3"},
			},
			wantIDs: []string{"order-1", "order-2", "order-3"},
		},
		{
			name: "skips empty IDs",
			orders: []*ActiveOrder{
				{OrderID: "order-1"},
				{OrderID: ""},
				{OrderID: "order-3"},
			},
			wantIDs: []string{"order-1", "order-3"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ids := CollectOrderIDs(tt.orders)
			assert.Equal(t, tt.wantIDs, ids)
		})
	}
}

// TestCollectOrderIDs_NilSlice tests nil slice handling
func TestCollectOrderIDs_NilSlice(t *testing.T) {
	ids := CollectOrderIDs(nil)
	assert.Empty(t, ids)
}

// ============================================================================
// Manager 基础测试
// ============================================================================

// TestNewManager tests manager creation
func TestNewManager(t *testing.T) {
	manager := NewManager(nil)

	require.NotNil(t, manager)
	assert.NotNil(t, manager.orders)
	assert.NotNil(t, manager.pendingPurpose)
	assert.Empty(t, manager.orders)
}

// TestManager_Track tests internal order tracking
func TestManager_Track(t *testing.T) {
	manager := NewManager(nil)

	order := &ActiveOrder{
		OrderID: "order-123",
		TokenID: "token-456",
		Purpose: PurposeGrid,
	}

	manager.track(order)

	assert.Len(t, manager.orders, 1)
	assert.Equal(t, order, manager.orders["order-123"])
}

// TestManager_Track_SkipsNilOrder tests that nil orders are skipped
func TestManager_Track_SkipsNilOrder(t *testing.T) {
	manager := NewManager(nil)

	manager.track(nil)

	assert.Len(t, manager.orders, 0)
}

// TestManager_Track_SkipsEmptyID tests that orders without IDs are skipped
func TestManager_Track_SkipsEmptyID(t *testing.T) {
	manager := NewManager(nil)

	order := &ActiveOrder{
		OrderID: "",
		TokenID: "token-456",
	}

	manager.track(order)

	assert.Len(t, manager.orders, 0)
}

// ============================================================================
// Manager 查询测试
// ============================================================================

// TestManager_ActiveOrders tests retrieving all active orders
func TestManager_ActiveOrders(t *testing.T) {
	manager := NewManager(nil)

	order1 := &ActiveOrder{OrderID: "order-1", Purpose: PurposeGrid}
	order2 := &ActiveOrder{OrderID: "order-2", Purpose: PurposeHedge}

	manager.track(order1)
	manager.track(order2)

	orders := manager.ActiveOrders()

	assert.Len(t, orders, 2)
}

// TestManager_ActiveOrdersByPurpose tests filtering orders by purpose
func TestManager_ActiveOrdersByPurpose(t *testing.T) {
	manager := NewManager(nil)

	gridOrder1 := &ActiveOrder{OrderID: "grid-1", Purpose: PurposeGrid}
	gridOrder2 := &ActiveOrder{OrderID: "grid-2", Purpose: PurposeGrid}
	hedgeOrder := &ActiveOrder{OrderID: "hedge-1", Purpose: PurposeHedge}

	manager.track(gridOrder1)
	manager.track(gridOrder2)
	manager.track(hedgeOrder)

	gridOrders := manager.ActiveOrdersByPurpose(PurposeGrid)
	hedgeOrders := manager.ActiveOrdersByPurpose(PurposeHedge)

	assert.Len(t, gridOrders, 2)
	assert.Len(t, hedgeOrders, 1)
}

// TestManager_ActiveOrdersByTokenAndPurpose tests combined filtering
func TestManager_ActiveOrdersByTokenAndPurpose(t *testing.T) {
	manager := NewManager(nil)

	upGrid := &ActiveOrder{OrderID: "up-grid-1", TokenID: "UP_TOKEN", Purpose: PurposeGrid}
	upHedge := &ActiveOrder{OrderID: "up-hedge-1", TokenID: "UP_TOKEN", Purpose: PurposeHedge}
	downGrid := &ActiveOrder{OrderID: "down-grid-1", TokenID: "DOWN_TOKEN", Purpose: PurposeGrid}

	manager.track(upGrid)
	manager.track(upHedge)
	manager.track(downGrid)

	upGridOrders := manager.ActiveOrdersByTokenAndPurpose("UP_TOKEN", PurposeGrid)
	upHedgeOrders := manager.ActiveOrdersByTokenAndPurpose("UP_TOKEN", PurposeHedge)
	downGridOrders := manager.ActiveOrdersByTokenAndPurpose("DOWN_TOKEN", PurposeGrid)

	assert.Len(t, upGridOrders, 1)
	assert.Len(t, upHedgeOrders, 1)
	assert.Len(t, downGridOrders, 1)

	// Non-existent combination
	downHedgeOrders := manager.ActiveOrdersByTokenAndPurpose("DOWN_TOKEN", PurposeHedge)
	assert.Len(t, downHedgeOrders, 0)
}

// ============================================================================
// Manager 状态管理测试
// ============================================================================

// TestManager_Reset tests clearing all orders
func TestManager_Reset(t *testing.T) {
	manager := NewManager(nil)

	manager.track(&ActiveOrder{OrderID: "order-1"})
	manager.track(&ActiveOrder{OrderID: "order-2"})
	manager.track(&ActiveOrder{OrderID: "order-3"})
	manager.recordPendingPurpose("pending-1", PurposeGrid)

	assert.Len(t, manager.orders, 3)
	assert.Len(t, manager.pendingPurpose, 1)

	manager.Reset()

	assert.Len(t, manager.orders, 0)
	assert.Len(t, manager.pendingPurpose, 0)
	assert.Len(t, manager.ActiveOrders(), 0)
}

// ============================================================================
// WebSocket 事件处理测试
// ============================================================================

// TestManager_HandleOrderEvent_Placement tests PLACEMENT event handling
func TestManager_HandleOrderEvent_Placement(t *testing.T) {
	manager := NewManager(nil)

	// Track an order first (simulates CreateOrders response)
	order := &ActiveOrder{
		OrderID:      "order-123",
		OriginalSize: decimal.NewFromInt(100),
		Size:         decimal.NewFromInt(100),
		Status:       "PENDING",
	}
	manager.track(order)
	manager.recordPendingPurpose("order-123", PurposeGrid)

	// Handle PLACEMENT event
	manager.HandleOrderEvent("order-123", "PLACEMENT", 100, 0)

	// Status should be updated to LIVE
	result := manager.orders["order-123"]
	require.NotNil(t, result)
	assert.Equal(t, "LIVE", result.Status)

	// Pending purpose should be cleared
	assert.Empty(t, manager.pendingPurpose)
}

// TestManager_HandleOrderEvent_Placement_UnknownOrder tests PLACEMENT for unknown order
func TestManager_HandleOrderEvent_Placement_UnknownOrder(t *testing.T) {
	manager := NewManager(nil)

	// Handle PLACEMENT for an order we don't track (WS arrived before CreateOrders returned)
	manager.HandleOrderEvent("unknown-order", "PLACEMENT", 100, 0)

	// Should not create a new order
	assert.Nil(t, manager.orders["unknown-order"])
}

// TestManager_HandleOrderEvent_Update_PartialFill tests UPDATE event with partial fill
func TestManager_HandleOrderEvent_Update_PartialFill(t *testing.T) {
	manager := NewManager(nil)

	order := &ActiveOrder{
		OrderID:      "order-123",
		OriginalSize: decimal.NewFromInt(100),
		Size:         decimal.NewFromInt(100),
		SizeMatched:  decimal.Zero,
		Status:       "LIVE",
	}
	manager.track(order)

	// Handle UPDATE with partial fill
	manager.HandleOrderEvent("order-123", "UPDATE", 100, 30)

	// Order should still exist with updated sizes
	result := manager.orders["order-123"]
	require.NotNil(t, result)
	assert.True(t, result.SizeMatched.Equal(decimal.NewFromInt(30)))
	assert.True(t, result.Size.Equal(decimal.NewFromInt(70)))
}

// TestManager_HandleOrderEvent_Update_FullFill tests UPDATE event with full fill
func TestManager_HandleOrderEvent_Update_FullFill(t *testing.T) {
	manager := NewManager(nil)

	order := &ActiveOrder{
		OrderID:      "order-123",
		OriginalSize: decimal.NewFromInt(100),
		Size:         decimal.NewFromInt(100),
		SizeMatched:  decimal.Zero,
		Status:       "LIVE",
	}
	manager.track(order)

	// Handle UPDATE with full fill
	manager.HandleOrderEvent("order-123", "UPDATE", 100, 100)

	// Order should be removed (fully filled)
	assert.Nil(t, manager.orders["order-123"])
}

// TestManager_HandleOrderEvent_Update_UnknownOrder tests UPDATE for unknown order
func TestManager_HandleOrderEvent_Update_UnknownOrder(t *testing.T) {
	manager := NewManager(nil)

	// Should not panic for unknown order
	manager.HandleOrderEvent("unknown-order", "UPDATE", 100, 50)

	assert.Nil(t, manager.orders["unknown-order"])
}

// TestManager_HandleOrderEvent_Cancellation tests CANCELLATION event handling
func TestManager_HandleOrderEvent_Cancellation(t *testing.T) {
	manager := NewManager(nil)

	order := &ActiveOrder{
		OrderID: "order-123",
		Status:  "LIVE",
	}
	manager.track(order)
	manager.recordPendingPurpose("order-123", PurposeGrid)

	// Handle CANCELLATION
	manager.HandleOrderEvent("order-123", "CANCELLATION", 100, 0)

	// Order should be removed
	assert.Nil(t, manager.orders["order-123"])
	assert.Empty(t, manager.pendingPurpose)
}

// TestManager_HandleOrderEvent_UnknownEvent tests unknown event type
func TestManager_HandleOrderEvent_UnknownEvent(t *testing.T) {
	manager := NewManager(nil)

	order := &ActiveOrder{OrderID: "order-123"}
	manager.track(order)

	// Unknown event should be ignored
	manager.HandleOrderEvent("order-123", "UNKNOWN", 100, 0)

	// Order should remain unchanged
	assert.NotNil(t, manager.orders["order-123"])
}

// ============================================================================
// 并发测试
// ============================================================================

// TestManager_ConcurrentAccess tests thread safety for order tracking
func TestManager_ConcurrentAccess(t *testing.T) {
	manager := NewManager(nil)

	const numGoroutines = 100

	var wg sync.WaitGroup
	wg.Add(numGoroutines * 2)

	// Concurrent tracks
	for i := range numGoroutines {
		go func(id int) {
			defer wg.Done()
			order := &ActiveOrder{
				OrderID: string(rune('A'+id%26)) + "-" + string(rune('0'+id)),
				TokenID: "TOKEN",
				Purpose: PurposeGrid,
			}
			manager.track(order)
		}(i)
	}

	// Concurrent reads by purpose
	for range numGoroutines {
		go func() {
			defer wg.Done()
			_ = manager.ActiveOrdersByPurpose(PurposeGrid)
		}()
	}

	wg.Wait()

	// Should not panic
	assert.NotNil(t, manager)
}

// TestManager_ConcurrentHandleOrderEvent tests concurrent event handling
func TestManager_ConcurrentHandleOrderEvent(t *testing.T) {
	manager := NewManager(nil)

	// Pre-track some orders
	for i := 0; i < 50; i++ {
		order := &ActiveOrder{
			OrderID:      string(rune('A' + i%26)),
			OriginalSize: decimal.NewFromInt(100),
			Size:         decimal.NewFromInt(100),
		}
		manager.track(order)
	}

	var wg sync.WaitGroup
	wg.Add(150)

	// Concurrent PLACEMENT events
	for i := 0; i < 50; i++ {
		go func(id int) {
			defer wg.Done()
			manager.HandleOrderEvent(string(rune('A'+id%26)), "PLACEMENT", 100, 0)
		}(i)
	}

	// Concurrent UPDATE events
	for i := 0; i < 50; i++ {
		go func(id int) {
			defer wg.Done()
			manager.HandleOrderEvent(string(rune('A'+id%26)), "UPDATE", 100, 50)
		}(i)
	}

	// Concurrent CANCELLATION events
	for i := 0; i < 50; i++ {
		go func(id int) {
			defer wg.Done()
			manager.HandleOrderEvent(string(rune('A'+id%26)), "CANCELLATION", 0, 0)
		}(i)
	}

	wg.Wait()

	// Should not panic
	assert.NotNil(t, manager)
}
