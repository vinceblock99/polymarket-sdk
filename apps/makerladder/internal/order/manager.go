package order

import (
	"context"
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/trading"
)

// Manager handles order submission and tracking.
type Manager struct {
	sdk *polymarket.SDK

	mu     sync.RWMutex
	orders map[string]*ActiveOrder
}

func NewManager(sdk *polymarket.SDK) *Manager {
	return &Manager{
		sdk:    sdk,
		orders: make(map[string]*ActiveOrder),
	}
}

func (m *Manager) CreateOrders(ctx context.Context, reqs []*trading.CreateOrderRequest, purpose Purpose) ([]*ActiveOrder, error) {
	responses, err := m.sdk.Trading.CreateOrders(ctx, reqs)
	if err != nil {
		return nil, err
	}
	active := make([]*ActiveOrder, 0, len(responses))
	for i, resp := range responses {
		order := &ActiveOrder{
			OrderID:   resp.OrderID,
			TokenID:   reqs[i].TokenID,
			Side:      string(reqs[i].Side),
			Price:     reqs[i].Price,
			Size:      reqs[i].Size,
			Status:    string(resp.Status),
			Purpose:   purpose,
			CreatedAt: time.Now().UTC(),
		}
		m.track(order)
		active = append(active, order)
	}
	return active, nil
}

func (m *Manager) CreateOrdersWithRetry(ctx context.Context, reqs []*trading.CreateOrderRequest, purpose Purpose, attempts int) ([]*ActiveOrder, error) {
	if attempts <= 1 {
		return m.CreateOrders(ctx, reqs, purpose)
	}

	var lastErr error
	backoff := 200 * time.Millisecond
	for i := 0; i < attempts; i++ {
		active, err := m.CreateOrders(ctx, reqs, purpose)
		if err == nil {
			return active, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(backoff):
		}
		backoff = backoff * 2
	}
	return nil, lastErr
}

func (m *Manager) CancelOrders(ctx context.Context, orderIDs []string) (*trading.CancelResponse, error) {
	if len(orderIDs) == 0 {
		return nil, nil
	}
	resp, err := m.sdk.Trading.CancelOrders(ctx, orderIDs)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range resp.Canceled {
		delete(m.orders, id)
	}
	return resp, nil
}

// CancelAllOrders cancels all tracked active orders.
func (m *Manager) CancelAllOrders(ctx context.Context) (*trading.CancelResponse, error) {
	orderIDs := CollectOrderIDs(m.ActiveOrders())
	if len(orderIDs) == 0 {
		return nil, nil
	}
	return m.CancelOrders(ctx, orderIDs)
}

// Reset clears all tracked orders (used during market rotation).
func (m *Manager) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orders = make(map[string]*ActiveOrder)
}

// SyncFromOpenOrders reconciles local active orders with server open orders.
func (m *Manager) SyncFromOpenOrders(openOrders []*trading.OrderQuery) {
	openSet := make(map[string]*trading.OrderQuery, len(openOrders))
	for _, order := range openOrders {
		if order.ID == "" {
			continue
		}
		openSet[order.ID] = order
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	for id, local := range m.orders {
		remote, ok := openSet[id]
		if !ok {
			delete(m.orders, id)
			continue
		}
		local.Status = string(remote.Status)
	}
}

func (m *Manager) ActiveOrders() []*ActiveOrder {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*ActiveOrder, 0, len(m.orders))
	for _, order := range m.orders {
		result = append(result, order)
	}
	return result
}

func (m *Manager) ActiveOrdersByPurpose(purpose Purpose) []*ActiveOrder {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*ActiveOrder, 0)
	for _, order := range m.orders {
		if order.Purpose == purpose {
			result = append(result, order)
		}
	}
	return result
}

func (m *Manager) ActiveOrdersBySide(side string) []*ActiveOrder {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*ActiveOrder, 0)
	for _, order := range m.orders {
		if order.Side == side {
			result = append(result, order)
		}
	}
	return result
}

func (m *Manager) ActiveOrdersByToken(tokenID string) []*ActiveOrder {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*ActiveOrder, 0)
	for _, order := range m.orders {
		if order.TokenID == tokenID {
			result = append(result, order)
		}
	}
	return result
}

func (m *Manager) ActiveOrdersByTokenAndPurpose(tokenID string, purpose Purpose) []*ActiveOrder {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*ActiveOrder, 0)
	for _, order := range m.orders {
		if order.TokenID == tokenID && order.Purpose == purpose {
			result = append(result, order)
		}
	}
	return result
}

func CollectOrderIDs(orders []*ActiveOrder) []string {
	ids := make([]string, 0, len(orders))
	for _, order := range orders {
		if order.OrderID != "" {
			ids = append(ids, order.OrderID)
		}
	}
	return ids
}

func (m *Manager) track(order *ActiveOrder) {
	if order == nil || order.OrderID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orders[order.OrderID] = order
}
