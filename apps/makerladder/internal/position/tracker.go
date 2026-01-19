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
// Avg prices are reset if size changes to avoid stale cost basis.
func (t *Tracker) SyncFromBalances(upSize, downSize int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if t.upSize != upSize {
		t.upSize = upSize
		t.upAvg = decimal.Zero
	}
	if t.downSize != downSize {
		t.downSize = downSize
		t.downAvg = decimal.Zero
	}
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
