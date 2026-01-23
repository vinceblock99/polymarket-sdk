package order

import (
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

// TestActiveOrder_Fields tests ActiveOrder struct fields
func TestActiveOrder_Fields(t *testing.T) {
	now := time.Now().UTC()
	order := &ActiveOrder{
		OrderID:   "order-123",
		TokenID:   "token-456",
		Side:      "BUY",
		Price:     decimal.NewFromFloat(0.30),
		Size:      decimal.NewFromInt(10),
		Status:    "LIVE",
		Purpose:   PurposeGrid,
		CreatedAt: now,
	}

	assert.Equal(t, "order-123", order.OrderID)
	assert.Equal(t, "token-456", order.TokenID)
	assert.Equal(t, "BUY", order.Side)
	assert.True(t, order.Price.Equal(decimal.NewFromFloat(0.30)))
	assert.True(t, order.Size.Equal(decimal.NewFromInt(10)))
	assert.Equal(t, "LIVE", order.Status)
	assert.Equal(t, PurposeGrid, order.Purpose)
	assert.Equal(t, now, order.CreatedAt)
}

// TestPurpose_Constants tests Purpose type constants
func TestPurpose_Constants(t *testing.T) {
	assert.Equal(t, Purpose("grid"), PurposeGrid)
	assert.Equal(t, Purpose("hedge"), PurposeHedge)
}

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

// TestManager_Track tests internal order tracking
func TestManager_Track(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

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
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

	manager.track(nil)

	assert.Len(t, manager.orders, 0)
}

// TestManager_Track_SkipsEmptyID tests that orders without IDs are skipped
func TestManager_Track_SkipsEmptyID(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

	order := &ActiveOrder{
		OrderID: "",
		TokenID: "token-456",
	}

	manager.track(order)

	assert.Len(t, manager.orders, 0)
}

// TestManager_ActiveOrders tests retrieving all active orders
func TestManager_ActiveOrders(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

	order1 := &ActiveOrder{OrderID: "order-1", Purpose: PurposeGrid}
	order2 := &ActiveOrder{OrderID: "order-2", Purpose: PurposeHedge}

	manager.track(order1)
	manager.track(order2)

	orders := manager.ActiveOrders()

	assert.Len(t, orders, 2)
}

// TestManager_ActiveOrdersByPurpose tests filtering orders by purpose
func TestManager_ActiveOrdersByPurpose(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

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

// TestManager_ActiveOrdersBySide tests filtering orders by side
func TestManager_ActiveOrdersBySide(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

	buyOrder1 := &ActiveOrder{OrderID: "buy-1", Side: "BUY"}
	buyOrder2 := &ActiveOrder{OrderID: "buy-2", Side: "BUY"}
	sellOrder := &ActiveOrder{OrderID: "sell-1", Side: "SELL"}

	manager.track(buyOrder1)
	manager.track(buyOrder2)
	manager.track(sellOrder)

	buyOrders := manager.ActiveOrdersBySide("BUY")
	sellOrders := manager.ActiveOrdersBySide("SELL")

	assert.Len(t, buyOrders, 2)
	assert.Len(t, sellOrders, 1)
}

// TestManager_ActiveOrdersByToken tests filtering orders by token
func TestManager_ActiveOrdersByToken(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

	upOrder1 := &ActiveOrder{OrderID: "up-1", TokenID: "UP_TOKEN"}
	upOrder2 := &ActiveOrder{OrderID: "up-2", TokenID: "UP_TOKEN"}
	downOrder := &ActiveOrder{OrderID: "down-1", TokenID: "DOWN_TOKEN"}

	manager.track(upOrder1)
	manager.track(upOrder2)
	manager.track(downOrder)

	upOrders := manager.ActiveOrdersByToken("UP_TOKEN")
	downOrders := manager.ActiveOrdersByToken("DOWN_TOKEN")

	assert.Len(t, upOrders, 2)
	assert.Len(t, downOrders, 1)
}

// TestManager_ActiveOrdersByTokenAndPurpose tests combined filtering
func TestManager_ActiveOrdersByTokenAndPurpose(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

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

// TestManager_Reset tests clearing all orders
func TestManager_Reset(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

	manager.track(&ActiveOrder{OrderID: "order-1"})
	manager.track(&ActiveOrder{OrderID: "order-2"})
	manager.track(&ActiveOrder{OrderID: "order-3"})

	assert.Len(t, manager.orders, 3)

	manager.Reset()

	assert.Len(t, manager.orders, 0)
	assert.Len(t, manager.ActiveOrders(), 0)
}

// TestManager_ConcurrentAccess tests thread safety for order tracking
func TestManager_ConcurrentAccess(t *testing.T) {
	manager := &Manager{
		orders: make(map[string]*ActiveOrder),
	}

	const numGoroutines = 100

	var wg sync.WaitGroup
	wg.Add(numGoroutines * 3)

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

	// Concurrent reads by token
	for range numGoroutines {
		go func() {
			defer wg.Done()
			_ = manager.ActiveOrdersByToken("TOKEN")
		}()
	}

	wg.Wait()

	// Should not panic
	assert.NotNil(t, manager)
}

// TestPendingOrder_Fields tests PendingOrder struct
func TestPendingOrder_Fields(t *testing.T) {
	pending := &PendingOrder{
		Request: map[string]string{"key": "value"},
		Response: &ActiveOrder{
			OrderID: "order-123",
		},
		Error: nil,
	}

	assert.NotNil(t, pending.Request)
	assert.NotNil(t, pending.Response)
	assert.Nil(t, pending.Error)
}
