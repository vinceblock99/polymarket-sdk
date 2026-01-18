package polymarket

import (
	"context"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/polymarket/go-sdk/auth"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/market"
	"github.com/polymarket/go-sdk/orderbook"
	"github.com/polymarket/go-sdk/polygon"
	"github.com/polymarket/go-sdk/trading"
)

// SDK Polymarket 统一 SDK
type SDK struct {
	config *Config

	// 公开模块
	OrderBook *orderbook.Client    // 订单簿 (WebSocket)
	Markets   *market.MarketClient // 市场查询 (Gamma API)
	Trading   trading.Client       // 交易 (CLOB API)
	Polygon   polygon.Client       // Polygon 链上操作 (Split/Merge/Redeem)

	// 内部
	l1Signer *auth.L1Signer
}

// NewSDK 创建完整 SDK 实例（需要私钥）
func NewSDK(config *Config, privateKey string, signatureType int, builder *config.BuilderConfig) (*SDK, error) {
	if config == nil {
		config = DefaultConfig()
	}
	config.Validate()

	// 创建 L1 签名器
	l1Signer, err := auth.NewL1Signer(privateKey, ChainID)
	if err != nil {
		return nil, fmt.Errorf("failed to create L1 signer: %w", err)
	}

	// 创建 OrderBook SDK
	obConfig := &orderbook.Config{
		WSEndpoint:           config.WSEndpoint,
		MaxTokensPerConn:     config.MaxTokensPerConn,
		ReconnectMinInterval: config.ReconnectMinInterval,
		ReconnectMaxInterval: config.ReconnectMaxInterval,
		ReconnectMaxAttempts: config.ReconnectMaxAttempts,
		PingInterval:         config.PingInterval,
		PongTimeout:          config.PongTimeout,
		MessageBufferSize:    config.MessageBufferSize,
		UpdateChannelSize:    config.UpdateChannelSize,
	}
	obSDK := orderbook.NewClient(obConfig)

	// 创建 Gamma market 客户端
	marketConfig := &market.Config{
		Endpoint:     config.GammaEndpoint,
		Timeout:      config.HTTPTimeout,
		MaxRetries:   config.MaxRetries,
		RetryDelayMs: config.RetryDelayMs,
	}
	marketClient := market.NewMarketClient(marketConfig)

	// 创建 CLOB trading 客户端
	tradingConfig := &trading.Config{
		Endpoint:               config.CLOBEndpoint,
		ChainID:                ChainID,
		Timeout:                config.HTTPTimeout,
		MaxRetries:             config.MaxRetries,
		RetryDelayMs:           config.RetryDelayMs,
		ExchangeAddress:        config.CTFExchangeAddress,
		NegRiskExchangeAddress: config.NegRiskCTFExchangeAddress,
		NegRiskAdapterAddress:  config.NegRiskAdapterAddress,
		CollateralAddress:      config.CollateralAddress,
		SignatureType:          auth.SignatureType(signatureType),
	}
	tradingClient, err := trading.NewTradingClient(tradingConfig, privateKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create trading client: %w", err)
	}

	var polygonClient polygon.Client
	if !config.DisablePolygon && builder != nil {

		// 创建 Polygon 客户端 (Gasless 模式)
		polygonConfig := polygon.DefaultConfig()
		polygonConfig.RPCEndpoint = config.RPCEndpoint
		polygonConfig.CTFExchangeAddress = common.HexToAddress(config.CTFExchangeAddress)
		polygonConfig.CollateralAddress = common.HexToAddress(config.CollateralAddress)
		polygonConfig.ConditionalTokenAddress = common.HexToAddress(config.ConditionalTokenAddress)
		polygonConfig.NegRiskAdapterAddress = common.HexToAddress(config.NegRiskAdapterAddress)
		polygonConfig.RelayerURL = config.BuilderEndpoint
		polygonConfig.ChainID = ChainID
		polygonConfig.BuilderAddress = builder.Address
		polygonConfig.BuilderAPIKey = builder.APIKey
		polygonConfig.BuilderSecret = builder.Secret
		polygonConfig.BuilderPassphrase = builder.Passphrase

		polygonClient, err = polygon.NewRelayerClient(privateKey, auth.SignatureType(signatureType), polygonConfig)
		if err != nil {
			return nil, fmt.Errorf("failed to create Gasless Polygon client: %w", err)
		}
	}

	return &SDK{
		config:    config,
		OrderBook: obSDK,
		Markets:   marketClient,
		Trading:   tradingClient,
		Polygon:   polygonClient,
		l1Signer:  l1Signer,
	}, nil
}

// NewPublicSDK 创建仅公开接口的 SDK（无需私钥）
func NewPublicSDK(config *Config) *SDK {
	if config == nil {
		config = DefaultConfig()
	}
	config.Validate()

	// 创建 OrderBook SDK
	obConfig := &orderbook.Config{
		WSEndpoint:           config.WSEndpoint,
		MaxTokensPerConn:     config.MaxTokensPerConn,
		ReconnectMinInterval: config.ReconnectMinInterval,
		ReconnectMaxInterval: config.ReconnectMaxInterval,
		ReconnectMaxAttempts: config.ReconnectMaxAttempts,
		PingInterval:         config.PingInterval,
		PongTimeout:          config.PongTimeout,
		MessageBufferSize:    config.MessageBufferSize,
		UpdateChannelSize:    config.UpdateChannelSize,
	}
	obSDK := orderbook.NewClient(obConfig)

	// 创建 market 客户端
	marketConfig := &market.Config{
		Endpoint:     config.GammaEndpoint,
		Timeout:      config.HTTPTimeout,
		MaxRetries:   config.MaxRetries,
		RetryDelayMs: config.RetryDelayMs,
	}
	marketClient := market.NewMarketClient(marketConfig)

	return &SDK{
		config:    config,
		OrderBook: obSDK,
		Markets:   marketClient,
	}
}

// NewTradingSDK 创建带交易功能的 SDK（需要私钥和凭证）
func NewTradingSDK(config *Config, privateKey string, signatureType int, creds *auth.Credentials) (*SDK, error) {
	sdk, err := NewSDK(config, privateKey, signatureType, nil)
	if err != nil {
		return nil, err
	}

	if creds != nil {
		sdk.Trading.SetCredentials(creds)
	}

	return sdk, nil
}

// Close 关闭 SDK
func (s *SDK) Close() {
	if s.OrderBook != nil {
		s.OrderBook.Close()
	}
	if s.Markets != nil {
		s.Markets.Close()
	}
	if s.Trading != nil {
		s.Trading.Close()
	}
}

// GetAddress 获取钱包地址
func (s *SDK) GetAddress() string {
	if s.l1Signer != nil {
		return s.l1Signer.GetAddress()
	}
	return ""
}

// GetConfig 获取配置
func (s *SDK) GetConfig() *Config {
	return s.config
}

// CreateOrDeriveAPICredentials 创建或衍生 API 凭证
func (s *SDK) CreateOrDeriveAPICredentials(ctx context.Context) (*auth.Credentials, error) {
	if s.Trading == nil {
		return nil, fmt.Errorf("trading client not initialized, use NewSDK with private key")
	}
	return s.Trading.CreateOrDeriveAPICredentials(ctx)
}

// GetCredentials 获取当前凭证
func (s *SDK) GetCredentials() *auth.Credentials {
	if s.Trading == nil {
		return nil
	}
	return s.Trading.GetCredentials()
}

// SetCredentials 设置凭证
func (s *SDK) SetCredentials(creds *auth.Credentials) {
	if s.Trading != nil {
		s.Trading.SetCredentials(creds)
	}
}

// IsTradingEnabled 是否启用交易功能
func (s *SDK) IsTradingEnabled() bool {
	return s.Trading != nil && s.l1Signer != nil
}
