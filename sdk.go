package polymarket

import (
	"context"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/polymarket/go-sdk/internal/auth"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/polymarket/go-sdk/internal/orderbook"
	"github.com/polymarket/go-sdk/internal/polygon"
	"github.com/polymarket/go-sdk/internal/trading"
)

// SDK Polymarket 统一 SDK
type SDK struct {
	SdkConfig *config.SdkConfig

	// 公开模块
	OrderBook *orderbook.Client    // 订单簿 (WebSocket)
	Markets   *market.MarketClient // 市场查询 (Gamma API)
	Trading   trading.Client       // 交易 (CLOB API)
	Polygon   polygon.Client       // Polygon 链上操作 (Split/Merge/Redeem)

	// 内部
	l1Signer *auth.L1Signer
}

// NewSDK 创建完整 SDK 实例（需要私钥）
func NewSDK(cfg *config.SdkConfig, privateKey string, signatureType int, builder *config.BuilderConfig) (*SDK, error) {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	cfg.Validate()

	// 创建 L1 签名器
	l1Signer, err := auth.NewL1Signer(privateKey, cfg.ChainID)
	if err != nil {
		return nil, fmt.Errorf("failed to create L1 signer: %w", err)
	}

	// 创建 OrderBook SDK
	obConfig := &orderbook.Config{
		WSEndpoint:           cfg.WSEndpoint,
		MaxTokensPerConn:     cfg.MaxTokensPerConn,
		ReconnectMinInterval: cfg.ReconnectMinInterval,
		ReconnectMaxInterval: cfg.ReconnectMaxInterval,
		ReconnectMaxAttempts: cfg.ReconnectMaxAttempts,
		PingInterval:         cfg.PingInterval,
		PongTimeout:          cfg.PongTimeout,
		MessageBufferSize:    cfg.MessageBufferSize,
		UpdateChannelSize:    cfg.UpdateChannelSize,
	}
	obSDK := orderbook.NewClient(obConfig)

	// 创建 Gamma market 客户端
	marketConfig := &market.Config{
		Endpoint:     cfg.GammaEndpoint,
		Timeout:      cfg.HTTPTimeout,
		MaxRetries:   cfg.MaxRetries,
		RetryDelayMs: cfg.RetryDelayMs,
	}
	marketClient := market.NewMarketClient(marketConfig)

	// 创建 CLOB trading 客户端
	tradingConfig := &trading.Config{
		Endpoint:               cfg.CLOBEndpoint,
		ChainID:                cfg.ChainID,
		Timeout:                cfg.HTTPTimeout,
		MaxRetries:             cfg.MaxRetries,
		RetryDelayMs:           cfg.RetryDelayMs,
		ExchangeAddress:        cfg.CTFExchangeAddress,
		NegRiskExchangeAddress: cfg.NegRiskCTFExchangeAddress,
		NegRiskAdapterAddress:  cfg.NegRiskAdapterAddress,
		CollateralAddress:      cfg.CollateralAddress,
		SignatureType:          auth.SignatureType(signatureType),
	}
	tradingClient, err := trading.NewTradingClient(tradingConfig, privateKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create trading client: %w", err)
	}

	var polygonClient polygon.Client
	if !cfg.DisablePolygon && builder != nil {

		// 创建 Polygon 客户端 (Gasless 模式)
		polygonConfig := polygon.DefaultConfig()
		polygonConfig.RPCEndpoint = cfg.RPCEndpoint
		polygonConfig.CTFExchangeAddress = common.HexToAddress(cfg.CTFExchangeAddress)
		polygonConfig.CollateralAddress = common.HexToAddress(cfg.CollateralAddress)
		polygonConfig.ConditionalTokenAddress = common.HexToAddress(cfg.ConditionalTokenAddress)
		polygonConfig.NegRiskAdapterAddress = common.HexToAddress(cfg.NegRiskAdapterAddress)
		polygonConfig.RelayerURL = cfg.BuilderEndpoint
		polygonConfig.ChainID = int64(cfg.ChainID)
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
		SdkConfig: cfg,
		OrderBook: obSDK,
		Markets:   marketClient,
		Trading:   tradingClient,
		Polygon:   polygonClient,
		l1Signer:  l1Signer,
	}, nil
}

// NewPublicSDK 创建仅公开接口的 SDK（无需私钥）
func NewPublicSDK(cfg *config.SdkConfig) *SDK {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	cfg.Validate()

	// 创建 OrderBook SDK
	obConfig := &orderbook.Config{
		WSEndpoint:           cfg.WSEndpoint,
		MaxTokensPerConn:     cfg.MaxTokensPerConn,
		ReconnectMinInterval: cfg.ReconnectMinInterval,
		ReconnectMaxInterval: cfg.ReconnectMaxInterval,
		ReconnectMaxAttempts: cfg.ReconnectMaxAttempts,
		PingInterval:         cfg.PingInterval,
		PongTimeout:          cfg.PongTimeout,
		MessageBufferSize:    cfg.MessageBufferSize,
		UpdateChannelSize:    cfg.UpdateChannelSize,
	}
	obSDK := orderbook.NewClient(obConfig)

	// 创建 market 客户端
	marketConfig := &market.Config{
		Endpoint:     cfg.GammaEndpoint,
		Timeout:      cfg.HTTPTimeout,
		MaxRetries:   cfg.MaxRetries,
		RetryDelayMs: cfg.RetryDelayMs,
	}
	marketClient := market.NewMarketClient(marketConfig)

	return &SDK{
		SdkConfig: cfg,
		OrderBook: obSDK,
		Markets:   marketClient,
	}
}

// NewTradingSDK 创建带交易功能的 SDK（需要私钥和凭证）
func NewTradingSDK(cfg *config.SdkConfig, privateKey string, signatureType int, creds *auth.Credentials) (*SDK, error) {
	sdk, err := NewSDK(cfg, privateKey, signatureType, nil)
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
func (s *SDK) GetConfig() *config.SdkConfig {
	return s.SdkConfig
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
