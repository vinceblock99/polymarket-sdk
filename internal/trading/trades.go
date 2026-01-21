package trading

import (
	"context"
	"fmt"

	"github.com/polymarket/go-sdk/pkg/common"
	"github.com/polymarket/go-sdk/pkg/utils"
)

// Trade 成交记录（仅包含 API 实际返回的字段）
type Trade struct {
	// 基础信息
	ID         string `json:"id"`
	Market     string `json:"market"`       // market id (condition id)
	AssetID    string `json:"asset_id"`     // token id
	Side       string `json:"side"`         // "BUY" 或 "SELL"
	Price      string `json:"price"`        // 价格（字符串）
	Size       string `json:"size"`         // 数量（字符串）
	Outcome    string `json:"outcome"`      // "Up" 或 "Down"
	Status     string `json:"status"`       // "MINED", "CONFIRMED"
	Owner      string `json:"owner"`        // 所有者 UUID
	TraderSide string `json:"trader_side"`  // "MAKER" 或 "TAKER"
	FeeRateBps string `json:"fee_rate_bps"` // 费率（basis points，字符串）

	// 订单和交易信息
	MakerAddress    string        `json:"maker_address"`    // Maker 地址
	TakerOrderID    string        `json:"taker_order_id"`   // Taker 订单 ID
	TransactionHash string        `json:"transaction_hash"` // 链上交易哈希
	MakerOrders     []*MakerOrder `json:"maker_orders"`     // 匹配的 Maker 订单列表

	// 时间和索引
	MatchTime   string `json:"match_time"`   // 匹配时间戳（Unix 时间戳字符串）
	LastUpdate  string `json:"last_update"`  // 最后更新时间戳（Unix 时间戳字符串）
	BucketIndex int    `json:"bucket_index"` // 桶索引
	Type        string `json:"type"`         // TAKER or MAKER
}

// TradesQueryParams 交易查询参数
type TradesQueryParams struct {
	ID      string `url:"id,omitempty"`
	Taker   string `url:"taker,omitempty"`
	Maker   string `url:"maker,omitempty"`
	Market  string `url:"market,omitempty"` // condition id
	Before  string `url:"before,omitempty"`
	After   string `url:"after,omitempty"`
	AssetID string `url:"asset_id,omitempty"`
}

// TradesResponse 交易查询响应（分页）
type TradesResponse struct {
	Data []*Trade `json:"data"` // 交易记录数组
}

// Trade Status
// MATCHED: 交易已匹配，由 operator 发送到 executor service，executor 提交交易到 Exchange 合约
// MINED: 交易已上链，但尚未达到最终确认阈值
// CONFIRMED: 交易已达到强概率最终性，确认成功（终态）
// RETRYING: 交易失败（revert 或 reorg），operator 正在重试/重新提交
// FAILED: 交易失败且不再重试（终态）
const (
	TradeStatusMatched   = "MATCHED"
	TradeStatusMined     = "MINED"
	TradeStatusConfirmed = "CONFIRMED"
	TradeStatusRetrying  = "RETRYING"
	TradeStatusFailed    = "FAILED"
)

// IsTradeStatusValid 判断成交状态是否有效（可用于更新仓位）
// 只有 MATCHED/MINED/CONFIRMED 才认为是有效成交
func IsTradeStatusValid(status string) bool {
	switch status {
	case TradeStatusMatched, TradeStatusMined, TradeStatusConfirmed:
		return true
	default:
		return false
	}
}

// IsTradeStatusTerminal 判断成交状态是否为终态
func IsTradeStatusTerminal(status string) bool {
	return status == TradeStatusConfirmed || status == TradeStatusFailed
}

// GetTrades 获取交易历史
func (c *TradingClient) GetTrades(ctx context.Context, params *TradesQueryParams, limit int) ([]*Trade, error) {
	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	if limit <= 0 {
		limit = 10
	}

	if params == nil {
		params = &TradesQueryParams{}
	}

	// 获取认证头
	authHeaders, err := c.getL2AuthHeaders("GET", common.TRADES, "")
	if err != nil {
		return nil, err
	}

	var result TradesResponse
	err = c.httpClient.DoWithAuthAndParams(ctx, "GET", common.TRADES, params, nil, authHeaders, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to get trades: %w", err)
	}

	return result.Data[:utils.MinInt(limit, len(result.Data))], nil
}

// GetTradesByMarket 获取指定市场的交易
func (c *TradingClient) GetTradesByMarket(ctx context.Context, conditionId string, limit int) ([]*Trade, error) {
	if conditionId == "" {
		return nil, fmt.Errorf("market conditionId is required")
	}

	params := &TradesQueryParams{
		Market: conditionId,
	}

	return c.GetTrades(ctx, params, limit)
}

// GetTradesByAsset 获取指定资产的交易
func (c *TradingClient) GetTradesByAsset(ctx context.Context, assetID string, limit int) ([]*Trade, error) {
	if assetID == "" {
		return nil, fmt.Errorf("asset ID is required")
	}

	params := &TradesQueryParams{
		AssetID: assetID,
	}

	return c.GetTrades(ctx, params, limit)
}

// GetTradesByTimeRange 获取指定时间范围的交易
func (c *TradingClient) GetTradesByTimeRange(ctx context.Context, after, before string, limit int) ([]*Trade, error) {
	params := &TradesQueryParams{
		After:  after,
		Before: before,
	}

	return c.GetTrades(ctx, params, limit)
}
