package order

import (
	"context"
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

// Manager handles order submission and tracking.
type Manager struct {
	sdk *polymarket.SDK

	mu     sync.RWMutex
	orders map[string]*ActiveOrder

	// pendingPurpose 记录待确认订单的 Purpose
	// 下单时记录，收到 PLACEMENT 消息后删除
	pendingPurpose map[string]Purpose
}

func NewManager(sdk *polymarket.SDK) *Manager {
	return &Manager{
		sdk:            sdk,
		orders:         make(map[string]*ActiveOrder),
		pendingPurpose: make(map[string]Purpose),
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
			OrderID:      resp.OrderID,
			TokenID:      reqs[i].TokenID,
			Side:         string(reqs[i].Side),
			Price:        reqs[i].Price,
			OriginalSize: reqs[i].Size,
			Size:         reqs[i].Size,
			SizeMatched:  decimal.Zero,
			Status:       string(resp.Status),
			Purpose:      purpose,
			CreatedAt:    time.Now().UTC(),
		}
		m.track(order)
		// 记录 pending purpose，等待 WS PLACEMENT 确认
		m.recordPendingPurpose(resp.OrderID, purpose)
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
	m.pendingPurpose = make(map[string]Purpose)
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

// ============================================================================
// WebSocket 事件处理方法
// ============================================================================

// recordPendingPurpose 记录待确认订单的 Purpose
func (m *Manager) recordPendingPurpose(orderID string, purpose Purpose) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pendingPurpose[orderID] = purpose
}

// getPendingPurpose 获取并删除待确认订单的 Purpose
func (m *Manager) getPendingPurpose(orderID string) Purpose {
	m.mu.Lock()
	defer m.mu.Unlock()
	purpose, ok := m.pendingPurpose[orderID]
	if ok {
		delete(m.pendingPurpose, orderID)
	}
	return purpose
}

// HandleOrderEvent 处理 WS 订单事件
// eventType: "PLACEMENT", "UPDATE", "CANCELLATION"
// originalSize: 原始下单数量
// sizeMatched: 累计成交数量
func (m *Manager) HandleOrderEvent(orderID string, eventType string, originalSize, sizeMatched int64) {
	switch eventType {
	case "PLACEMENT":
		m.handlePlacement(orderID, originalSize, sizeMatched)
	case "UPDATE":
		m.handleUpdate(orderID, originalSize, sizeMatched)
	case "CANCELLATION":
		m.handleCancellation(orderID)
	}
}

// handlePlacement 处理订单创建事件
func (m *Manager) handlePlacement(orderID string, originalSize, sizeMatched int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 检查订单是否已存在（通过 REST API 创建时已记录）
	if order, ok := m.orders[orderID]; ok {
		// 更新状态为 LIVE
		order.Status = "LIVE"
		// 清理 pending purpose
		delete(m.pendingPurpose, orderID)
		return
	}

	// 如果订单不存在（极端情况：WS 消息先于 REST 响应到达）
	// 暂不创建，等待 REST 响应
}

// handleUpdate 处理订单更新事件
// originalSize: 原始下单数量 (不变)
// sizeMatched: 累计成交数量
func (m *Manager) handleUpdate(orderID string, originalSize, sizeMatched int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, ok := m.orders[orderID]
	if !ok {
		return
	}

	// 更新累计成交量
	order.SizeMatched = decimal.NewFromInt(sizeMatched)

	// 计算剩余挂单数量 = 原始数量 - 累计成交
	remaining := originalSize - sizeMatched

	if remaining <= 0 {
		// 完全成交，移除订单
		delete(m.orders, orderID)
	} else {
		// 部分成交，更新剩余数量
		order.Size = decimal.NewFromInt(remaining)
	}
}

// handleCancellation 处理订单取消事件
func (m *Manager) handleCancellation(orderID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.orders, orderID)
	delete(m.pendingPurpose, orderID)
}

// GetOrder 获取指定订单
func (m *Manager) GetOrder(orderID string) *ActiveOrder {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.orders[orderID]
}

// HasActiveOrders 检查是否有活跃订单
func (m *Manager) HasActiveOrders() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.orders) > 0
}

// ActiveOrderCount 返回活跃订单数量
func (m *Manager) ActiveOrderCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.orders)
}
