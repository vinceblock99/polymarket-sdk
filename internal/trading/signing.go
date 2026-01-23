package trading

import (
	"fmt"
	"math/big"

	ethcommon "github.com/ethereum/go-ethereum/common"
	auth2 "github.com/polymarket/go-sdk/internal/auth"
	"github.com/polymarket/go-sdk/pkg/utils"
	"github.com/shopspring/decimal"
)

// OrderSigner 订单签名器
type OrderSigner struct {
	signer          *auth2.L1Signer
	signatureType   auth2.SignatureType
	chainID         int
	exchangeAddr    string // 标准市场交易合约
	negRiskExchange string // NegRisk 市场交易合约
	negRiskAdapter  string // NegRisk 适配器合约
}

// NewOrderSigner 创建订单签名器
func NewOrderSigner(signer *auth2.L1Signer, signatureType auth2.SignatureType, chainID int, exchangeAddr, negRiskExchange, negRiskAdapter string) *OrderSigner {
	return &OrderSigner{
		signer:          signer,
		chainID:         chainID,
		signatureType:   signatureType,
		exchangeAddr:    exchangeAddr,
		negRiskExchange: negRiskExchange,
		negRiskAdapter:  negRiskAdapter,
	}
}

// CreateSignedOrder 创建已签名订单
func (s *OrderSigner) CreateSignedOrder(req *CreateOrderRequest) (*SignedOrder, error) {
	// 生成盐值（与官方客户端一致：较小的随机整数）
	salt, err := utils.GenerateSalt()
	if err != nil {
		return nil, fmt.Errorf("failed to generate salt: %w", err)
	}

	// 生成 nonce
	var nonce *big.Int
	if req.Nonce != "" {
		var ok bool
		nonce, ok = new(big.Int).SetString(req.Nonce, 10)
		if !ok {
			return nil, fmt.Errorf("invalid nonce: %s", req.Nonce)
		}
	} else {
		nonce = big.NewInt(0)
	}

	// 计算 makerAmount 和 takerAmount
	makerAmount, takerAmount, err := s.calculateAmounts(req.Side, req.Price, req.Size, req.TickSize)
	if err != nil {
		return nil, fmt.Errorf("failed to calculate order amounts: %w", err)
	}

	// 确定过期时间
	expiration := int64(0)
	if req.ExpiresAt > 0 {
		expiration = req.ExpiresAt
	}

	// 确定 taker 地址（checksum 格式）
	takerAddr := utils.ZeroAddress
	if req.Taker != "" {
		takerAddr = req.Taker
	}
	// 转换为 checksum 格式
	takerAddrChecksum := ethcommon.HexToAddress(takerAddr).Hex()

	// 确定 maker 地址（checksum 格式）
	makerAddr := s.signer.GetAddressChecksum()
	if req.Funder != "" {
		makerAddr = ethcommon.HexToAddress(req.Funder).Hex()
	}

	// 选择正确的交易合约
	exchangeAddr := s.exchangeAddr
	if req.IsNegRisk {
		exchangeAddr = s.negRiskExchange
	}

	// 构建订单载荷（签名时使用地址字符串；大小写不影响签名）
	orderPayload := &auth2.OrderPayload{
		Salt:          salt.String(),
		Maker:         makerAddr,
		Signer:        s.signer.GetAddressChecksum(),
		Taker:         takerAddrChecksum,
		TokenID:       req.TokenID,
		MakerAmount:   makerAmount.String(),
		TakerAmount:   takerAmount.String(),
		Expiration:    fmt.Sprintf("%d", expiration),
		Nonce:         nonce.String(),
		FeeRateBps:    fmt.Sprintf("%d", req.FeeRateBps),
		Side:          req.Side.ToInt(),
		SignatureType: int(s.signatureType),
		IsNegRisk:     req.IsNegRisk,
	}

	// 签名
	signature, err := s.signer.SignOrder(orderPayload, exchangeAddr)
	if err != nil {
		return nil, fmt.Errorf("failed to sign order: %w", err)
	}

	// 构建已签名订单（API 需要 checksum 格式的地址）
	// 注意：所有地址都使用 checksum 格式，与签名时保持一致
	signedOrder := &SignedOrder{
		Salt:          NumericString(orderPayload.Salt),
		Maker:         orderPayload.Maker,
		Signer:        orderPayload.Signer,
		Taker:         orderPayload.Taker,
		TokenId:       orderPayload.TokenID,
		MakerAmount:   orderPayload.MakerAmount,
		TakerAmount:   orderPayload.TakerAmount,
		Expiration:    orderPayload.Expiration,
		Nonce:         orderPayload.Nonce,
		FeeRateBps:    orderPayload.FeeRateBps,
		Side:          string(req.Side),
		SignatureType: orderPayload.SignatureType,
		Signature:     signature,
	}

	return signedOrder, nil
}

// calculateAmounts 计算 makerAmount 和 takerAmount
// BUY: maker 给 USDC (makerAmount), taker 给 shares (takerAmount)
// SELL: maker 给 shares (makerAmount), taker 给 USDC (takerAmount)
func (s *OrderSigner) calculateAmounts(side OrderSide, price, size, tickSize decimal.Decimal) (*big.Int, *big.Int, error) {
	if tickSize.GreaterThan(decimal.Zero) {
		cfg, ok := roundConfigForTickSize(tickSize)
		if !ok {
			return nil, nil, fmt.Errorf("unsupported tick size: %s", tickSize)
		}

		rawPrice := roundNormal(price, cfg.Price)

		if side == OrderSideBuy {
			rawTakerAmt := roundDown(size, cfg.Size)
			rawMakerAmt := rawTakerAmt.Mul(rawPrice)

			if decimalPlaces(rawMakerAmt) > cfg.Amount {
				rawMakerAmt = roundUp(rawMakerAmt, cfg.Amount+4)
				if decimalPlaces(rawMakerAmt) > cfg.Amount {
					rawMakerAmt = roundDown(rawMakerAmt, cfg.Amount)
				}
			}

			makerAmount := toTokenDecimals(rawMakerAmt)
			takerAmount := toTokenDecimals(rawTakerAmt)
			return makerAmount, takerAmount, nil
		}

		rawMakerAmt := roundDown(size, cfg.Size)
		rawTakerAmt := rawMakerAmt.Mul(rawPrice)

		if decimalPlaces(rawTakerAmt) > cfg.Amount {
			rawTakerAmt = roundUp(rawTakerAmt, cfg.Amount+4)
			if decimalPlaces(rawTakerAmt) > cfg.Amount {
				rawTakerAmt = roundDown(rawTakerAmt, cfg.Amount)
			}
		}

		makerAmount := toTokenDecimals(rawMakerAmt)
		takerAmount := toTokenDecimals(rawTakerAmt)
		return makerAmount, takerAmount, nil
	}

	// USDC 有 6 位小数
	usdcDecimals := decimal.NewFromInt(Decimal6)

	// 计算 USDC 数量 = price * size * 10^6
	usdcAmount := price.Mul(size).Mul(usdcDecimals)

	// 计算 shares 数量 = size * 10^6
	sharesAmount := size.Mul(usdcDecimals)

	usdcBigInt := usdcAmount.BigInt()
	sharesBigInt := sharesAmount.BigInt()

	if side == OrderSideBuy {
		// BUY: maker 给 USDC, taker 给 shares
		return usdcBigInt, sharesBigInt, nil
	}

	// SELL: maker 给 shares, taker 给 USDC
	return sharesBigInt, usdcBigInt, nil
}

// sideToString 将 OrderSide 转换为字符串
func sideToString(side OrderSide) string {
	if side == OrderSideBuy {
		return "BUY"
	}
	return "SELL"
}

// GetExchangeAddress 获取交易合约地址
func (s *OrderSigner) GetExchangeAddress(isNegRisk bool) string {
	if isNegRisk {
		return s.negRiskExchange
	}
	return s.exchangeAddr
}

// GetNegRiskAdapter 获取 NegRisk 适配器地址
func (s *OrderSigner) GetNegRiskAdapter() string {
	return s.negRiskAdapter
}

// GetSignerAddress 获取签名者地址
func (s *OrderSigner) GetSignerAddress() string {
	return s.signer.GetAddress()
}
