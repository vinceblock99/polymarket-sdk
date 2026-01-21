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
	MarketID          string    `json:"market_id"`
	MarketSlug        string    `json:"market_slug"`
	StartedAt         time.Time `json:"started_at"`
	EndedAt           time.Time `json:"ended_at"`
	OrdersPlaced      int       `json:"orders_placed"`
	HedgeOrdersPlaced int       `json:"hedge_orders_placed"`
	TradesProcessed   int       `json:"trades_processed"`
	MergeCount        int       `json:"merge_count"`
	TotalMerged       int64     `json:"total_merged"`
	MergeProfit       string    `json:"merge_profit"`
	FailureCount      int       `json:"failure_count"`
	EndReason         string    `json:"end_reason"`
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

	filename := fmt.Sprintf("market_%s_%s.json", stats.MarketID, stats.EndedAt.Format("20060102_150405"))
	path := filepath.Join(dir, filename)
	payload, err := json.MarshalIndent(stats, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, payload, 0o644)
}
