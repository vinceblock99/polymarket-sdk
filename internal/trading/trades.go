package trading

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/polymarket/go-sdk/pkg/common"
	"github.com/polymarket/go-sdk/pkg/utils"
)

// ============================================================================
// Types
// ============================================================================

// Trade 成交记录
type Trade struct {
	ID         string `json:"id"`
	Market     string `json:"market"`   // condition id
	AssetID    string `json:"asset_id"` // token id
	Side       string `json:"side"`     // BUY / SELL
	Price      string `json:"price"`
	Size       string `json:"size"`
	Outcome    string `json:"outcome"`     // Up / Down
	Status     string `json:"status"`      // MATCHED / MINED / CONFIRMED / FAILED
	Owner      string `json:"owner"`       // API key owner
	TraderSide string `json:"trader_side"` // MAKER / TAKER
	FeeRateBps string `json:"fee_rate_bps"`

	MakerAddress    string        `json:"maker_address"`
	TakerOrderID    string        `json:"taker_order_id"`
	TransactionHash string        `json:"transaction_hash"`
	MakerOrders     []*MakerOrder `json:"maker_orders"`

	MatchTime   string `json:"match_time"`
	LastUpdate  string `json:"last_update"`
	BucketIndex int    `json:"bucket_index"`
	Type        string `json:"type"` // TAKER / MAKER
}

// TradesQueryParams 交易查询参数
type TradesQueryParams struct {
	ID      string `url:"id,omitempty"`
	Taker   string `url:"taker,omitempty"`
	Maker   string `url:"maker,omitempty"`
	Market  string `url:"market,omitempty"`
	Before  string `url:"before,omitempty"`
	After   string `url:"after,omitempty"`
	AssetID string `url:"asset_id,omitempty"`
}

// TradesResponse API 响应
type TradesResponse struct {
	Data []*Trade `json:"data"`
}

// ============================================================================
// Constants
// ============================================================================

const (
	TradeStatusMatched   = "MATCHED"   // 已匹配，待上链
	TradeStatusMined     = "MINED"     // 已上链，待确认
	TradeStatusConfirmed = "CONFIRMED" // 已确认（终态）
	TradeStatusRetrying  = "RETRYING"  // 重试中
	TradeStatusFailed    = "FAILED"    // 失败（终态）
)

// ============================================================================
// Helper Functions
// ============================================================================

// IsTradeStatusValid 是否为有效成交状态
func IsTradeStatusValid(status string) bool {
	switch status {
	case TradeStatusMatched, TradeStatusMined, TradeStatusConfirmed:
		return true
	default:
		return false
	}
}

// IsTradeStatusTerminal 是否为终态
func IsTradeStatusTerminal(status string) bool {
	return status == TradeStatusConfirmed || status == TradeStatusFailed
}

// ============================================================================
// TradingClient Methods - Trades
// ============================================================================

// GetTrades 获取交易历史（客户端过滤，仅返回当前用户的交易）
// 经测试只能过滤出用户作为 taker 的交易，无法获取作为 maker 的交易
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

	// 多请求一些数据以确保过滤后有足够结果
	rawTrades, err := c.getTradesInternal(ctx, params, limit*3)
	if err != nil {
		return nil, err
	}

	// 客户端过滤
	myAddress := strings.ToLower(c.l1Signer.GetAddress())
	filtered := make([]*Trade, 0, len(rawTrades))
	for _, trade := range rawTrades {
		if c.isMyTrade(trade, myAddress) {
			filtered = append(filtered, trade)
		}
	}

	sortTradesByMatchTime(filtered)
	return filtered[:utils.MinInt(limit, len(filtered))], nil
}

// GetTradesRaw 获取交易历史（不过滤，返回 API 原始数据）
func (c *TradingClient) GetTradesRaw(ctx context.Context, params *TradesQueryParams, limit int) ([]*Trade, error) {
	if err := c.ensureCredentials(ctx); err != nil {
		return nil, fmt.Errorf("failed to ensure credentials: %w", err)
	}

	if limit <= 0 {
		limit = 10
	}
	if params == nil {
		params = &TradesQueryParams{}
	}

	return c.getTradesInternal(ctx, params, limit)
}

// GetTradesByMarket 按市场查询交易
func (c *TradingClient) GetTradesByMarket(ctx context.Context, conditionId string, limit int) ([]*Trade, error) {
	if conditionId == "" {
		return nil, fmt.Errorf("market conditionId is required")
	}
	return c.GetTrades(ctx, &TradesQueryParams{Market: conditionId}, limit)
}

// GetTradesByAsset 按资产查询交易
func (c *TradingClient) GetTradesByAsset(ctx context.Context, assetID string, limit int) ([]*Trade, error) {
	if assetID == "" {
		return nil, fmt.Errorf("asset ID is required")
	}
	return c.GetTrades(ctx, &TradesQueryParams{AssetID: assetID}, limit)
}

// GetTradesByTimeRange 按时间范围查询交易
func (c *TradingClient) GetTradesByTimeRange(ctx context.Context, after, before string, limit int) ([]*Trade, error) {
	return c.GetTrades(ctx, &TradesQueryParams{After: after, Before: before}, limit)
}

// ============================================================================
// Internal Methods
// ============================================================================

// getTradesInternal 调用 API 获取交易
func (c *TradingClient) getTradesInternal(ctx context.Context, params *TradesQueryParams, limit int) ([]*Trade, error) {
	authHeaders, err := c.getL2AuthHeaders("GET", common.TRADES, "")
	if err != nil {
		return nil, err
	}

	var result TradesResponse
	if err := c.httpClient.DoWithAuthAndParams(ctx, "GET", common.TRADES, params, nil, authHeaders, &result); err != nil {
		return nil, fmt.Errorf("failed to get trades: %w", err)
	}

	return result.Data[:utils.MinInt(limit, len(result.Data))], nil
}

// isMyTrade 判断交易是否属于当前用户
func (c *TradingClient) isMyTrade(trade *Trade, myAddress string) bool {
	// 检查 maker_address
	if strings.EqualFold(trade.MakerAddress, myAddress) {
		return true
	}

	// 检查 maker_orders 中的地址
	for _, mo := range trade.MakerOrders {
		if strings.EqualFold(mo.MakerAddress, myAddress) {
			return true
		}
	}

	// 检查 taker 视角：owner == API key
	if trade.TraderSide == "TAKER" && trade.Owner == c.credentials.APIKey {
		return true
	}

	return false
}

// sortTradesByMatchTime 按 MatchTime 降序排序
func sortTradesByMatchTime(trades []*Trade) {
	sort.Slice(trades, func(i, j int) bool {
		return trades[i].MatchTime > trades[j].MatchTime
	})
}
