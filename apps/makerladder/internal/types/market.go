package types

import (
	"fmt"
	"math/big"
	"time"

	"github.com/polymarket/go-sdk/internal/market"
	"github.com/shopspring/decimal"
)

// ============================================================================
// MarketInfo - 市场元数据
// ============================================================================

// MarketInfo 运行时市场元数据
//
// 从 Gamma API 解析的市场信息，包含交易所需的关键字段
type MarketInfo struct {
	// MarketID 市场唯一标识
	MarketID string

	// ConditionID 条件标识 (用于赎回)
	ConditionID string

	// Slug 市场 slug (用于 API 查询)
	Slug string

	// UpTokenID UP token ID (Yes token)
	UpTokenID string

	// DownTokenID DOWN token ID (No token)
	DownTokenID string

	// NegRisk 是否为 NegRisk 市场
	NegRisk bool

	// Start 市场开始时间
	Start time.Time

	// End 市场结束时间
	End time.Time

	// ============================================================================
	// 订单参数缓存 (市场初始化时查询一次，避免每次下单都 HTTP 请求)
	// ============================================================================

	// UpTickSize UP token 价格最小变动单位
	UpTickSize decimal.Decimal

	// DownTickSize DOWN token 价格最小变动单位
	DownTickSize decimal.Decimal

	// FeeRateBps 手续费率（基点）
	FeeRateBps int

	// OrderParamsCached 订单参数是否已缓存
	OrderParamsCached bool
}

// MarketInfoFromMarket 从 market.Market 创建 MarketInfo
//
// 参数:
//   - mk: Gamma API 返回的市场对象
//
// 返回:
//   - MarketInfo 实例
//   - 错误信息 (如果解析失败)
func MarketInfoFromMarket(mk *market.Market) (*MarketInfo, error) {
	if mk == nil {
		return nil, fmt.Errorf("market is nil")
	}
	start, _ := mk.GetStartTime()
	end, err := mk.GetEndTime()
	if err != nil {
		return nil, err
	}
	yesID, noID, err := mk.GetYesNoTokenIDs()
	if err != nil {
		return nil, err
	}
	return &MarketInfo{
		MarketID:    mk.ID,
		Slug:        mk.Slug,
		UpTokenID:   bigIntString(yesID),
		DownTokenID: bigIntString(noID),
		ConditionID: mk.ConditionID,
		NegRisk:     mk.NegRisk,
		Start:       start,
		End:         end,
	}, nil
}

func bigIntString(v *big.Int) string {
	if v == nil {
		return ""
	}
	return v.String()
}
