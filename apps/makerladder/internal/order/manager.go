package order

import (
	"context"
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/shopspring/decimal"
)

// ============================================================================
// Manager - 订单管理器
// ============================================================================

// Manager 管理订单的创建、取消和状态跟踪
//
// 主要功能:
//   - 创建订单 (支持重试)
//   - 取消订单
//   - 跟踪活跃订单状态
//   - 处理 WebSocket 订单事件 (PLACEMENT, UPDATE, CANCELLATION)
//
// 订单生命周期:
//  1. CreateOrders 调用 -> 订单被跟踪，状态为 API 返回的初始状态
//  2. WS PLACEMENT 事件 -> 更新状态为 LIVE
//  3. WS UPDATE 事件 -> 更新成交量，完全成交时移除
//  4. WS CANCELLATION 事件 -> 移除订单
//
// 线程安全: 所有公开方法都是线程安全的
type Manager struct {
	sdk *polymarket.SDK

	mu     sync.RWMutex
	orders map[string]*ActiveOrder

	// pendingPurpose 记录待确认订单的 Purpose
	// CreateOrders 时记录，收到 WS PLACEMENT 消息后删除
	pendingPurpose map[string]Purpose
}

// NewManager 创建订单管理器
//
// 参数:
//   - sdk: Polymarket SDK 实例 (可为 nil，用于测试)
func NewManager(sdk *polymarket.SDK) *Manager {
	return &Manager{
		sdk:            sdk,
		orders:         make(map[string]*ActiveOrder),
		pendingPurpose: make(map[string]Purpose),
	}
}

// ============================================================================
// 订单创建
// ============================================================================

// CreateOrders 批量创建订单
//
// 流程:
//  1. 调用 SDK Trading.CreateOrders API
//  2. 根据 API 响应创建 ActiveOrder 并跟踪
//  3. 记录 pendingPurpose，等待 WS PLACEMENT 确认
//
// 参数:
//   - ctx: 上下文
//   - reqs: 订单请求列表
//   - purpose: 订单用途 (grid 或 hedge)
//
// 返回:
//   - 创建成功的订单列表
//   - 错误信息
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
		m.recordPendingPurpose(resp.OrderID, purpose)
		active = append(active, order)
	}
	return active, nil
}

// CreateOrdersWithRetry 带重试的批量创建订单
//
// 参数:
//   - ctx: 上下文
//   - reqs: 订单请求列表
//   - purpose: 订单用途
//   - attempts: 最大尝试次数
//
// 重试策略: 指数退避，起始 200ms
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

// ============================================================================
// 订单取消
// ============================================================================

// CancelOrders 批量取消订单
//
// 参数:
//   - ctx: 上下文
//   - orderIDs: 要取消的订单 ID 列表
//
// 返回:
//   - 取消响应 (包含成功和失败的订单)
//   - 错误信息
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

// CancelAllOrders 取消所有跟踪的活跃订单
func (m *Manager) CancelAllOrders(ctx context.Context) (*trading.CancelResponse, error) {
	orderIDs := CollectOrderIDs(m.ActiveOrders())
	if len(orderIDs) == 0 {
		return nil, nil
	}
	return m.CancelOrders(ctx, orderIDs)
}

// ============================================================================
// 状态管理
// ============================================================================

// Reset 重置订单管理器
//
// 清除所有跟踪的订单和待确认 purpose
// 使用场景: 市场轮换时清理旧数据
func (m *Manager) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orders = make(map[string]*ActiveOrder)
	m.pendingPurpose = make(map[string]Purpose)
}

// ============================================================================
// 查询方法
// ============================================================================

// ActiveOrders 获取所有活跃订单
func (m *Manager) ActiveOrders() []*ActiveOrder {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]*ActiveOrder, 0, len(m.orders))
	for _, order := range m.orders {
		result = append(result, order)
	}
	return result
}

// ActiveOrdersByPurpose 按用途筛选活跃订单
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

// ActiveOrdersByTokenAndPurpose 按 token 和用途筛选活跃订单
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

// CollectOrderIDs 从订单列表提取订单 ID
func CollectOrderIDs(orders []*ActiveOrder) []string {
	ids := make([]string, 0, len(orders))
	for _, order := range orders {
		if order.OrderID != "" {
			ids = append(ids, order.OrderID)
		}
	}
	return ids
}

// GetOrderPurpose 获取订单的用途
//
// 返回值:
//   - purpose: 订单用途 (PurposeGrid 或 PurposeHedge)
//   - exists: 订单是否存在
func (m *Manager) GetOrderPurpose(orderID string) (Purpose, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if order, ok := m.orders[orderID]; ok {
		return order.Purpose, true
	}
	return "", false
}

// ============================================================================
// WebSocket 事件处理
// ============================================================================

// HandleOrderEvent 处理 WebSocket 订单事件
//
// 事件类型:
//   - PLACEMENT: 订单创建确认，更新状态为 LIVE
//   - UPDATE: 订单状态更新 (部分成交/完全成交)
//   - CANCELLATION: 订单取消
//
// 参数:
//   - orderID: 订单 ID
//   - eventType: 事件类型
//   - originalSize: 原始下单数量
//   - sizeMatched: 累计成交数量
func (m *Manager) HandleOrderEvent(orderID string, eventType string, originalSize, sizeMatched int64) {
	switch eventType {
	case "PLACEMENT":
		m.handlePlacement(orderID)
	case "UPDATE":
		m.handleUpdate(orderID, originalSize, sizeMatched)
	case "CANCELLATION":
		m.handleCancellation(orderID)
	}
}

// handlePlacement 处理订单创建确认事件
func (m *Manager) handlePlacement(orderID string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// 检查订单是否已存在 (CreateOrders 时已记录)
	if order, ok := m.orders[orderID]; ok {
		// 更新状态为 LIVE
		order.Status = "LIVE"
		// 清理 pending purpose
		delete(m.pendingPurpose, orderID)
		return
	}

	// 如果订单不存在 (极端情况：WS 消息先于 CreateOrders 返回)
	// 忽略，CreateOrders 返回后会正常创建订单
}

// handleUpdate 处理订单更新事件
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

// ============================================================================
// 内部方法
// ============================================================================

// track 跟踪订单
func (m *Manager) track(order *ActiveOrder) {
	if order == nil || order.OrderID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orders[order.OrderID] = order
}

// recordPendingPurpose 记录待确认订单的 Purpose
func (m *Manager) recordPendingPurpose(orderID string, purpose Purpose) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pendingPurpose[orderID] = purpose
}
