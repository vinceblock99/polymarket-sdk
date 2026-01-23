package strategy

import (
	"context"
	"fmt"
	"time"

	"github.com/ethereum/go-ethereum/common"
	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/config"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/marketinfo"
	"github.com/polymarket/go-sdk/apps/makerladder/internal/order"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/pkg/logger"
	"github.com/shopspring/decimal"
)

// OpeningManager 开盘管理器
// 负责在市场开盘时下达网格订单
type OpeningManager struct {
	cfg      *config.GridConfig
	market   *marketinfo.MarketInfo
	orderMgr *order.Manager
	sdk      *polymarket.SDK
	// builder.address as funder and proxyAddress
	funder       string
	proxyAddress common.Address

	startTime  time.Time
	openWindow time.Duration
	attempted  bool // 是否已尝试下单 (无论成功失败)
}

func NewOpeningManager(cfg *config.GridConfig, market *marketinfo.MarketInfo, orderMgr *order.Manager, sdk *polymarket.SDK, openWindow time.Duration, funder string) *OpeningManager {
	var proxyAddr common.Address
	if funder != "" {
		proxyAddr = common.HexToAddress(funder)
	}
	return &OpeningManager{
		cfg:          cfg,
		market:       market,
		orderMgr:     orderMgr,
		sdk:          sdk,
		funder:       funder,
		proxyAddress: proxyAddr,
		openWindow:   openWindow,
	}
}

// PlaceGrid 下达网格订单
//
// 流程:
//  1. 检查 SDK 和配置
//  2. 计算所需保证金并检查余额
//  3. 生成 UP/DOWN 双边阶梯订单
//  4. 检查价差安全性
//  5. 填充订单参数并下单
func (m *OpeningManager) PlaceGrid(ctx context.Context) (int, error) {
	// 标记已尝试，用于 IsWindowExpired 判断
	m.attempted = true
	m.startTime = time.Now()

	if m.sdk == nil {
		return 0, fmt.Errorf("sdk is not initialized")
	}
	if len(m.cfg.LadderLevels) == 0 {
		return 0, fmt.Errorf("ladder levels are empty")
	}

	required, err := m.requiredCollateral()
	if err != nil {
		return 0, err
	}

	// Check Proxy Wallet USDC balance (orders are placed through Proxy Wallet)
	if m.proxyAddress == (common.Address{}) {
		return 0, fmt.Errorf("proxy wallet address is not configured (builder.address required)")
	}
	if m.sdk.Polygon == nil {
		return 0, fmt.Errorf("polygon client is not available for balance check")
	}
	balanceWei, err := m.sdk.Polygon.GetUSDCBalance(m.proxyAddress)
	if err != nil {
		return 0, fmt.Errorf("get proxy wallet balance: %w", err)
	}
	// USDC has 6 decimals, convert to decimal for comparison
	balance := decimal.NewFromBigInt(balanceWei, -6)
	if balance.LessThan(required) {
		return 0, fmt.Errorf("insufficient balance: need %s, have %s USDC", required.String(), balance.String())
	}

	upOrders := order.GenerateLadderOrders(m.cfg.LadderLevels, trading.OrderSideBuy, m.market.UpTokenID)
	downOrders := order.GenerateLadderOrders(m.cfg.LadderLevels, trading.OrderSideBuy, m.market.DownTokenID)

	if err := m.checkSpreadSafety(upOrders, downOrders); err != nil {
		return 0, err
	}

	if err := m.enrichOrderParams(ctx, upOrders, m.market.UpTokenID); err != nil {
		return 0, err
	}
	if err := m.enrichOrderParams(ctx, downOrders, m.market.DownTokenID); err != nil {
		return 0, err
	}

	allOrders := append(upOrders, downOrders...)
	_, err = m.orderMgr.CreateOrdersWithRetry(ctx, allOrders, order.PurposeGrid, 3)
	if err != nil {
		return 0, err
	}

	// 下单成功后输出每个订单的详细信息
	for _, req := range upOrders {
		logger.Info("[opening] UP order placed", "side", req.Side, "price", req.Price.String(), "size", req.Size)
	}
	for _, req := range downOrders {
		logger.Info("[opening] DOWN order placed", "side", req.Side, "price", req.Price.String(), "size", req.Size)
	}

	logger.Info("[opening] grid placed", "up_orders", len(upOrders), "down_orders", len(downOrders))
	return len(allOrders), nil
}

// IsWindowExpired 检查开盘窗口是否已过期
// 无论下单成功或失败，只要已尝试且超过窗口时间，就返回 true
func (m *OpeningManager) IsWindowExpired() bool {
	if !m.attempted {
		return false
	}
	return time.Since(m.startTime) >= m.openWindow
}

// checkSpreadSafety 检查价差安全性
// 确保 UP 价格 + DOWN 价格 ≤ 1 - initialSpread
// 这保证了即使双边同时成交，也不会超过 1 美元的成本
func (m *OpeningManager) checkSpreadSafety(upOrders, downOrders []*trading.CreateOrderRequest) error {
	if len(upOrders) != len(downOrders) {
		return fmt.Errorf("ladder size mismatch")
	}
	maxSum := decimal.NewFromFloat(1.0 - m.cfg.InitialSpread)
	for i := range upOrders {
		if upOrders[i].Price.Add(downOrders[i].Price).GreaterThan(maxSum) {
			return fmt.Errorf("spread violation at level %d", i)
		}
	}
	return nil
}

// requiredCollateral 计算所需保证金
// 返回 UP + DOWN 双边订单所需的 USDC 总额
func (m *OpeningManager) requiredCollateral() (decimal.Decimal, error) {
	total := decimal.Zero
	for _, level := range m.cfg.LadderLevels {
		price := decimal.NewFromFloat(level.Price)
		size := decimal.NewFromInt(level.Size)
		total = total.Add(price.Mul(size))
	}
	// Up + Down sides
	return total.Mul(decimal.NewFromInt(2)), nil
}

// enrichOrderParams 填充订单参数 (tickSize, feeRate, negRisk, funder)
func (m *OpeningManager) enrichOrderParams(ctx context.Context, orders []*trading.CreateOrderRequest, tokenID string) error {
	tick, err := m.sdk.Trading.GetTickSize(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get tick size: %w", err)
	}
	feeRate, err := m.sdk.Trading.GetFeeRateBps(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get fee rate: %w", err)
	}
	negRisk, err := m.sdk.Trading.GetNegRisk(ctx, tokenID)
	if err != nil {
		return fmt.Errorf("get neg risk: %w", err)
	}

	for _, req := range orders {
		req.FeeRateBps = feeRate
		req.TickSize = tick.TickSize
		req.IsNegRisk = negRisk
		if m.funder != "" {
			req.Funder = m.funder
		}
	}
	return nil
}
