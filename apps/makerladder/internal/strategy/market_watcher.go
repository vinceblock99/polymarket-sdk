package strategy

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	polymarket "github.com/polymarket/go-sdk"
	"github.com/polymarket/go-sdk/pkg/logger"
)

// MarketSnapshot caches market timing and status.
type MarketSnapshot struct {
	MarketID        string
	Start           time.Time
	End             time.Time
	AcceptingOrders bool
	Active          bool
	UpdatedAt       time.Time
	Err             error
}

// MarketWatcher polls market metadata for timing decisions.
type MarketWatcher struct {
	sdk          *polymarket.SDK
	marketID     string
	pollInterval time.Duration

	mu       sync.RWMutex
	snapshot MarketSnapshot
}

func NewMarketWatcher(sdk *polymarket.SDK, marketID string, pollInterval time.Duration) *MarketWatcher {
	return &MarketWatcher{
		sdk:          sdk,
		marketID:     marketID,
		pollInterval: pollInterval,
	}
}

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

func (w *MarketWatcher) GetSnapshot() MarketSnapshot {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.snapshot
}

// UpdateMarketID updates the market ID and triggers an immediate refresh.
func (w *MarketWatcher) UpdateMarketID(ctx context.Context, marketID string) {
	w.mu.Lock()
	w.marketID = marketID
	w.snapshot = MarketSnapshot{} // Clear snapshot
	w.mu.Unlock()

	// Trigger immediate refresh instead of waiting for next poll cycle
	go w.refresh(ctx)
}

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

	// Double check we are still watching the same market before updating
	w.mu.RLock()
	stillWatching := w.marketID == currentID
	w.mu.RUnlock()

	if !stillWatching {
		return
	}

	if err != nil {
		w.updateSnapshot(MarketSnapshot{
			MarketID:  currentID,
			UpdatedAt: time.Now().UTC(),
			Err:       err,
		})
		logger.Warn("[market_watcher] fetch failed", "market_id", currentID, "error", err)
		return
	}

	start, startErr := market.GetStartTime()
	end, endErr := market.GetEndTime()

	// Collect all parsing errors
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

	w.updateSnapshot(MarketSnapshot{
		MarketID:        currentID,
		Start:           start,
		End:             end,
		AcceptingOrders: market.AcceptingOrders,
		Active:          market.Active,
		UpdatedAt:       time.Now().UTC(),
		Err:             parseErr,
	})
}

func (w *MarketWatcher) updateSnapshot(snapshot MarketSnapshot) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.snapshot = snapshot
}
