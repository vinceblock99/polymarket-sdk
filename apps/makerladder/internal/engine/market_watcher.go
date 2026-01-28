package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/pkg/logger"
)

// ============================================================================
// 市场监控
// ============================================================================

// MarketSnapshot 市场快照，缓存市场时间和状态
type MarketSnapshot struct {
	MarketID        string
	Start           time.Time
	End             time.Time
	AcceptingOrders bool
	Active          bool
	UpdatedAt       time.Time
	Err             error
}

// MarketWatcher 市场监控器
// 定期轮询市场元数据，为状态机提供时间决策依据
type MarketWatcher struct {
	sdk          *polymarket.SDK
	marketID     string
	pollInterval time.Duration

	mu           sync.RWMutex
	snapshot     MarketSnapshot
	lastError    bool   // 上次刷新是否有错误，用于恢复日志
	lastErrorMsg string // 上次错误消息，用于去重
}

// NewMarketWatcher 创建市场监控器
func NewMarketWatcher(sdk *polymarket.SDK, marketID string, pollInterval time.Duration) *MarketWatcher {
	return &MarketWatcher{
		sdk:          sdk,
		marketID:     marketID,
		pollInterval: pollInterval,
	}
}

// Start 启动市场监控
func (w *MarketWatcher) Start(ctx context.Context) {
	w.refresh(ctx)

	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			w.refresh(ctx)
		case <-ctx.Done():
			return
		}
	}
}

// GetSnapshot 获取当前市场快照
func (w *MarketWatcher) GetSnapshot() MarketSnapshot {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.snapshot
}

// UpdateMarketID 更新市场 ID 并立即刷新
func (w *MarketWatcher) UpdateMarketID(ctx context.Context, marketID string) {
	w.mu.Lock()
	w.marketID = marketID
	w.snapshot = MarketSnapshot{} // 清空快照
	w.mu.Unlock()

	// 立即刷新，不等待下一个轮询周期
	go w.refresh(ctx)
}

// refresh 刷新市场数据
func (w *MarketWatcher) refresh(ctx context.Context) {
	if w.sdk == nil || w.sdk.Markets == nil {
		return
	}

	w.mu.RLock()
	currentID := w.marketID
	w.mu.RUnlock()

	if currentID == "" {
		return
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	market, err := w.sdk.Markets.GetMarket(reqCtx, currentID)

	// 再次检查是否仍在监控同一市场
	w.mu.RLock()
	stillWatching := w.marketID == currentID
	w.mu.RUnlock()

	if !stillWatching {
		return
	}

	if err != nil {
		errMsg := err.Error()
		w.mu.Lock()
		w.snapshot = MarketSnapshot{
			MarketID:  currentID,
			UpdatedAt: time.Now().UTC(),
			Err:       err,
		}
		// 错误去重：只在错误消息变化时输出日志
		shouldLog := errMsg != w.lastErrorMsg
		w.lastError = true
		w.lastErrorMsg = errMsg
		w.mu.Unlock()
		if shouldLog {
			logger.Warn("[market_watcher] fetch failed", "market_id", currentID, "error", err)
		}
		return
	}

	// 检查是否从错误状态恢复
	w.mu.RLock()
	wasError := w.lastError
	w.mu.RUnlock()
	if wasError {
		logger.Info("[market_watcher] recovered from error", "market_id", currentID)
	}

	start, startErr := market.GetStartTime()
	end, endErr := market.GetEndTime()

	// 收集所有解析错误
	var parseErrs []error
	if startErr != nil {
		logger.Warn("[market_watcher] start date missing, defaulting to now", "market_id", currentID, "error", startErr)
		start = time.Now().UTC()
		parseErrs = append(parseErrs, fmt.Errorf("start: %w", startErr))
	}
	if endErr != nil {
		logger.Warn("[market_watcher] end date missing", "market_id", currentID, "error", endErr)
		parseErrs = append(parseErrs, fmt.Errorf("end: %w", endErr))
	}

	var parseErr error
	if len(parseErrs) > 0 {
		parseErr = errors.Join(parseErrs...)
	}

	w.mu.Lock()
	w.snapshot = MarketSnapshot{
		MarketID:        currentID,
		Start:           start,
		End:             end,
		AcceptingOrders: market.AcceptingOrders,
		Active:          market.Active,
		UpdatedAt:       time.Now().UTC(),
		Err:             parseErr,
	}
	w.lastError = false
	w.lastErrorMsg = "" // 清空错误消息记录
	w.mu.Unlock()
}
