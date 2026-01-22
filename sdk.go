package polymarket

import (
	"context"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/polymarket/go-sdk/internal/auth"
	"github.com/polymarket/go-sdk/internal/config"
	"github.com/polymarket/go-sdk/internal/market"
	"github.com/polymarket/go-sdk/internal/polygon"
	"github.com/polymarket/go-sdk/internal/trading"
	"github.com/polymarket/go-sdk/internal/websocket"
)

// SDK Polymarket 统一 SDK
type SDK struct {
	SdkConfig *config.SdkConfig

	// 公开模块
	Markets *market.MarketClient // 市场查询 (Gamma API)
	Trading trading.Client       // 交易 (CLOB API)
	Polygon polygon.Client       // Polygon 链上操作 (Split/Merge/Redeem)

	// 订阅模块
	marketChannel *websocket.MarketClient // 市场事件 & 订单簿推送 (WebSocket Market Channel, 订阅 token_id)
	userChannel   *websocket.UserClient   // 下改撤 & 成交推送 (WebSocket User Channel, 订阅 condition_id)

	// 内部
	l1Signer *auth.L1Signer
}

// NewSDK 创建完整 SDK 实例（需要私钥）
// ctx 用于初始化时自动获取 API 凭证
func NewSDK(ctx context.Context, cfg *config.SdkConfig, privateKey string, signatureType int, builder *config.BuilderConfig) (*SDK, error) {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	cfg.Validate()

	// 创建 L1 签名器
	l1Signer, err := auth.NewL1Signer(privateKey, cfg.ChainID)
	if err != nil {
		return nil, fmt.Errorf("failed to create L1 signer: %w", err)
	}

	// 创建 Gamma market 客户端
	marketClient := market.NewMarketClient(&market.Config{
		Endpoint:     cfg.GammaEndpoint,
		Timeout:      cfg.HTTPTimeout,
		MaxRetries:   cfg.MaxRetries,
		RetryDelayMs: cfg.RetryDelayMs,
	})

	// 创建 CLOB trading 客户端（自动获取 API 凭证）
	tradingClient, err := createTradingClient(ctx, cfg, privateKey, signatureType)
	if err != nil {
		return nil, err
	}

	// 创建 Polygon 客户端（可选）
	polygonClient, err := createPolygonClient(cfg, privateKey, signatureType, builder)
	if err != nil {
		return nil, err
	}

	// 创建 WebSocket 客户端
	wsConfig := newWSConfig(cfg)
	marketChannel := websocket.NewMarketClient(wsConfig)
	userChannel, err := websocket.NewUserClient(wsConfig, tradingClient.GetCredentials())
	if err != nil {
		return nil, fmt.Errorf("failed to create user channel: %w", err)
	}

	return &SDK{
		SdkConfig:     cfg,
		marketChannel: marketChannel,
		userChannel:   userChannel,
		Markets:       marketClient,
		Trading:       tradingClient,
		Polygon:       polygonClient,
		l1Signer:      l1Signer,
	}, nil
}

// createTradingClient 创建 CLOB trading 客户端
func createTradingClient(ctx context.Context, cfg *config.SdkConfig, privateKey string, signatureType int) (trading.Client, error) {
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
	client, err := trading.NewTradingClient(ctx, tradingConfig, privateKey, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create trading client: %w", err)
	}
	return client, nil
}

// createPolygonClient 创建 Polygon 客户端（Gasless 模式）
func createPolygonClient(cfg *config.SdkConfig, privateKey string, signatureType int, builder *config.BuilderConfig) (polygon.Client, error) {
	if cfg.DisablePolygon || builder == nil {
		return nil, nil
	}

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

	client, err := polygon.NewRelayerClient(privateKey, auth.SignatureType(signatureType), polygonConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create Polygon client: %w", err)
	}
	return client, nil
}

// newWSConfig 创建 WebSocket 配置
func newWSConfig(cfg *config.SdkConfig) *websocket.Config {
	return &websocket.Config{
		WSEndpoint:           cfg.WSEndpoint,
		UserWSEndpoint:       cfg.UserWSEndpoint,
		MaxTokensPerConn:     cfg.MaxTokensPerConn,
		ReconnectMinInterval: cfg.ReconnectMinInterval,
		ReconnectMaxInterval: cfg.ReconnectMaxInterval,
		ReconnectMaxAttempts: cfg.ReconnectMaxAttempts,
		PingInterval:         cfg.PingInterval,
		PongTimeout:          cfg.PongTimeout,
		MessageBufferSize:    cfg.MessageBufferSize,
		UpdateChannelSize:    cfg.UpdateChannelSize,
	}
}

// NewPublicSDK 创建仅公开接口的 SDK（无需私钥）
func NewPublicSDK(cfg *config.SdkConfig) *SDK {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	cfg.Validate()

	// 创建 Market Channel（公开，无需认证）
	marketChannel := websocket.NewMarketClient(newWSConfig(cfg))

	// 创建 market 客户端
	marketClient := market.NewMarketClient(&market.Config{
		Endpoint:     cfg.GammaEndpoint,
		Timeout:      cfg.HTTPTimeout,
		MaxRetries:   cfg.MaxRetries,
		RetryDelayMs: cfg.RetryDelayMs,
	})

	return &SDK{
		SdkConfig:     cfg,
		marketChannel: marketChannel,
		Markets:       marketClient,
	}
}

// Close 关闭 SDK
func (s *SDK) Close() {
	if s.marketChannel != nil {
		s.marketChannel.Close()
	}
	if s.userChannel != nil {
		s.userChannel.Close()
	}
	if s.Markets != nil {
		s.Markets.Close()
	}
	if s.Trading != nil {
		s.Trading.Close()
	}
}

// MarketChannel 获取 Market Channel 客户端（订单簿推送）
func (s *SDK) MarketChannel() *websocket.MarketClient {
	return s.marketChannel
}

// UserChannel 获取 User Channel 客户端（下改撤 & 成交推送）
func (s *SDK) UserChannel() *websocket.UserClient {
	return s.userChannel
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

// IsTradingEnabled 是否启用交易功能
func (s *SDK) IsTradingEnabled() bool {
	return s.Trading != nil && s.l1Signer != nil
}
