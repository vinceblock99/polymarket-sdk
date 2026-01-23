package position

import (
	"sync"

	"github.com/shopspring/decimal"
)

// Tracker keeps local position state.
//
// 区分 MATCHED 和 MINED 状态:
//   - upSize/downSize: 基于 MATCHED 事件更新，用于 hedge 计算 (GetNetPosition)
//   - minedUpSize/minedDownSize: 基于 MINED 事件更新，用于 merge 计算 (实际链上 token)
//
// MATCHED 是订单撮合成功，MINED 是交易上链确认 (约 15 秒延迟)
type Tracker struct {
	mu sync.RWMutex

	// MATCHED 状态的仓位，用于 hedge 计算
	upSize   int64
	downSize int64

	upAvg   decimal.Decimal
	downAvg decimal.Decimal

	// MINED 状态的仓位，用于 merge 计算
	// 只有上链后的 token 才能进行 merge 操作
	minedUpSize   int64
	minedDownSize int64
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

// MinedUpSize returns the MINED (on-chain confirmed) UP position size.
func (t *Tracker) MinedUpSize() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.minedUpSize
}

// MinedDownSize returns the MINED (on-chain confirmed) DOWN position size.
func (t *Tracker) MinedDownSize() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.minedDownSize
}

// MergeableSize returns the amount of tokens that can be merged.
// Only MINED (on-chain confirmed) tokens can be merged.
func (t *Tracker) MergeableSize() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.minedUpSize < t.minedDownSize {
		return t.minedUpSize
	}
	return t.minedDownSize
}

// ApplyMinedTrade applies a MINED trade event to the mined position counters.
// This should be called when a Trade message with status=MINED is received.
func (t *Tracker) ApplyMinedTrade(outcome string, side string, size int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	switch side {
	case "BUY":
		switch outcome {
		case "UP":
			t.minedUpSize += size
		case "DOWN":
			t.minedDownSize += size
		}
	case "SELL":
		switch outcome {
		case "UP":
			t.minedUpSize -= size
			if t.minedUpSize < 0 {
				t.minedUpSize = 0
			}
		case "DOWN":
			t.minedDownSize -= size
			if t.minedDownSize < 0 {
				t.minedDownSize = 0
			}
		}
	}
}

// ReduceMinedBoth reduces both MINED UP and DOWN positions by the given size.
// Used after a successful merge operation.
func (t *Tracker) ReduceMinedBoth(size int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.minedUpSize -= size
	if t.minedUpSize < 0 {
		t.minedUpSize = 0
	}

	t.minedDownSize -= size
	if t.minedDownSize < 0 {
		t.minedDownSize = 0
	}
}

// SyncFromBalances updates sizes using on-chain/API balances.
// The average price is preserved as much as possible:
// - If remote balance > local, we assume new buys at unknown price (preserve existing avg)
// - If remote balance < local, we assume sells (proportionally reduce, preserve avg)
// - If remote balance == 0, reset avg to zero
// - Small differences (within tolerance) are ignored to avoid drift from rounding
//
// Note: On-chain balances represent MINED state, so mined sizes are also synced.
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
	// On-chain balance = MINED state
	t.minedUpSize = upSize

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
	// On-chain balance = MINED state
	t.minedDownSize = downSize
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
// Reduces both MATCHED and MINED position counters.
func (t *Tracker) ReduceBoth(size int64) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// Reduce MATCHED positions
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

	// Reduce MINED positions
	t.minedUpSize -= size
	if t.minedUpSize < 0 {
		t.minedUpSize = 0
	}

	t.minedDownSize -= size
	if t.minedDownSize < 0 {
		t.minedDownSize = 0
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
	t.minedUpSize = 0
	t.minedDownSize = 0
}
