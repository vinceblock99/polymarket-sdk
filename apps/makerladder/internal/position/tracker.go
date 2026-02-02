package position

import (
	"sync"

	"github.com/shopspring/decimal"
)

// Tracker 仓位追踪器
//
// 区分 MATCHED 和 MINED 状态:
//   - upSize/downSize: 基于 MATCHED 事件更新，用于 hedge 计算 (GetNetPosition)
//   - minedUpSize/minedDownSize: 基于 MINED 事件更新，用于 merge/sell 计算 (实际链上 token)
//
// 状态说明:
//   - MATCHED: 订单撮合成功，此时可以开始对冲
//   - MINED: 交易上链确认 (约 15 秒延迟)，此时 token 实际可用于 merge 或卖出
type Tracker struct {
	mu sync.RWMutex

	// MATCHED 状态的仓位，用于 hedge 计算
	// 使用 decimal.Decimal 保留小数精度，避免 parseSize 截断导致的统计错误
	upSize   decimal.Decimal
	downSize decimal.Decimal

	// 加权平均价格，用于 endgame 判断是否盈利卖出
	upAvg   decimal.Decimal
	downAvg decimal.Decimal

	// MINED 状态的仓位，用于 merge 和 endgame sell 计算
	// 只有上链后的 token 才能进行 merge 操作或卖出
	// 使用 decimal.Decimal 保留小数精度
	minedUpSize   decimal.Decimal
	minedDownSize decimal.Decimal
}

// NewTracker 创建仓位追踪器
func NewTracker() *Tracker {
	return &Tracker{
		upSize:        decimal.Zero,
		downSize:      decimal.Zero,
		upAvg:         decimal.Zero,
		downAvg:       decimal.Zero,
		minedUpSize:   decimal.Zero,
		minedDownSize: decimal.Zero,
	}
}

// ============================================================================
// MATCHED 仓位操作 (用于 hedge 计算)
// ============================================================================

// ApplyTrade 应用成交事件到仓位
//
// 参数:
//   - outcome: "UP" 或 "DOWN"
//   - side: "BUY" 或 "SELL"
//   - size: 成交数量 (必须 > 0)
//   - price: 成交价格
//
// 注意: 此方法更新 MATCHED 仓位，MINED 仓位通过 ApplyMinedTrade 单独更新
func (t *Tracker) ApplyTrade(outcome string, side string, size decimal.Decimal, price decimal.Decimal) {
	if size.LessThanOrEqual(decimal.Zero) {
		return // 忽略无效 size
	}

	switch side {
	case "BUY":
		t.addPosition(outcome, size, price)
	case "SELL":
		t.reducePosition(outcome, size)
	}
}

// addPosition 增加仓位 (BUY)
// 参数 outcome 为 "UP" 或 "DOWN"
func (t *Tracker) addPosition(outcome string, size decimal.Decimal, price decimal.Decimal) {
	if size.LessThanOrEqual(decimal.Zero) {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	switch outcome {
	case "UP":
		t.upAvg = weightedAvg(t.upAvg, t.upSize, price, size)
		t.upSize = t.upSize.Add(size)
	case "DOWN":
		t.downAvg = weightedAvg(t.downAvg, t.downSize, price, size)
		t.downSize = t.downSize.Add(size)
	}
}

// reducePosition 减少仓位 (SELL)
// 参数 outcome 为 "UP" 或 "DOWN"
func (t *Tracker) reducePosition(outcome string, size decimal.Decimal) {
	if size.LessThanOrEqual(decimal.Zero) {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	switch outcome {
	case "UP":
		t.upSize = t.upSize.Sub(size)
		if t.upSize.LessThanOrEqual(decimal.Zero) {
			t.upSize = decimal.Zero
			t.upAvg = decimal.Zero
		}
	case "DOWN":
		t.downSize = t.downSize.Sub(size)
		if t.downSize.LessThanOrEqual(decimal.Zero) {
			t.downSize = decimal.Zero
			t.downAvg = decimal.Zero
		}
	}
}

// GetNetPosition 获取净仓位 (基于 MATCHED)
//
// 净仓位 = upSize - downSize，反映未配平的铺单敞口:
//   - > 0: 有未配平的 UP 铺单 (需要买 DOWN 对冲)
//   - < 0: 有未配平的 DOWN 铺单 (需要买 UP 对冲)
//   - = 0: 全部配平，可以 merge
//
// 时序说明:
//   - 对冲单价格档位比铺单高，所以会优先成交
//   - 不可能同时存在未配平的 UP 铺单和未配平的 DOWN 铺单
//   - 净敞口永远只来自最新一侧的未对冲铺单
func (t *Tracker) GetNetPosition() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.upSize.Sub(t.downSize)
}

// IsBalanced 检查仓位是否平衡 (基于 MATCHED)
func (t *Tracker) IsBalanced() bool {
	return t.GetNetPosition().IsZero()
}

// UpSize 获取 UP 仓位 (MATCHED)
func (t *Tracker) UpSize() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.upSize
}

// DownSize 获取 DOWN 仓位 (MATCHED)
func (t *Tracker) DownSize() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.downSize
}

// UpAvg 获取 UP 仓位的加权平均价格
func (t *Tracker) UpAvg() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.upAvg
}

// DownAvg 获取 DOWN 仓位的加权平均价格
func (t *Tracker) DownAvg() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.downAvg
}

// ============================================================================
// MINED 仓位操作 (用于 merge 和 endgame sell 计算)
// ============================================================================

// ApplyMinedTrade 应用 MINED 事件到仓位
//
// 当 Trade 消息 status=MINED 时调用此方法
// MINED 表示交易已上链，token 实际可用
//
// 参数:
//   - outcome: "UP" 或 "DOWN"
//   - side: "BUY" 或 "SELL"
//   - size: 成交数量 (必须 > 0)
func (t *Tracker) ApplyMinedTrade(outcome string, side string, size decimal.Decimal) {
	if size.LessThanOrEqual(decimal.Zero) {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	switch side {
	case "BUY":
		switch outcome {
		case "UP":
			t.minedUpSize = t.minedUpSize.Add(size)
		case "DOWN":
			t.minedDownSize = t.minedDownSize.Add(size)
		}
	case "SELL":
		switch outcome {
		case "UP":
			t.minedUpSize = t.minedUpSize.Sub(size)
			if t.minedUpSize.LessThan(decimal.Zero) {
				t.minedUpSize = decimal.Zero
			}
		case "DOWN":
			t.minedDownSize = t.minedDownSize.Sub(size)
			if t.minedDownSize.LessThan(decimal.Zero) {
				t.minedDownSize = decimal.Zero
			}
		}
	}
}

// MinedUpSize 获取 UP 仓位 (MINED，链上已确认)
func (t *Tracker) MinedUpSize() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.minedUpSize
}

// MinedDownSize 获取 DOWN 仓位 (MINED，链上已确认)
func (t *Tracker) MinedDownSize() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.minedDownSize
}

// GetMinedNetPosition 获取 MINED 净仓位
//
// 返回值:
//   - > 0: 净多 UP
//   - < 0: 净多 DOWN
//   - = 0: 平衡
func (t *Tracker) GetMinedNetPosition() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.minedUpSize.Sub(t.minedDownSize)
}

// MergeableSize 获取可合并的 token 数量
//
// 只有 MINED (链上已确认) 的 token 才能合并
// 返回 min(minedUpSize, minedDownSize)
func (t *Tracker) MergeableSize() decimal.Decimal {
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.minedUpSize.LessThan(t.minedDownSize) {
		return t.minedUpSize
	}
	return t.minedDownSize
}

// ReduceMinedBoth 减少 MINED 仓位 (仅 MINED)
//
// 使用场景: 仅需减少 MINED 计数而不影响 MATCHED
// 例如: 外部合并操作完成后
//
// 注意: 通常应使用 ReduceBoth 同时减少 MATCHED 和 MINED
func (t *Tracker) ReduceMinedBoth(size decimal.Decimal) {
	if size.LessThanOrEqual(decimal.Zero) {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.minedUpSize = t.minedUpSize.Sub(size)
	if t.minedUpSize.LessThan(decimal.Zero) {
		t.minedUpSize = decimal.Zero
	}

	t.minedDownSize = t.minedDownSize.Sub(size)
	if t.minedDownSize.LessThan(decimal.Zero) {
		t.minedDownSize = decimal.Zero
	}
}

// ============================================================================
// 批量操作
// ============================================================================

// ReduceBoth 减少双边仓位 (MATCHED + MINED)
//
// 使用场景: 成功合并操作后，需要同时减少 MATCHED 和 MINED 计数
//
// 参数:
//   - size: 合并数量 (必须 > 0)
func (t *Tracker) ReduceBoth(size decimal.Decimal) {
	if size.LessThanOrEqual(decimal.Zero) {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	// 减少 MATCHED 仓位
	t.upSize = t.upSize.Sub(size)
	if t.upSize.LessThanOrEqual(decimal.Zero) {
		t.upSize = decimal.Zero
		t.upAvg = decimal.Zero
	}

	t.downSize = t.downSize.Sub(size)
	if t.downSize.LessThanOrEqual(decimal.Zero) {
		t.downSize = decimal.Zero
		t.downAvg = decimal.Zero
	}

	// 减少 MINED 仓位
	t.minedUpSize = t.minedUpSize.Sub(size)
	if t.minedUpSize.LessThan(decimal.Zero) {
		t.minedUpSize = decimal.Zero
	}

	t.minedDownSize = t.minedDownSize.Sub(size)
	if t.minedDownSize.LessThan(decimal.Zero) {
		t.minedDownSize = decimal.Zero
	}
}

// SyncFromBalances 从链上余额同步仓位
//
// 用于定期校正，防止 WebSocket 消息丢失导致的仓位偏差
//
// 同步策略:
//   - 如果差异 <= 容差 (1): 忽略，避免舍入误差导致的频繁更新
//   - 如果远程余额 > 本地: 假设有新买入，保留原有均价
//   - 如果远程余额 < 本地: 假设有卖出，保留原有均价
//   - 如果远程余额 = 0: 重置均价为 0
//
// 注意: 链上余额代表 MINED 状态，所以 MINED 计数会被直接覆盖
func (t *Tracker) SyncFromBalances(upSize, downSize decimal.Decimal) {
	t.mu.Lock()
	defer t.mu.Unlock()

	syncTolerance := decimal.NewFromInt(1) // 忽略差异 <= 1

	// 同步 UP 仓位
	upDiff := upSize.Sub(t.upSize)
	if upDiff.Abs().GreaterThan(syncTolerance) {
		if upSize.IsZero() {
			t.upAvg = decimal.Zero
		}
		t.upSize = upSize
	}
	// 链上余额 = MINED 状态
	t.minedUpSize = upSize

	// 同步 DOWN 仓位
	downDiff := downSize.Sub(t.downSize)
	if downDiff.Abs().GreaterThan(syncTolerance) {
		if downSize.IsZero() {
			t.downAvg = decimal.Zero
		}
		t.downSize = downSize
	}
	// 链上余额 = MINED 状态
	t.minedDownSize = downSize
}

// Reset 重置所有仓位数据
//
// 使用场景: 切换到新市场时清除旧数据
func (t *Tracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.upSize = decimal.Zero
	t.downSize = decimal.Zero
	t.upAvg = decimal.Zero
	t.downAvg = decimal.Zero
	t.minedUpSize = decimal.Zero
	t.minedDownSize = decimal.Zero
}

// ============================================================================
// 快照
// ============================================================================

// Snapshot 仓位快照
type Snapshot struct {
	// MATCHED 状态
	UpSize   decimal.Decimal
	DownSize decimal.Decimal
	UpAvg    decimal.Decimal
	DownAvg  decimal.Decimal

	// MINED 状态
	MinedUpSize   decimal.Decimal
	MinedDownSize decimal.Decimal

	// 计算值
	NetPosition      decimal.Decimal // upSize - downSize
	MinedNetPosition decimal.Decimal // minedUpSize - minedDownSize
	MergeableSize    decimal.Decimal // min(minedUpSize, minedDownSize)
}

// GetSnapshot 获取仓位快照
//
// 在单次加锁中获取所有数据，确保一致性
func (t *Tracker) GetSnapshot() Snapshot {
	t.mu.RLock()
	defer t.mu.RUnlock()

	mergeableSize := t.minedUpSize
	if t.minedDownSize.LessThan(t.minedUpSize) {
		mergeableSize = t.minedDownSize
	}

	return Snapshot{
		UpSize:           t.upSize,
		DownSize:         t.downSize,
		UpAvg:            t.upAvg,
		DownAvg:          t.downAvg,
		MinedUpSize:      t.minedUpSize,
		MinedDownSize:    t.minedDownSize,
		NetPosition:      t.upSize.Sub(t.downSize),
		MinedNetPosition: t.minedUpSize.Sub(t.minedDownSize),
		MergeableSize:    mergeableSize,
	}
}

// ============================================================================
// 辅助函数
// ============================================================================

// weightedAvg 计算加权平均价格
//
// 公式: (oldAvg * oldSize + price * newSize) / (oldSize + newSize)
func weightedAvg(oldAvg decimal.Decimal, oldSize decimal.Decimal, price decimal.Decimal, newSize decimal.Decimal) decimal.Decimal {
	totalSize := oldSize.Add(newSize)
	if totalSize.IsZero() {
		return decimal.Zero
	}
	total := oldAvg.Mul(oldSize).Add(price.Mul(newSize))
	return total.Div(totalSize)
}
