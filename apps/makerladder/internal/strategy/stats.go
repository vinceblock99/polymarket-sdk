package strategy

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// EngineStats captures per-market summary.
type EngineStats struct {
	// 市场信息
	MarketID       string `json:"market_id"`
	MarketSlug     string `json:"market_slug"`
	EventStartTime string `json:"event_start_time"` // 市场开始时间
	EventEndTime   string `json:"event_end_time"`   // 市场结束时间

	// 持仓统计
	UpSize       int64  `json:"up_size"`        // UP 持仓数量
	UpAvgPrice   string `json:"up_avg_price"`   // UP 均价 (4位小数)
	DownSize     int64  `json:"down_size"`      // DOWN 持仓数量
	DownAvgPrice string `json:"down_avg_price"` // DOWN 均价 (4位小数)

	// 订单统计
	OrdersPlaced      int `json:"orders_placed"`       // 网格订单数
	HedgeOrdersPlaced int `json:"hedge_orders_placed"` // 对冲订单数
	TradesProcessed   int `json:"trades_processed"`    // 已处理成交数

	// Merge 统计
	MergeCount  int    `json:"merge_count"`  // merge 操作次数
	TotalMerged int64  `json:"total_merged"` // 累计 merge 数量 (shares)
	MergeProfit string `json:"merge_profit"` // merge 利润 = size * (1 - upCost - downCost)

	// 运行状态
	FailureCount int       `json:"failure_count"` // 连续失败次数 (触发熔断前累计)
	EndReason    string    `json:"end_reason"`    // 结束原因
	StartedAt    time.Time `json:"started_at"`    // 引擎启动时间
	EndedAt      time.Time `json:"ended_at"`      // 引擎结束时间
}

func (e *Engine) writeStats(reason string) {
	e.statsMu.Lock()
	stats := e.stats
	e.statsMu.Unlock()

	if stats.MarketID == "" {
		return
	}

	e.failMu.Lock()
	stats.FailureCount = e.failures
	e.failMu.Unlock()

	// Collect position statistics
	if e.position != nil {
		stats.UpSize = e.position.UpSize()
		stats.UpAvgPrice = e.position.UpAvg().Round(4).String()
		stats.DownSize = e.position.DownSize()
		stats.DownAvgPrice = e.position.DownAvg().Round(4).String()
	}

	// Collect market event times
	if info := e.getMarketInfo(); info != nil {
		stats.EventStartTime = info.Start.Format(time.DateTime)
		stats.EventEndTime = info.End.Format(time.DateTime)
	}

	// Collect merge statistics
	if e.mergeMgr != nil {
		totalMerged, totalProfit, mergeCount := e.mergeMgr.Stats()
		stats.TotalMerged = totalMerged
		stats.MergeProfit = totalProfit.String()
		stats.MergeCount = mergeCount
	}

	stats.EndedAt = time.Now().UTC()
	stats.EndReason = reason

	dir := filepath.Join("apps", "makerladder", "logs/stats")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}

	filename := fmt.Sprintf("market_%s.json", stats.MarketID)
	path := filepath.Join(dir, filename)
	payload, err := json.MarshalIndent(stats, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, payload, 0o644)
}
