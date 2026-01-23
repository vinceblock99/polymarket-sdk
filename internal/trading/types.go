package trading

import (
	"context"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
)

// Client 定义 CLOB trading 客户端接口
type Client interface {
	// 基础方法
	GetConfig() *Config
	GetAddress() string
	GetL1Signer() *auth.L1Signer
	GetOrderSigner() *OrderSigner
	GetCredentials() *auth.Credentials
	Close()

	// 订单相关
	CreateOrder(ctx context.Context, req *CreateOrderRequest) (*PostOrderResponse, error)
	CreateOrders(ctx context.Context, reqs []*CreateOrderRequest) ([]*PostOrderResponse, error)
	GetOrder(ctx context.Context, orderID string) (*OrderQuery, error)
	GetOrders(ctx context.Context, params *OrdersQueryParams) ([]*OrderQuery, error)
	GetOpenOrders(ctx context.Context) ([]*OrderQuery, error)
	CancelOrder(ctx context.Context, orderID string) (*CancelResponse, error)
	CancelOrders(ctx context.Context, orderIDs []string) (*CancelResponse, error)
	CancelAllOrders(ctx context.Context) (*CancelResponse, error)
	CancelOrdersByMarket(ctx context.Context, marketID string) (*CancelResponse, error)
	CancelOrdersByAsset(ctx context.Context, assetID string) (*CancelResponse, error)

	// 交易相关
	GetTrades(ctx context.Context, params *TradesQueryParams, limit int) ([]*Trade, error)
	GetTradesRaw(ctx context.Context, params *TradesQueryParams, limit int) ([]*Trade, error)
	GetTradesByMarket(ctx context.Context, conditionId string, limit int) ([]*Trade, error)
	GetTradesByAsset(ctx context.Context, assetID string, limit int) ([]*Trade, error)
	GetTradesByTimeRange(ctx context.Context, after, before string, limit int) ([]*Trade, error)

	// 账户与市场数据
	GetBalanceAllowance(ctx context.Context, params *BalanceAllowanceParams) (*BalanceAllowance, error)
	GetCollateralBalance(ctx context.Context) (*BalanceAllowance, error)
	GetConditionalBalance(ctx context.Context, tokenID string) (*BalanceAllowance, error)
	GetTickSize(ctx context.Context, tokenID string) (*TickSize, error)
	GetFeeRateBps(ctx context.Context, tokenID string) (int, error)
	GetNegRisk(ctx context.Context, tokenID string) (bool, error)
	GetPrice(ctx context.Context, tokenID string, side OrderSide) (*PriceInfo, error)
	GetPrices(ctx context.Context, tokenIDs []string) ([]*PriceInfo, error)
}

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

// Decimal6 USDC 精度 (6 位小数)
const Decimal6 = 1000000
