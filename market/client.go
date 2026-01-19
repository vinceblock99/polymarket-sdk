package market

import (
	"context"
	"fmt"
	"time"

	"github.com/polymarket/go-sdk/common"
)

// MarketClient Gamma Market API 客户端
type MarketClient struct {
	httpClient *common.HTTPClient
	config     *Config
}

// Ensure interface compliance
var _ MarketAPI = (*MarketClient)(nil)

// Config Gamma 客户端配置
type Config struct {
	Endpoint     string        // API 端点
	Timeout      time.Duration // 请求超时
	MaxRetries   int           // 最大重试次数
	RetryDelayMs int           // 重试间隔（毫秒）
}

// DefaultConfig 默认配置
func DefaultConfig() *Config {
	return &Config{
		Endpoint:     "https://gamma-api.polymarket.com",
		Timeout:      30 * time.Second,
		MaxRetries:   3,
		RetryDelayMs: 1000,
	}
}

// NewMarketClient 创建 Gamma Market 客户端
func NewMarketClient(config *Config) *MarketClient {
	if config == nil {
		config = DefaultConfig()
	}

	httpConfig := &common.HTTPClientConfig{
		BaseURL:      config.Endpoint,
		Timeout:      config.Timeout,
		MaxRetries:   config.MaxRetries,
		RetryDelayMs: config.RetryDelayMs,
	}

	return &MarketClient{
		httpClient: common.NewHTTPClient(httpConfig),
		config:     config,
	}
}

// Close 关闭客户端
func (c *MarketClient) Close() {
	// HTTP 客户端无需显式关闭
}

// GetConfig 获取配置
func (c *MarketClient) GetConfig() *Config {
	return c.config
}

// GetMarkets 获取市场列表
func (c *MarketClient) GetMarkets(ctx context.Context, params *MarketListParams) (*MarketListResponse, error) {
	if params == nil {
		params = &MarketListParams{}
	}

	var result []Market
	err := c.httpClient.Get(ctx, "/markets", params, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get markets: %w", err)
	}

	return &MarketListResponse{
		Data:  result,
		Count: len(result),
	}, nil
}

// GetAllMarkets 获取所有市场（自动分页）
func (c *MarketClient) GetAllMarkets(ctx context.Context, params *MarketListParams) ([]Market, error) {
	if params == nil {
		params = &MarketListParams{}
	}

	if params.Limit == 0 {
		params.Limit = 100
	}

	var allMarkets []Market
	offset := 0

	for {
		params.Offset = offset
		resp, err := c.GetMarkets(ctx, params)
		if err != nil {
			return allMarkets, err
		}

		if len(resp.Data) == 0 {
			break
		}

		allMarkets = append(allMarkets, resp.Data...)

		if len(resp.Data) < params.Limit {
			break
		}

		offset += params.Limit

		// 安全限制：最多获取 10000 个市场
		if len(allMarkets) >= 10000 {
			break
		}
	}

	return allMarkets, nil
}

// GetMarket 获取单个市场
func (c *MarketClient) GetMarket(ctx context.Context, marketID string) (*Market, error) {
	if marketID == "" {
		return nil, fmt.Errorf("market ID is required")
	}

	var result Market
	err := c.httpClient.Get(ctx, "/markets/"+marketID, nil, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get market %s: %w", marketID, err)
	}

	return &result, nil
}

// GetMarketBySlug 通过 slug 获取市场
func (c *MarketClient) GetMarketBySlug(ctx context.Context, slug string) (*Market, error) {
	if slug == "" {
		return nil, fmt.Errorf("slug is required")
	}

	var result Market
	err := c.httpClient.Get(ctx, "/markets/slug/"+slug, nil, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get market by slug %s: %w", slug, err)
	}

	return &result, nil
}

// GetMarketByConditionID 通过 conditionID 获取市场
func (c *MarketClient) GetMarketByConditionID(ctx context.Context, conditionID string) (*Market, error) {
	if conditionID == "" {
		return nil, fmt.Errorf("condition ID is required")
	}

	params := &MarketListParams{
		Limit: 1,
	}

	var result []Market
	err := c.httpClient.Get(ctx, "/markets", params, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get market by condition ID %s: %w", conditionID, err)
	}

	// 遍历查找匹配的 conditionID
	for _, m := range result {
		if m.ConditionID == conditionID {
			return &m, nil
		}
	}

	return nil, fmt.Errorf("market with condition ID %s not found", conditionID)
}

// GetActiveMarkets 获取活跃市场
func (c *MarketClient) GetActiveMarkets(ctx context.Context, limit int) ([]Market, error) {
	if limit <= 0 {
		limit = 100
	}

	params := &MarketListParams{
		Limit:  limit,
		Active: BoolPtr(true),
		Closed: BoolPtr(false),
		Order:  "volume",
	}

	resp, err := c.GetMarkets(ctx, params)
	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// GetFeaturedMarkets 获取精选市场
func (c *MarketClient) GetFeaturedMarkets(ctx context.Context, limit int) ([]Market, error) {
	if limit <= 0 {
		limit = 20
	}

	params := &MarketListParams{
		Limit:    limit,
		Featured: BoolPtr(true),
		Active:   BoolPtr(true),
	}

	resp, err := c.GetMarkets(ctx, params)
	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// GetNegRiskMarkets 获取 NegRisk 市场
func (c *MarketClient) GetNegRiskMarkets(ctx context.Context, limit int) ([]Market, error) {
	if limit <= 0 {
		limit = 100
	}

	params := &MarketListParams{
		Limit:   limit,
		NegRisk: BoolPtr(true),
		Active:  BoolPtr(true),
	}

	resp, err := c.GetMarkets(ctx, params)
	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// SearchMarkets 搜索市场
func (c *MarketClient) SearchMarkets(ctx context.Context, query string, limit int) ([]Market, error) {
	if query == "" {
		return nil, fmt.Errorf("search query is required")
	}

	if limit <= 0 {
		limit = 50
	}

	params := &MarketListParams{
		Limit:     limit,
		TextQuery: query,
		Active:    BoolPtr(true),
	}

	resp, err := c.GetMarkets(ctx, params)
	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// GetMarketsByCategory 按分类获取市场
func (c *MarketClient) GetMarketsByCategory(ctx context.Context, category string, limit int) ([]Market, error) {
	if category == "" {
		return nil, fmt.Errorf("category is required")
	}

	if limit <= 0 {
		limit = 100
	}

	params := &MarketListParams{
		Limit:    limit,
		Category: category,
		Active:   BoolPtr(true),
	}

	resp, err := c.GetMarkets(ctx, params)
	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// GetMarketsByTag 按标签获取市场
func (c *MarketClient) GetMarketsByTag(ctx context.Context, tagSlug string, limit int) ([]Market, error) {
	if tagSlug == "" {
		return nil, fmt.Errorf("tag slug is required")
	}

	if limit <= 0 {
		limit = 100
	}

	params := &MarketListParams{
		Limit:   limit,
		TagSlug: tagSlug,
		Active:  BoolPtr(true),
	}

	resp, err := c.GetMarkets(ctx, params)
	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// GetTopVolumeMarkets 获取交易量最高的市场
func (c *MarketClient) GetTopVolumeMarkets(ctx context.Context, limit int) ([]Market, error) {
	if limit <= 0 {
		limit = 20
	}

	params := &MarketListParams{
		Limit:  limit,
		Active: BoolPtr(true),
		Order:  "volume",
	}

	resp, err := c.GetMarkets(ctx, params)
	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}

// GetEndingSoonMarkets 获取即将结束的市场
func (c *MarketClient) GetEndingSoonMarkets(ctx context.Context, limit int) ([]Market, error) {
	if limit <= 0 {
		limit = 20
	}

	params := &MarketListParams{
		Limit:     limit,
		Active:    BoolPtr(true),
		Order:     "end_date_min",
		Ascending: true,
	}

	resp, err := c.GetMarkets(ctx, params)
	if err != nil {
		return nil, err
	}

	return resp.Data, nil
}
