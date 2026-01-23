package market

import (
	"context"
	"time"
)

// MarketAPI 定义市场查询客户端接口
type MarketAPI interface {
	// 基础配置
	GetConfig() *Config
	Close()

	// 列表/分页
	GetMarkets(ctx context.Context, params *MarketListParams) (*MarketListResponse, error)
	GetAllMarkets(ctx context.Context, params *MarketListParams) ([]Market, error)

	// 单个市场
	GetMarket(ctx context.Context, marketID string) (*Market, error)
	GetMarketBySlug(ctx context.Context, slug string) (*Market, error)
	GetMarketByConditionID(ctx context.Context, conditionID string) (*Market, error)

	// 预设筛选
	GetActiveMarkets(ctx context.Context, limit int) ([]Market, error)
	GetFeaturedMarkets(ctx context.Context, limit int) ([]Market, error)
	GetNegRiskMarkets(ctx context.Context, limit int) ([]Market, error)

	// 分类/标签/搜索
	GetMarketsByTag(ctx context.Context, tagSlug string, limit int) ([]Market, error)
	GetMarketsByCategory(ctx context.Context, category string, limit int) ([]Market, error)
	SearchMarkets(ctx context.Context, query string, limit int) ([]Market, error)
	GetTopVolumeMarkets(ctx context.Context, limit int) ([]Market, error)
	GetEndingSoonMarkets(ctx context.Context, limit int) ([]Market, error)
}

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

// MarketListParams 市场列表查询参数
type MarketListParams struct {
	Limit      int    `url:"limit,omitempty"`
	Offset     int    `url:"offset,omitempty"`
	NextCursor string `url:"next_cursor,omitempty"`

	// 筛选条件
	Active   *bool `url:"active,omitempty"`
	Closed   *bool `url:"closed,omitempty"`
	Archived *bool `url:"archived,omitempty"`
	New      *bool `url:"new,omitempty"`
	Featured *bool `url:"featured,omitempty"`
	NegRisk  *bool `url:"neg_risk,omitempty"`

	// 分类筛选
	Slug     string `url:"slug,omitempty"`     // 市场 slug
	TagSlug  string `url:"tag_slug,omitempty"` // 标签 slug
	Category string `url:"category,omitempty"`

	// 排序
	Order     string `url:"order,omitempty"` // volume, liquidity, end_date_min, created_at
	Ascending bool   `url:"ascending,omitempty"`

	// 时间筛选
	StartDateMin string `url:"start_date_min,omitempty"`
	StartDateMax string `url:"start_date_max,omitempty"`
	EndDateMin   string `url:"end_date_min,omitempty"`
	EndDateMax   string `url:"end_date_max,omitempty"`

	// 搜索
	TextQuery string `url:"text_query,omitempty"` // 文本搜索
}

// MarketListResponse 市场列表响应
type MarketListResponse struct {
	Data       []Market `json:"data,omitempty"`
	NextCursor string   `json:"next_cursor,omitempty"`
	Limit      int      `json:"limit,omitempty"`
	Count      int      `json:"count,omitempty"`
}
