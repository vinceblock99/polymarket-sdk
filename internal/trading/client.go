package trading

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
	"github.com/polymarket/go-sdk/pkg/http"
)

// TradingClient CLOB trading API 客户端
type TradingClient struct {
	mu sync.RWMutex

	config     *Config
	httpClient *http.HTTPClient

	// 认证
	l1Signer    *auth.L1Signer
	l2Signer    *auth.L2Signer
	credentials *auth.Credentials

	// 订单签名
	orderSigner *OrderSigner
}

// 确保实现 Client 接口
var _ Client = (*TradingClient)(nil)

// Config CLOB 模块配置
type Config struct {
	Endpoint     string        // API 端点
	ChainID      int           // 链 ID
	Timeout      time.Duration // 请求超时
	MaxRetries   int           // 最大重试次数
	RetryDelayMs int           // 重试间隔

	// 合约地址
	ExchangeAddress        string // 标准市场交易合约
	NegRiskExchangeAddress string // NegRisk 市场交易合约
	NegRiskAdapterAddress  string // NegRisk 适配器合约
	CollateralAddress      string // 抵押品合约地址

	// Proxy wallet 下单配置
	FunderAddress string             // Proxy wallet 地址
	SignatureType auth.SignatureType // 签名类型（EOA/Magic/Browser）
}

// DefaultConfig 默认配置
func DefaultConfig() *Config {
	return &Config{
		Endpoint:               "https://clob.polymarket.com",
		ChainID:                137,
		Timeout:                30 * time.Second,
		MaxRetries:             3,
		RetryDelayMs:           1000,
		ExchangeAddress:        "0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e",
		NegRiskExchangeAddress: "0xC5d563A36AE78145C45a50134d48A1215220f80a",
		NegRiskAdapterAddress:  "0xd91E80cF2E7be2e162c6513ceD06f1dD0dA35296",
		CollateralAddress:      "0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174",
		SignatureType:          auth.SignatureTypePolyProxy,
	}
}

// NewTradingClient 创建 CLOB trading 客户端
// 初始化时一定会生成 l2Signer：如果提供 creds 则直接使用，否则自动调用 API 获取凭证
func NewTradingClient(ctx context.Context, config *Config, privateKey string, creds *auth.Credentials) (*TradingClient, error) {
	if config == nil {
		config = DefaultConfig()
	}

	l1Signer, err := auth.NewL1Signer(privateKey, config.ChainID)
	if err != nil {
		return nil, fmt.Errorf("failed to create L1 signer: %w", err)
	}

	httpConfig := &http.HTTPClientConfig{
		BaseURL:      config.Endpoint,
		Timeout:      config.Timeout,
		MaxRetries:   config.MaxRetries,
		RetryDelayMs: config.RetryDelayMs,
	}

	orderSigner := NewOrderSigner(
		l1Signer,
		config.SignatureType,
		config.ChainID,
		config.ExchangeAddress,
		config.NegRiskExchangeAddress,
		config.NegRiskAdapterAddress,
	)

	client := &TradingClient{
		config:      config,
		httpClient:  http.NewHTTPClient(httpConfig),
		l1Signer:    l1Signer,
		orderSigner: orderSigner,
	}

	// 初始化 l2Signer（必须成功）
	if creds != nil {
		// 使用提供的凭证
		client.credentials = creds
		client.l2Signer = auth.NewL2Signer(l1Signer.GetAddress(), creds)
	} else {
		// 自动获取凭证
		derivedCreds, err := client.createOrDeriveAPICredentialsInternal(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to derive API credentials: %w", err)
		}
		client.credentials = derivedCreds
		client.l2Signer = auth.NewL2Signer(l1Signer.GetAddress(), derivedCreds)
	}

	return client, nil
}

// NewTradingClientWithCredentials 创建带凭证的 CLOB trading 客户端（测试用）
// 直接使用提供的凭证，不会自动获取
func NewTradingClientWithCredentials(ctx context.Context, config *Config, privateKey string, creds *auth.Credentials) (*TradingClient, error) {
	return NewTradingClient(ctx, config, privateKey, creds)
}

// Close 关闭客户端
func (c *TradingClient) Close() {
	// HTTP 客户端无需显式关闭
}

// SetCredentials 设置凭证（测试用）
func (c *TradingClient) SetCredentials(creds *auth.Credentials) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.credentials = creds
	c.l2Signer = auth.NewL2Signer(c.l1Signer.GetAddress(), creds)
}

// createOrDeriveAPICredentialsInternal 内部方法：创建或衍生 API 凭证（不设置到 client）
func (c *TradingClient) createOrDeriveAPICredentialsInternal(ctx context.Context) (*auth.Credentials, error) {
	manager := auth.NewCredentialsManager(c.l1Signer, c.config.Endpoint)
	return manager.CreateOrDeriveAPIKeys(ctx)
}

// ensureCredentials 确保有 API 凭证
func (c *TradingClient) ensureCredentials(ctx context.Context) error {
	c.mu.RLock()
	hasCredentials := c.credentials != nil && c.l2Signer != nil
	c.mu.RUnlock()

	if hasCredentials {
		return nil
	}

	_, err := c.createOrDeriveAPICredentialsInternal(ctx)
	return err
}

// getL2AuthHeaders 获取 L2 认证头
func (c *TradingClient) getL2AuthHeaders(method, path, body string) (map[string]string, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if c.l2Signer == nil {
		return nil, fmt.Errorf("no credentials available, call CreateOrDeriveAPICredentials first")
	}

	headers, err := c.l2Signer.GetAuthHeaders(method, path, body)
	if err != nil {
		return nil, err
	}

	return headers.ToMap(), nil
}

// GetConfig 获取配置
func (c *TradingClient) GetConfig() *Config {
	return c.config
}

// GetAddress 获取钱包地址
func (c *TradingClient) GetAddress() string {
	return c.l1Signer.GetAddress()
}

// GetL1Signer 获取 L1 签名器
func (c *TradingClient) GetL1Signer() *auth.L1Signer {
	return c.l1Signer
}

// GetOrderSigner 获取订单签名器
func (c *TradingClient) GetOrderSigner() *OrderSigner {
	return c.orderSigner
}

// GetCredentials 获取当前凭证
func (c *TradingClient) GetCredentials() *auth.Credentials {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.credentials
}
