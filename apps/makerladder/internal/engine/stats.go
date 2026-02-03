package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// ============================================================================
// 统计定义
// ============================================================================

// EngineStats 引擎统计信息，每个市场周期的摘要
type EngineStats struct {
	// 市场信息
	MarketID       string `json:"market_id"`
	MarketSlug     string `json:"market_slug"`
	ConditionID    string `json:"condition_id,omitempty"`  // 市场 conditionID
	UpTokenID      string `json:"up_token_id,omitempty"`   // UP token ID
	DownTokenID    string `json:"down_token_id,omitempty"` // DOWN token ID
	EventStartTime string `json:"event_start_time"`        // 市场开始时间
	EventEndTime   string `json:"event_end_time"`          // 市场结束时间

	// 持仓统计
	UpSize       int64  `json:"up_size"`        // UP 持仓数量
	UpAvgPrice   string `json:"up_avg_price"`   // UP 均价 (4位小数)
	DownSize     int64  `json:"down_size"`      // DOWN 持仓数量
	DownAvgPrice string `json:"down_avg_price"` // DOWN 均价 (4位小数)

	// 资金投入统计 (USDC)
	UpCostUSDC    string `json:"up_cost_usdc"`    // UP 买入总成本 = UpSize * UpAvgPrice
	DownCostUSDC  string `json:"down_cost_usdc"`  // DOWN 买入总成本 = DownSize * DownAvgPrice
	TotalCostUSDC string `json:"total_cost_usdc"` // 总投入 = UpCost + DownCost

	// 订单统计
	OrdersPlaced      int `json:"orders_placed"`       // 网格订单数
	HedgeOrdersPlaced int `json:"hedge_orders_placed"` // 对冲订单数
	TradesProcessed   int `json:"trades_processed"`    // 已处理成交数

	// Merge 统计
	MergeCount  int    `json:"merge_count"`  // merge 操作次数
	TotalMerged int64  `json:"total_merged"` // 累计 merge 数量 (shares)
	MergeProfit string `json:"merge_profit"` // merge 利润 = size * (1 - upCost - downCost)

	// 盈亏统计
	RealizedPnL   string `json:"realized_pnl"`   // 已实现盈亏 (来自 merge)
	UnrealizedPnL string `json:"unrealized_pnl"` // 未实现盈亏 (剩余仓位估算)
	TotalPnL      string `json:"total_pnl"`      // 总盈亏 = Realized + Unrealized

	// 风险指标
	MaxNetExposure int64 `json:"max_net_exposure"` // 最大净敞口 (期间峰值)

	// 运行状态
	FailureCount int       `json:"failure_count"` // 连续失败次数 (触发熔断前累计)
	EndReason    string    `json:"end_reason"`    // 结束原因
	StartedAt    time.Time `json:"started_at"`    // 引擎启动时间
	EndedAt      time.Time `json:"ended_at"`      // 引擎结束时间

	// Redeem 统计
	RedeemStatus string `json:"redeem_status,omitempty"` // 赎回状态: success/failed/skipped/pending
	RedeemAmount int64  `json:"redeem_amount,omitempty"` // 赎回数量

	// 内部字段，不序列化
	logDir string `json:"-"` // 日志目录，用于 WriteToFile
}

// SetLogDir 设置日志目录
func (s *EngineStats) SetLogDir(dir string) {
	s.logDir = dir
}

// WriteToFile 将统计信息写入文件
func (s *EngineStats) WriteToFile() error {
	if s.MarketID == "" {
		return nil
	}

	// 使用配置的日志目录，如果未设置则使用默认值
	baseDir := s.logDir
	if baseDir == "" {
		baseDir = "apps/makerladder/logs"
	}

	dir := filepath.Join(baseDir, "stats")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	filename := fmt.Sprintf("market_%s.json", s.MarketID)
	path := filepath.Join(dir, filename)
	payload, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, payload, 0o644)
}
