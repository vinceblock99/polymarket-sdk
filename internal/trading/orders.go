package trading

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/polymarket/go-sdk/pkg/common"
	"github.com/shopspring/decimal"
)

// CreateOrder 创建订单
func (c *TradingClient) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*PostOrderResponse, error) {
	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	if err := c.prepareOrderRequest(ctx, req); err != nil {
		return nil, err
	}

	// 创建已签名订单
	signedOrder, err := c.orderSigner.CreateSignedOrder(req)
	if err != nil {
		return nil, fmt.Errorf("failed to create signed order: %w", err)
	}

	// 构建提交请求
	// 注意：owner 字段为 API Key（官方文档要求）
	postReq := &PostOrderRequest{
		Order:     signedOrder,
		Owner:     c.credentials.APIKey,
		OrderType: req.Type,
		PostOnly:  req.PostOnly,
	}

	// 序列化请求体
	bodyBytes, err := json.Marshal(postReq)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("POST", common.POST_ORDER, string(bodyBytes))
	if err != nil {
		return nil, err
	}

	// 发送请求
	var result PostOrderResponse
	err = c.httpClient.DoWithAuth(ctx, "POST", common.POST_ORDER, postReq, authHeaders, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to create order: %w", err)
	}

	return &result, nil
}

// CreateOrders 批量创建订单
func (c *TradingClient) CreateOrders(ctx context.Context, reqs []*CreateOrderRequest) ([]*PostOrderResponse, error) {
	if len(reqs) == 0 {
		return nil, nil
	}

	if len(reqs) > 15 {
		return nil, fmt.Errorf("maximum 15 orders per batch, got %d", len(reqs))
	}

	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	// 创建已签名订单
	postReqs := make([]*PostOrderRequest, 0, len(reqs))
	for _, req := range reqs {
		if err := c.prepareOrderRequest(ctx, req); err != nil {
			return nil, err
		}

		signedOrder, err := c.orderSigner.CreateSignedOrder(req)
		if err != nil {
			return nil, fmt.Errorf("failed to create signed order: %w", err)
		}

		postReqs = append(postReqs, &PostOrderRequest{
			Order:     signedOrder,
			Owner:     c.credentials.APIKey,
			OrderType: req.Type,
			PostOnly:  req.PostOnly,
		})
	}

	// 序列化请求体
	bodyBytes, err := json.Marshal(postReqs)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("POST", common.POST_ORDERS, string(bodyBytes))
	if err != nil {
		return nil, err
	}

	// 发送请求
	var results []*PostOrderResponse
	err = c.httpClient.DoWithAuth(ctx, "POST", common.POST_ORDERS, postReqs, authHeaders, &results)
	if err != nil {
		return nil, fmt.Errorf("failed to create orders: %w", err)
	}

	return results, nil
}

func (c *TradingClient) prepareOrderRequest(ctx context.Context, req *CreateOrderRequest) error {
	if req == nil {
		return fmt.Errorf("order request is required")
	}
	if req.TokenID == "" {
		return fmt.Errorf("token ID is required")
	}
	if req.Price.LessThanOrEqual(decimal.Zero) {
		return fmt.Errorf("price must be greater than 0")
	}
	if req.Size.LessThanOrEqual(decimal.Zero) {
		return fmt.Errorf("size must be greater than 0")
	}

	// 设置默认订单类型
	if req.Type == "" {
		req.Type = OrderTypeGTC
	}

	// PostOnly 验证：只能与 GTC/GTD 一起使用，不能与 FOK/FAK 一起使用
	if req.PostOnly {
		if req.Type == OrderTypeFOK || req.Type == OrderTypeFAK {
			return fmt.Errorf("PostOnly cannot be used with %s order type, only GTC/GTD are allowed", req.Type)
		}
	}

	if req.TickSize.LessThanOrEqual(decimal.Zero) {
		tickSize, err := c.GetTickSize(ctx, req.TokenID)
		if err != nil {
			return err
		}
		req.TickSize = tickSize.TickSize
	}

	if req.FeeRateBps == 0 {
		feeRate, err := c.GetFeeRateBps(ctx, req.TokenID)
		if err != nil {
			return err
		}
		req.FeeRateBps = feeRate
	}

	if req.Funder == "" && c.config.FunderAddress != "" {
		req.Funder = c.config.FunderAddress
	}

	if !priceValid(req.Price, req.TickSize) {
		return fmt.Errorf("invalid price %s for tick size %s", req.Price, req.TickSize)
	}

	return nil
}

func priceValid(price, tickSize decimal.Decimal) bool {
	if tickSize.LessThanOrEqual(decimal.Zero) {
		return true
	}

	minPrice := tickSize
	maxPrice := decimal.NewFromInt(1).Sub(tickSize)
	return price.GreaterThanOrEqual(minPrice) && price.LessThanOrEqual(maxPrice)
}

// GetOrder 查询订单
func (c *TradingClient) GetOrder(ctx context.Context, orderID string) (*OrderQuery, error) {
	if orderID == "" {
		return nil, fmt.Errorf("order ID is required")
	}

	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	path := common.GET_ORDER + orderID

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("GET", path, "")
	if err != nil {
		return nil, err
	}

	var result OrderQuery
	err = c.httpClient.DoWithAuthAndParams(ctx, "GET", path, nil, nil, authHeaders, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get order: %w", err)
	}

	return &result, nil
}

// GetOrders 查询活跃订单（支持分页）
// 如果不设置 NextCursor，默认从第一页开始
func (c *TradingClient) GetOrders(ctx context.Context, params *OrdersQueryParams) ([]*OrderQuery, error) {
	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	if params == nil {
		params = &OrdersQueryParams{
			NextCursor: "MA==", // 默认起始游标
		}
	} else if params.NextCursor == "" {
		params.NextCursor = "MA==" // 默认起始游标
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("GET", common.ORDERS, "")
	if err != nil {
		return nil, err
	}

	var response OrdersQueryResponse
	err = c.httpClient.DoWithAuthAndParams(ctx, "GET", common.ORDERS, params, nil, authHeaders, &response)
	if err != nil {
		return nil, fmt.Errorf("failed to get orders: %w", err)
	}

	return response.Data, nil
}

// GetOpenOrders 获取所有活跃订单
func (c *TradingClient) GetOpenOrders(ctx context.Context) ([]*OrderQuery, error) {
	return c.GetOrders(ctx, nil)
}

// CancelOrder 取消单个订单
func (c *TradingClient) CancelOrder(ctx context.Context, orderID string) (*CancelResponse, error) {
	if orderID == "" {
		return nil, fmt.Errorf("order ID is required")
	}

	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	body := &CancelOrderRequest{OrderID: orderID}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	authHeaders, err := c.getL2AuthHeaders("DELETE", common.CANCEL, string(bodyBytes))
	if err != nil {
		return nil, err
	}

	var result CancelResponse
	if err := c.httpClient.DoWithAuth(ctx, "DELETE", common.CANCEL, body, authHeaders, &result); err != nil {
		return nil, fmt.Errorf("failed to cancel order: %w", err)
	}

	return &result, nil
}

// CancelOrders 批量取消订单
func (c *TradingClient) CancelOrders(ctx context.Context, orderIDs []string) (*CancelResponse, error) {
	if len(orderIDs) == 0 {
		return nil, nil
	}

	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	bodyBytes, err := json.Marshal(orderIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("DELETE", common.CANCEL_ORDERS, string(bodyBytes))
	if err != nil {
		return nil, err
	}

	var result CancelResponse
	err = c.httpClient.DoWithAuth(ctx, "DELETE", common.CANCEL_ORDERS, orderIDs, authHeaders, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to cancel orders: %w", err)
	}

	return &result, nil
}

// CancelAllOrders 取消所有订单
func (c *TradingClient) CancelAllOrders(ctx context.Context) (*CancelResponse, error) {
	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("DELETE", common.CANCEL_ALL, "")
	if err != nil {
		return nil, err
	}

	var result CancelResponse
	err = c.httpClient.DoWithAuth(ctx, "DELETE", common.CANCEL_ALL, nil, authHeaders, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to cancel all orders: %w", err)
	}

	return &result, nil
}

// CancelOrdersByMarket 取消指定市场的所有订单
func (c *TradingClient) CancelOrdersByMarket(ctx context.Context, marketID string) (*CancelResponse, error) {
	if marketID == "" {
		return nil, fmt.Errorf("market ID is required")
	}

	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	body := &BatchCancelRequest{
		Market: marketID,
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("DELETE", common.CANCEL_MARKET_ORDERS, string(bodyBytes))
	if err != nil {
		return nil, err
	}

	var result CancelResponse
	err = c.httpClient.DoWithAuth(ctx, "DELETE", common.CANCEL_MARKET_ORDERS, body, authHeaders, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to cancel orders by market: %w", err)
	}

	return &result, nil
}

// CancelOrdersByAsset 取消指定资产的所有订单
func (c *TradingClient) CancelOrdersByAsset(ctx context.Context, assetID string) (*CancelResponse, error) {
	if assetID == "" {
		return nil, fmt.Errorf("asset ID is required")
	}

	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	body := &BatchCancelRequest{
		AssetID: assetID,
	}

	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("DELETE", common.CANCEL_MARKET_ORDERS, string(bodyBytes))
	if err != nil {
		return nil, err
	}

	var result CancelResponse
	err = c.httpClient.DoWithAuth(ctx, "DELETE", common.CANCEL_MARKET_ORDERS, body, authHeaders, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to cancel orders by asset: %w", err)
	}

	return &result, nil
}
