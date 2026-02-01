package websocket

import (
	"errors"
	"fmt"
	"sync"

	"github.com/shopspring/decimal"
)

var (
	ErrNotInitialized = errors.New("orderbook not initialized")
	ErrTokenNotFound  = errors.New("token not found")
	ErrNoData         = errors.New("no data available")
	ErrAlreadyStarted = errors.New("client already started")
)

// MarketClient Market Channel 订单簿客户端，实现对外接口
type MarketClient struct {
	mu      sync.RWMutex
	manager *marketManager
	config  *Config
	started bool
}

// 确保实现接口
var _ MarketClientAPI = (*MarketClient)(nil)

// NewMarketClient 创建新的订单簿客户端
func NewMarketClient(config *Config) *MarketClient {
	if config == nil {
		config = DefaultConfig()
	}

	return &MarketClient{
		config: config,
	}
}

// Subscribe 订阅token列表
// 使用方式：Subscribe([]string{"token_id_1", "token_id_2"})
func (s *MarketClient) Subscribe(tokenIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.started {
		return ErrAlreadyStarted
	}

	if len(tokenIDs) == 0 {
		return errors.New("tokenIDs cannot be empty")
	}

	s.manager = newMarketManager(s.config)
	if err := s.manager.Subscribe(tokenIDs); err != nil {
		s.manager = nil
		return err
	}

	s.started = true
	return nil
}

// Updates 获取更新通知channel
func (s *MarketClient) Updates() <-chan OrderBookUpdate {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.manager == nil {
		return nil
	}
	return s.manager.Updates()
}

// Resubscribe 重新订阅新的 token 列表
// 可用于切换到新市场而无需重建客户端
func (s *MarketClient) Resubscribe(tokenIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.started || s.manager == nil {
		return errors.New("client not started, call Subscribe first")
	}

	if len(tokenIDs) == 0 {
		return errors.New("tokenIDs cannot be empty")
	}

	return s.manager.Resubscribe(tokenIDs)
}

// Close 关闭SDK
func (s *MarketClient) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.manager != nil {
		s.manager.Close()
		s.manager = nil
	}
	s.started = false
}

// IsInitialized 检查指定token的订单簿是否已初始化
func (s *MarketClient) IsInitialized(tokenID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.manager == nil {
		return false
	}
	return s.manager.IsInitialized(tokenID)
}

// IsAllInitialized 检查所有订单簿是否都已初始化
func (s *MarketClient) IsAllInitialized() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.manager == nil {
		return false
	}
	return s.manager.IsAllInitialized()
}

// IsHealthy 检查客户端是否健康
// 健康条件：已启动、所有连接处于 Active 状态、所有订单簿已初始化
func (s *MarketClient) IsHealthy() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.started || s.manager == nil {
		return false
	}

	// 检查所有连接是否 Active
	status := s.manager.GetConnectionStatus()
	for _, state := range status {
		if state != StateActive {
			return false
		}
	}

	// 检查所有订单簿是否初始化
	return s.manager.IsAllInitialized()
}

// GetConnectionStatus 获取连接状态
func (s *MarketClient) GetConnectionStatus() map[string]ConnectionState {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.manager == nil {
		return nil
	}
	return s.manager.GetConnectionStatus()
}

// getOrderBook 获取订单簿（内部方法，调用者需持有读锁）
func (s *MarketClient) getOrderBookLocked(tokenID string) (*OrderBook, error) {
	if s.manager == nil {
		return nil, errors.New("sdk not initialized, call Subscribe first")
	}

	ob := s.manager.GetOrderBook(tokenID)
	if ob == nil {
		return nil, fmt.Errorf("%w: %s", ErrTokenNotFound, tokenID)
	}

	return ob, nil
}

// GetBestBid 获取最优买价（买一价，包括量）
func (s *MarketClient) GetBestBid(tokenID string) (*BestPrice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, err
	}

	// GetBestBid 内部会检查 initialized，并在同一个锁内返回数据
	result := ob.GetBestBid()
	if result == nil {
		return nil, ErrNoData
	}

	return result, nil
}

// GetBestAsk 获取最优卖价（卖一价，包括量）
func (s *MarketClient) GetBestAsk(tokenID string) (*BestPrice, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, err
	}

	result := ob.GetBestAsk()
	if result == nil {
		return nil, ErrNoData
	}

	return result, nil
}

// GetBBO 获取最优买卖价
func (s *MarketClient) GetBBO(tokenID string) (*BBO, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, err
	}

	result := ob.GetBBO()
	if result == nil {
		return nil, ErrNotInitialized
	}

	return result, nil
}

// GetMidPrice 获取中间价
func (s *MarketClient) GetMidPrice(tokenID string) (decimal.Decimal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return decimal.Zero, err
	}

	result := ob.GetMidPrice()
	if result == nil {
		return decimal.Zero, ErrNoData
	}

	return *result, nil
}

// GetSpread 获取价差
func (s *MarketClient) GetSpread(tokenID string) (decimal.Decimal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return decimal.Zero, err
	}

	result := ob.GetSpread()
	if result == nil {
		return decimal.Zero, ErrNoData
	}

	return *result, nil
}

// GetDepth 获取指定深度的订单簿
func (s *MarketClient) GetDepth(tokenID string, depth int) (bids []OrderSummary, asks []OrderSummary, err error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, nil, err
	}

	bids, asks = ob.GetDepth(depth)
	if bids == nil && asks == nil {
		return nil, nil, ErrNotInitialized
	}

	return bids, asks, nil
}

// GetTotalBidSize 获取买单总量
func (s *MarketClient) GetTotalBidSize(tokenID string) (decimal.Decimal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return decimal.Zero, err
	}

	if !ob.IsInitialized() {
		return decimal.Zero, ErrNotInitialized
	}

	return ob.GetTotalBidSize(), nil
}

// GetTotalAskSize 获取卖单总量
func (s *MarketClient) GetTotalAskSize(tokenID string) (decimal.Decimal, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return decimal.Zero, err
	}

	if !ob.IsInitialized() {
		return decimal.Zero, ErrNotInitialized
	}

	return ob.GetTotalAskSize(), nil
}

// GetAllAsks 获取所有卖单（按价格升序）
func (s *MarketClient) GetAllAsks(tokenID string) ([]OrderSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, err
	}

	result := ob.GetAllAsks()
	if result == nil {
		return nil, ErrNotInitialized
	}

	return result, nil
}

// GetAllBids 获取所有买单（按价格降序）
func (s *MarketClient) GetAllBids(tokenID string) ([]OrderSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, err
	}

	result := ob.GetAllBids()
	if result == nil {
		return nil, ErrNotInitialized
	}

	return result, nil
}

// ScanAsksBelow 扫描价格低于等于 maxPrice 的所有卖单
// 返回可成交的订单列表 + 总数量 + 加权平均价格
func (s *MarketClient) ScanAsksBelow(tokenID string, maxPrice decimal.Decimal) (*ScanResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, err
	}

	result := ob.ScanAsksBelow(maxPrice)
	if result == nil {
		return nil, ErrNotInitialized
	}

	return result, nil
}

// ScanBidsAbove 扫描价格高于等于 minPrice 的所有买单
// 返回可成交的订单列表 + 总数量 + 加权平均价格
func (s *MarketClient) ScanBidsAbove(tokenID string, minPrice decimal.Decimal) (*ScanResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, err
	}

	result := ob.ScanBidsAbove(minPrice)
	if result == nil {
		return nil, ErrNotInitialized
	}

	return result, nil
}

// GetOrderBookTimestamp 获取订单簿最后更新时间戳
func (s *MarketClient) GetOrderBookTimestamp(tokenID string) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return 0, err
	}

	if !ob.IsInitialized() {
		return 0, ErrNotInitialized
	}

	return ob.Timestamp(), nil
}

// GetOrderBookHash 获取订单簿hash
func (s *MarketClient) GetOrderBookHash(tokenID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return "", err
	}

	if !ob.IsInitialized() {
		return "", ErrNotInitialized
	}

	return ob.Hash(), nil
}

// SimulateBuyAsks 模拟买入卖单（吃单）
// 根据所需数量，从最优卖价开始累加，计算加权平均成交价格
// requiredSize: 需要买入的数量
// 返回: 成交结果，包含加权平均价格和是否能完全成交
func (s *MarketClient) SimulateBuyAsks(tokenID string, requiredSize decimal.Decimal) (*FillResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ob, err := s.getOrderBookLocked(tokenID)
	if err != nil {
		return nil, err
	}

	result := ob.SimulateBuyAsks(requiredSize)
	if result == nil {
		return nil, ErrNotInitialized
	}

	return result, nil
}
