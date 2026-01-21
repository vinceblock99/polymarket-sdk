package trading

import (
	"context"
	"fmt"

	"github.com/polymarket/go-sdk/pkg/common"
	"github.com/shopspring/decimal"
)

// AssetType 资产类型
type AssetType string

const (
	// AssetTypeCollateral 抵押品 (USDC)
	AssetTypeCollateral AssetType = "COLLATERAL"
	// AssetTypeConditional 条件代币
	AssetTypeConditional AssetType = "CONDITIONAL"
)

// BalanceAllowanceParams 余额查询参数
type BalanceAllowanceParams struct {
	AssetType AssetType `url:"asset_type"`
	TokenID   string    `url:"token_id,omitempty"`
}

// BalanceAllowance 余额和授权
type BalanceAllowance struct {
	Balance   decimal.Decimal `json:"balance"`
	Allowance decimal.Decimal `json:"allowance"`
}

// TickSize 价格最小变动单位
type TickSize struct {
	TickSize decimal.Decimal `json:"minimum_tick_size"`
}

// PriceInfo 价格信息
type PriceInfo struct {
	TokenID string          `json:"token_id"`
	Price   decimal.Decimal `json:"price"`
}

// GetBalanceAllowance 获取余额和授权
func (c *TradingClient) GetBalanceAllowance(ctx context.Context, params *BalanceAllowanceParams) (*BalanceAllowance, error) {
	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("GET", common.GET_BALANCE_ALLOWANCE, "")
	if err != nil {
		return nil, err
	}

	var result BalanceAllowance
	err = c.httpClient.DoWithAuthAndParams(ctx, "GET", common.GET_BALANCE_ALLOWANCE, params, nil, authHeaders, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get balance allowance: %w", err)
	}

	return &result, nil
}

// GetCollateralBalance 获取抵押品余额 (USDC)
func (c *TradingClient) GetCollateralBalance(ctx context.Context) (*BalanceAllowance, error) {
	params := &BalanceAllowanceParams{
		AssetType: AssetTypeCollateral,
	}
	return c.GetBalanceAllowance(ctx, params)
}

// GetConditionalBalance 获取条件代币余额
// Deprecated 官方接口，但是测试无效，使用 sdk.Polygon.GetTokenBalance(tokenID, proxyAddress) 替代
func (c *TradingClient) GetConditionalBalance(ctx context.Context, tokenID string) (*BalanceAllowance, error) {
	if tokenID == "" {
		return nil, fmt.Errorf("token ID is required")
	}

	params := &BalanceAllowanceParams{
		AssetType: AssetTypeConditional,
		TokenID:   tokenID,
	}
	return c.GetBalanceAllowance(ctx, params)
}

// GetTickSize 获取价格最小变动单位
func (c *TradingClient) GetTickSize(ctx context.Context, tokenID string) (*TickSize, error) {
	if tokenID == "" {
		return nil, fmt.Errorf("token ID is required")
	}

	path := "/tick-size"
	params := struct {
		TokenID string `url:"token_id"`
	}{
		TokenID: tokenID,
	}

	var result TickSize
	err := c.httpClient.Get(ctx, path, params, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get tick size: %w", err)
	}

	return &result, nil
}

// GetNegRisk 获取市场 NegRisk 标识
func (c *TradingClient) GetNegRisk(ctx context.Context, tokenID string) (bool, error) {
	if tokenID == "" {
		return false, fmt.Errorf("token ID is required")
	}

	path := "/neg-risk"
	params := struct {
		TokenID string `url:"token_id"`
	}{
		TokenID: tokenID,
	}

	var result struct {
		NegRisk bool `json:"neg_risk"`
	}
	err := c.httpClient.Get(ctx, path, params, &result)
	if err != nil {
		return false, fmt.Errorf("failed to get neg risk: %w", err)
	}

	return result.NegRisk, nil
}

// GetFeeRateBps 获取市场手续费率（基点）
func (c *TradingClient) GetFeeRateBps(ctx context.Context, tokenID string) (int, error) {
	if tokenID == "" {
		return 0, fmt.Errorf("token ID is required")
	}

	if err := c.ensureCredentials(ctx); err != nil {
		return 0, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	params := struct {
		TokenID string `url:"token_id"`
	}{
		TokenID: tokenID,
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("GET", common.GET_FEE_RATE, "")
	if err != nil {
		return 0, err
	}

	var result struct {
		BaseFee int `json:"base_fee"`
	}
	err = c.httpClient.DoWithAuthAndParams(ctx, "GET", common.GET_FEE_RATE, params, nil, authHeaders, &result)
	if err != nil {
		return 0, fmt.Errorf("failed to get fee rate: %w", err)
	}

	return result.BaseFee, nil
}

// GetPrice 获取当前价格
// side: BUY 或 SELL，用于获取最佳买价或卖价
func (c *TradingClient) GetPrice(ctx context.Context, tokenID string, side OrderSide) (*PriceInfo, error) {
	if tokenID == "" {
		return nil, fmt.Errorf("token ID is required")
	}
	if side != OrderSideBuy && side != OrderSideSell {
		return nil, fmt.Errorf("side must be BUY or SELL")
	}

	path := "/price"
	params := struct {
		TokenID string `url:"token_id"`
		Side    string `url:"side"`
	}{
		TokenID: tokenID,
		Side:    string(side),
	}

	var result PriceInfo
	err := c.httpClient.Get(ctx, path, params, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get price: %w", err)
	}

	return &result, nil
}

// GetPrices 批量获取价格
// 默认获取买价 (BUY side)
func (c *TradingClient) GetPrices(ctx context.Context, tokenIDs []string) ([]*PriceInfo, error) {
	if len(tokenIDs) == 0 {
		return nil, nil
	}

	results := make([]*PriceInfo, 0, len(tokenIDs))
	for _, tokenID := range tokenIDs {
		price, err := c.GetPrice(ctx, tokenID, OrderSideBuy)
		if err != nil {
			return nil, fmt.Errorf("failed to get price for %s: %w", tokenID, err)
		}
		results = append(results, price)
	}

	return results, nil
}
