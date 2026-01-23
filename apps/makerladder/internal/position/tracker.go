package position

import (
	"sync"

	"github.com/shopspring/decimal"
)

// Tracker keeps local position state.
type Tracker struct {
	mu sync.RWMutex

	upSize   int64
	downSize int64

	upAvg   decimal.Decimal
	downAvg decimal.Decimal
}

func NewTracker() *Tracker {
	return &Tracker{
		upAvg:   decimal.Zero,
		downAvg: decimal.Zero,
	}
}

// UpdateFromTrade updates the position given a buy fill.
func (t *Tracker) UpdateFromTrade(side string, size int64, price decimal.Decimal) {
	t.mu.Lock()
	defer t.mu.Unlock()

	switch side {
	case "UP":
		t.upAvg = weightedAvg(t.upAvg, t.upSize, price, size)
		t.upSize += size
	case "DOWN":
		t.downAvg = weightedAvg(t.downAvg, t.downSize, price, size)
		t.downSize += size
	}
}

// ApplyTrade applies a BUY/SELL trade to positions.
func (t *Tracker) ApplyTrade(outcome string, side string, size int64, price decimal.Decimal) {
	switch side {
	case "BUY":
		t.UpdateFromTrade(outcome, size, price)
	case "SELL":
		t.reducePosition(outcome, size)
	}
}

func (t *Tracker) GetNetPosition() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.upSize - t.downSize
}

func (t *Tracker) IsBalanced() bool {
	return t.GetNetPosition() == 0
}

func (t *Tracker) UpSize() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.upSize
}

func (t *Tracker) DownSize() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.downSize
}

func (t *Tracker) UpAvg() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.upAvg
}

func (t *Tracker) DownAvg() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.downAvg
}

// SyncFromBalances updates sizes using on-chain/API balances.
// The average price is preserved as much as possible:
// - If remote balance > local, we assume new buys at unknown price (preserve existing avg)
// - If remote balance < local, we assume sells (proportionally reduce, preserve avg)
// - If remote balance == 0, reset avg to zero
// - Small differences (within tolerance) are ignored to avoid drift from rounding
func (t *Tracker) SyncFromBalances(upSize, downSize int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	const syncTolerance int64 = 1 // Ignore differences <= 1 due to rounding

	// Sync UP position
	upDiff := upSize - t.upSize
	if abs(upDiff) > syncTolerance {
		if upSize == 0 {
			// Position fully closed
			t.upAvg = decimal.Zero
		}
		// Otherwise preserve average price (new buys or partial sells don't change avg)
		t.upSize = upSize
	}

	// Sync DOWN position
	downDiff := downSize - t.downSize
	if abs(downDiff) > syncTolerance {
		if downSize == 0 {
			// Position fully closed
			t.downAvg = decimal.Zero
		}
		// Otherwise preserve average price
		t.downSize = downSize
	}
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

func weightedAvg(oldAvg decimal.Decimal, oldSize int64, price decimal.Decimal, newSize int64) decimal.Decimal {
	totalSize := oldSize + newSize
	if totalSize == 0 {
		return decimal.Zero
	}
	total := oldAvg.Mul(decimal.NewFromInt(oldSize)).Add(price.Mul(decimal.NewFromInt(newSize)))
	return total.Div(decimal.NewFromInt(totalSize))
}

func (t *Tracker) reducePosition(side string, size int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	switch side {
	case "UP":
		t.upSize -= size
		if t.upSize <= 0 {
			t.upSize = 0
			t.upAvg = decimal.Zero
		}
	case "DOWN":
		t.downSize -= size
		if t.downSize <= 0 {
			t.downSize = 0
			t.downAvg = decimal.Zero
		}
	}
}

// ReduceBoth reduces both UP and DOWN positions by the given size.
// Used after a successful merge operation.
func (t *Tracker) ReduceBoth(size int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.upSize -= size
	if t.upSize <= 0 {
		t.upSize = 0
		t.upAvg = decimal.Zero
	}

	t.downSize -= size
	if t.downSize <= 0 {
		t.downSize = 0
		t.downAvg = decimal.Zero
	}
}

// Reset clears all position data.
// Used when switching to a new market.
func (t *Tracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.upSize = 0
	t.downSize = 0
	t.upAvg = decimal.Zero
	t.downAvg = decimal.Zero
}
