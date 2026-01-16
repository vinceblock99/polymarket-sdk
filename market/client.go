package market

import (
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
