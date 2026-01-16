package market

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// MarketAPI 定义市场查询客户端接口
type MarketAPI interface {
	// 基础配置
	GetConfig() *Config
	Close()

	// 列表/分页
	GetMarkets(ctx context.Context, params *MarketListParams) (*MarketListResponse, error)
	GetAllMarkets(ctx context.Context, params *MarketListParams) ([]Market, error)

	// 单个市场
	GetMarket(ctx context.Context, marketID string) (*Market, error)
	GetMarketBySlug(ctx context.Context, slug string) (*Market, error)
	GetMarketByConditionID(ctx context.Context, conditionID string) (*Market, error)

	// 预设筛选
	GetActiveMarkets(ctx context.Context, limit int) ([]Market, error)
	GetFeaturedMarkets(ctx context.Context, limit int) ([]Market, error)

	// 分类/标签/搜索
	GetMarketsByTag(ctx context.Context, tagSlug string, limit int) ([]Market, error)
	GetMarketsByCategory(ctx context.Context, category string, limit int) ([]Market, error)
}

// Market 市场信息
type Market struct {
	// 基础信息
	ID          string `json:"id"`
	Question    string `json:"question"`
	Description string `json:"description"`
	Slug        string `json:"slug"`
	ConditionID string `json:"conditionId"`
	QuestionID  string `json:"questionID,omitempty"` // 问题 ID (hex)

	// Token 信息
	Tokens        []Token `json:"tokens,omitempty"`
	Outcomes      string  `json:"outcomes"`      // JSON 数组格式，如 ["Up", "Down"]
	OutcomePrices string  `json:"outcomePrices"` // JSON 数组格式，如 ["0", "1"]
	ClobTokenIds  string  `json:"clobTokenIds"`  // JSON 数组格式，token IDs

	// 状态
	Active          bool `json:"active"`
	Closed          bool `json:"closed"`
	Archived        bool `json:"archived"`
	AcceptingOrders bool `json:"acceptingOrders"`
	EnableOrderBook bool `json:"enableOrderBook"`
	New             bool `json:"new"`
	Featured        bool `json:"featured"`
	Restricted      bool `json:"restricted,omitempty"`
	Ready           bool `json:"ready,omitempty"`
	Funded          bool `json:"funded,omitempty"`
	Approved        bool `json:"approved,omitempty"`

	// 交易量和流动性
	Volume        string  `json:"volume"`
	VolumeNum     float64 `json:"volumeNum"`
	VolumeClob    float64 `json:"volumeClob,omitempty"` // CLOB 交易量
	Liquidity     string  `json:"liquidity"`
	LiquidityNum  float64 `json:"liquidityNum"`
	LiquidityAmm  float64 `json:"liquidityAmm,omitempty"`  // AMM 流动性
	LiquidityClob float64 `json:"liquidityClob,omitempty"` // CLOB 流动性

	// 价格变动
	OneDayPriceChange  float64 `json:"oneDayPriceChange"`
	OneHourPriceChange float64 `json:"oneHourPriceChange"`

	// 订单配置
	OrderPriceMinTickSize float64 `json:"orderPriceMinTickSize"`
	OrderMinSize          float64 `json:"orderMinSize"`

	// 费用配置
	MakerBaseFee int  `json:"makerBaseFee,omitempty"` // Maker 基础费率 (basis points)
	TakerBaseFee int  `json:"takerBaseFee,omitempty"` // Taker 基础费率 (basis points)
	FeesEnabled  bool `json:"feesEnabled,omitempty"`  // 是否启用费用

	// Maker Rebate 配置
	MakerRebatesFeeShareBps int `json:"makerRebatesFeeShareBps,omitempty"` // Maker 返佣费率份额 (basis points)

	// 时间
	EndDate      string `json:"endDate"`
	EndDateIso   string `json:"endDateIso"`
	StartDate    string `json:"startDate,omitempty"`
	StartDateIso string `json:"startDateIso,omitempty"`
	CreatedAt    string `json:"createdAt,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
	ClosedTime   string `json:"closedTime,omitempty"` // 关闭时间

	// UMA 相关时间
	UmaEndDate string `json:"umaEndDate,omitempty"` // UMA 结束日期

	// UMA 解析状态
	UmaResolutionStatus   string `json:"umaResolutionStatus,omitempty"`   // UMA 解析状态
	UmaResolutionStatuses string `json:"umaResolutionStatuses,omitempty"` // UMA 解析状态列表 (JSON)

	// 事件时间
	EventStartTime string `json:"eventStartTime,omitempty"` // 事件开始时间

	// 接受订单时间戳
	AcceptingOrdersTimestamp string `json:"acceptingOrdersTimestamp,omitempty"`

	// 日期审核状态
	HasReviewedDates bool `json:"hasReviewedDates,omitempty"` // 是否已审核日期

	// 市场类型
	NegRisk      bool `json:"negRisk"`
	NegRiskOther bool `json:"negRiskOther,omitempty"` // 其他 NegRisk 标识

	// 解析相关
	ResolutionSource      string `json:"resolutionSource"`
	AutomaticallyResolved bool   `json:"automaticallyResolved,omitempty"` // 是否自动解析
	AutomaticallyActive   bool   `json:"automaticallyActive,omitempty"`   // 是否自动激活
	ManualActivation      bool   `json:"manualActivation,omitempty"`      // 是否手动激活

	// 图片
	Image string `json:"image,omitempty"`
	Icon  string `json:"icon,omitempty"`

	// 市场创建者
	MarketMakerAddress string `json:"marketMakerAddress,omitempty"` // 市场创建者地址

	// 订单簿配置
	ClearBookOnStart bool `json:"clearBookOnStart,omitempty"` // 开始时清空订单簿

	// GMP 相关
	ShowGmpSeries  bool `json:"showGmpSeries,omitempty"`  // 显示 GMP 系列
	ShowGmpOutcome bool `json:"showGmpOutcome,omitempty"` // 显示 GMP 结果

	// 其他配置
	GroupItemThreshold string `json:"groupItemThreshold,omitempty"` // 组项目阈值

	// 奖励配置
	RewardsMinSize        float64 `json:"rewardsMinSize,omitempty"`        // 奖励最小数量
	RewardsMaxSpread      float64 `json:"rewardsMaxSpread,omitempty"`      // 奖励最大价差
	HoldingRewardsEnabled bool    `json:"holdingRewardsEnabled,omitempty"` // 是否启用持仓奖励

	// 系统配置
	Cyom                         bool `json:"cyom,omitempty"`                         // CYOM 标识
	PagerDutyNotificationEnabled bool `json:"pagerDutyNotificationEnabled,omitempty"` // PagerDuty 通知启用
	PendingDeployment            bool `json:"pendingDeployment,omitempty"`            // 待部署
	Deploying                    bool `json:"deploying,omitempty"`                    // 部署中
	RfqEnabled                   bool `json:"rfqEnabled,omitempty"`                   // RFQ 启用
	RequiresTranslation          bool `json:"requiresTranslation,omitempty"`          // 需要翻译

	// 竞争度
	Competitive float64 `json:"competitive,omitempty"` // 竞争度分数 (0-1)

	// 其他
	Spread         float64 `json:"spread,omitempty"`
	BestBid        float64 `json:"bestBid,omitempty"`
	BestAsk        float64 `json:"bestAsk,omitempty"`
	LastTradePrice float64 `json:"lastTradePrice,omitempty"`

	// 事件信息（数组）
	Events []MarketEvent `json:"events,omitempty"`
}

// Token 代币信息
type Token struct {
	TokenID string `json:"token_id"`
	Outcome string `json:"outcome"` // "Yes" 或 "No"
	Price   string `json:"price,omitempty"`
	Winner  bool   `json:"winner"`
}

// MarketEvent 市场事件信息（events 数组中的元素）
type MarketEvent struct {
	ID                    string  `json:"id"`
	Ticker                string  `json:"ticker,omitempty"`
	Slug                  string  `json:"slug"`
	Title                 string  `json:"title"`
	Description           string  `json:"description,omitempty"`
	ResolutionSource      string  `json:"resolutionSource,omitempty"`
	StartDate             string  `json:"startDate,omitempty"`
	CreationDate          string  `json:"creationDate,omitempty"`
	EndDate               string  `json:"endDate"`
	Image                 string  `json:"image,omitempty"`
	Icon                  string  `json:"icon,omitempty"`
	Active                bool    `json:"active"`
	Closed                bool    `json:"closed"`
	Archived              bool    `json:"archived"`
	New                   bool    `json:"new"`
	Featured              bool    `json:"featured"`
	Restricted            bool    `json:"restricted,omitempty"`
	Liquidity             float64 `json:"liquidity,omitempty"`
	LiquidityAmm          float64 `json:"liquidityAmm,omitempty"`
	LiquidityClob         float64 `json:"liquidityClob,omitempty"`
	Volume                float64 `json:"volume,omitempty"`
	OpenInterest          float64 `json:"openInterest,omitempty"`
	CreatedAt             string  `json:"createdAt,omitempty"`
	UpdatedAt             string  `json:"updatedAt,omitempty"`
	Competitive           float64 `json:"competitive,omitempty"`
	EnableOrderBook       bool    `json:"enableOrderBook,omitempty"`
	NegRisk               bool    `json:"negRisk,omitempty"`
	CommentCount          int     `json:"commentCount,omitempty"`
	Cyom                  bool    `json:"cyom,omitempty"`
	ClosedTime            string  `json:"closedTime,omitempty"`
	ShowAllOutcomes       bool    `json:"showAllOutcomes,omitempty"`
	ShowMarketImages      bool    `json:"showMarketImages,omitempty"`
	EnableNegRisk         bool    `json:"enableNegRisk,omitempty"`
	AutomaticallyResolved bool    `json:"automaticallyResolved,omitempty"`
	AutomaticallyActive   bool    `json:"automaticallyActive,omitempty"`
	StartTime             string  `json:"startTime,omitempty"`
	SeriesSlug            string  `json:"seriesSlug,omitempty"`
	NegRiskAugmented      bool    `json:"negRiskAugmented,omitempty"`
	PendingDeployment     bool    `json:"pendingDeployment,omitempty"`
	Deploying             bool    `json:"deploying,omitempty"`
	RequiresTranslation   bool    `json:"requiresTranslation,omitempty"`
}

// Tag 标签信息
type Tag struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Slug      string `json:"slug"`
	ForceShow bool   `json:"forceShow"`
	ForceHide bool   `json:"forceHide"`
}

// MarketListParams 市场列表查询参数
type MarketListParams struct {
	Limit      int    `url:"limit,omitempty"`
	Offset     int    `url:"offset,omitempty"`
	NextCursor string `url:"next_cursor,omitempty"`

	// 筛选条件
	Active   *bool `url:"active,omitempty"`
	Closed   *bool `url:"closed,omitempty"`
	Archived *bool `url:"archived,omitempty"`
	New      *bool `url:"new,omitempty"`
	Featured *bool `url:"featured,omitempty"`
	NegRisk  *bool `url:"neg_risk,omitempty"`

	// 分类筛选
	Slug     string `url:"slug,omitempty"`     // 市场 slug
	TagSlug  string `url:"tag_slug,omitempty"` // 标签 slug
	Category string `url:"category,omitempty"`

	// 排序
	Order     string `url:"order,omitempty"` // volume, liquidity, end_date_min, created_at
	Ascending bool   `url:"ascending,omitempty"`

	// 时间筛选
	StartDateMin string `url:"start_date_min,omitempty"`
	StartDateMax string `url:"start_date_max,omitempty"`
	EndDateMin   string `url:"end_date_min,omitempty"`
	EndDateMax   string `url:"end_date_max,omitempty"`

	// 搜索
	TextQuery string `url:"text_query,omitempty"` // 文本搜索
}

// MarketListResponse 市场列表响应
type MarketListResponse struct {
	Data       []Market `json:"data,omitempty"`
	NextCursor string   `json:"next_cursor,omitempty"`
	Limit      int      `json:"limit,omitempty"`
	Count      int      `json:"count,omitempty"`
}

// GetOutcomePrices 解析 outcomePrices 字符串
func (m *Market) GetOutcomePrices() ([]decimal.Decimal, error) {
	if m.OutcomePrices == "" {
		return nil, nil
	}

	var prices []string
	if err := json.Unmarshal([]byte(m.OutcomePrices), &prices); err != nil {
		// 尝试解析为逗号分隔格式
		prices = splitString(m.OutcomePrices, ",")
	}

	result := make([]decimal.Decimal, 0, len(prices))
	for _, p := range prices {
		d, err := decimal.NewFromString(p)
		if err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, nil
}

// GetClobTokenIDs 解析 clobTokenIds 字符串
func (m *Market) GetClobTokenIDs() []string {
	if m.ClobTokenIds == "" {
		return nil
	}

	var ids []string
	if err := json.Unmarshal([]byte(m.ClobTokenIds), &ids); err != nil {
		// 尝试解析为逗号分隔格式
		ids = splitString(m.ClobTokenIds, ",")
	}
	return ids
}

// GetEndDate 解析结束日期
// 优先使用 EndDate (RFC3339 格式，如 "2026-01-15T15:45:00Z")
// 如果不存在，则使用 EndDateIso (日期格式，如 "2026-01-15")
func (m *Market) GetEndDate() (time.Time, error) {
	if m.EndDate != "" {
		// 尝试解析 RFC3339 格式
		if t, err := time.Parse(time.RFC3339, m.EndDate); err == nil {
			return t, nil
		}
		// 如果失败，尝试其他常见格式
		if t, err := time.Parse("2006-01-02T15:04:05Z07:00", m.EndDate); err == nil {
			return t, nil
		}
	}
	if m.EndDateIso != "" {
		// EndDateIso 可能是日期格式 "2026-01-15"，需要补全时间
		if t, err := time.Parse("2006-01-02", m.EndDateIso); err == nil {
			return t, nil
		}
		// 也可能是 RFC3339 格式
		if t, err := time.Parse(time.RFC3339, m.EndDateIso); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse end date from EndDate=%q or EndDateIso=%q", m.EndDate, m.EndDateIso)
}

// GetStartDate 解析开始日期
// 优先使用 StartDate (RFC3339 格式)
// 如果不存在，则使用 StartDateIso (日期格式)
func (m *Market) GetStartDate() (time.Time, error) {
	if m.StartDate != "" {
		if t, err := time.Parse(time.RFC3339, m.StartDate); err == nil {
			return t, nil
		}
		if t, err := time.Parse("2006-01-02T15:04:05Z07:00", m.StartDate); err == nil {
			return t, nil
		}
	}
	if m.StartDateIso != "" {
		if t, err := time.Parse("2006-01-02", m.StartDateIso); err == nil {
			return t, nil
		}
		if t, err := time.Parse(time.RFC3339, m.StartDateIso); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unable to parse start date from StartDate=%q or StartDateIso=%q", m.StartDate, m.StartDateIso)
}

// GetEventStartTime 解析事件开始时间
func (m *Market) GetEventStartTime() (time.Time, error) {
	if m.EventStartTime == "" {
		return time.Time{}, fmt.Errorf("eventStartTime is empty")
	}
	if t, err := time.Parse(time.RFC3339, m.EventStartTime); err == nil {
		return t, nil
	}
	if t, err := time.Parse("2006-01-02T15:04:05Z07:00", m.EventStartTime); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("unable to parse eventStartTime: %q", m.EventStartTime)
}

// IsActive 判断市场是否活跃
func (m *Market) IsActive() bool {
	return m.Active && !m.Closed && !m.Archived
}

// IsNegRisk 判断是否为 NegRisk 市场
func (m *Market) IsNegRisk() bool {
	return m.NegRisk
}

// GetYesToken 获取 YES token
func (m *Market) GetYesToken() *Token {
	for i := range m.Tokens {
		if m.Tokens[i].Outcome == "Yes" {
			return &m.Tokens[i]
		}
	}
	return nil
}

// GetNoToken 获取 NO token
func (m *Market) GetNoToken() *Token {
	for i := range m.Tokens {
		if m.Tokens[i].Outcome == "No" {
			return &m.Tokens[i]
		}
	}
	return nil
}

// splitString 分割字符串
func splitString(s, sep string) []string {
	if s == "" {
		return nil
	}
	result := make([]string, 0)
	for _, part := range split(s, sep) {
		if trimmed := trim(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func split(s, sep string) []string {
	if s == "" {
		return nil
	}
	result := make([]string, 0, 8)
	start := 0
	for i := 0; i < len(s); i++ {
		if i+len(sep) <= len(s) && s[i:i+len(sep)] == sep {
			result = append(result, s[start:i])
			start = i + len(sep)
			i += len(sep) - 1
		}
	}
	result = append(result, s[start:])
	return result
}

func trim(s string) string {
	start := 0
	end := len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}

// BoolPtr 返回 bool 指针
func BoolPtr(b bool) *bool {
	return &b
}
