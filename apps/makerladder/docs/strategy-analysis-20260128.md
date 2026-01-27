# MakerLadder 策略分析报告

> **分析日期**: 2026-01-28
> **数据来源**: `logs/info.log`, `logs/ws.log`
> **分析周期**: 2026-01-27 23:52 ~ 2026-01-28 01:29

---

## 1. 运行概况

日志记录了 3 个完整的 15 分钟市场周期：

| 市场 ID | 时间段 (UTC+8) | 铺单成交 | 对冲成交 | 最终结果 |
|---------|----------------|---------|---------|----------|
| 1271870 | 00:45 - 01:00 | 0 | - | 无操作，平衡退出 |
| 1272017 | 01:00 - 01:15 | UP 40份全成交 | 4份 (仅10%) | **panic sell 36份 @ 0.003** |
| 1272196 | 01:15 - 01:30 | UP 40份全成交 | 40份全成交 | 平衡退出 (mined_up=40, mined_down=40) |

---

## 2. 关键事件时间线

### 市场 1 (1271870): 00:45 - 01:00

```
00:45:17  铺单完成: UP/DOWN 各 4 档 (0.30/5, 0.26/7, 0.22/11, 0.18/17)
00:48:00  状态: OPENING → RUNNING
          [整个周期无任何成交]
00:58:00  状态: RUNNING → ENDGAME
00:58:26  撤销所有挂单，balanced: mined_up=0, mined_down=0
```

**结论**: 铺单价格过低，盘口未触及。

---

### 市场 2 (1272017): 01:00 - 01:15 (问题市场)

```
01:00:08  铺单完成
01:01:22  UP@0.30 成交 5份   → net=+5, 状态: OPENING → HEDGING
01:01:24  对冲单: DOWN@0.59 size=5 (progress=0.27) [Taker 单]
01:01:30  状态: HEDGING → RUNNING
01:01:45  对冲刷新: "matched orders can't be canceled" → 说明 Taker 单已成交
          实际成交 5 份 DOWN，但系统仅识别到 4 份 (净敞口 5 → 1)
          ⚠️ 1 份成交丢失：Taker 单的 Trade MATCHED 在 HTTP 响应前到达，
             因 Taker 成交追踪问题（问题 6，当时未修复）导致成交信息丢失

01:05:34  UP@0.26 成交 7份   → net=+8 (累计: UP=12, DOWN=4)
01:05:40  UP@0.22 成交 11份  → net=+19 (累计: UP=23, DOWN=4)
01:05:46  对冲单: DOWN size=8 (progress=0.74)
          ⚠️ 对冲 size=8 << 实际净敞口 19 (position 追踪存在延迟)
01:05:47  触发 Merge: requested=17, actual=4 (up_balance=23, down_balance=4)
01:05:49  UP@0.18 成交 1+11+5=17份 → net=+36 (累计: UP=40, DOWN=4)

01:06:16  对冲单扩展为 6 档: 0.66~0.76 各 6 份 (total=36)
01:06:45  对冲刷新: 0.67~0.77 (progress=0.79)
01:07:15  对冲刷新: 0.67~0.77 (progress=0.81)
...
01:09:50  ❌ Merge 失败: relayer transaction timeout
01:12:46  对冲刷新: 0.71~0.79 (progress=0.95)
          [对冲单始终未成交]

01:13:00  状态: HEDGING → ENDGAME
01:13:02  ⚠️ PANIC SELL: UP 36份 @ 0.003
01:13:03  卖单下达
01:13:45  ❌ Merge 失败: relayer transaction timeout
01:15:00  状态: ENDGAME → MARKET_SWITCH
```

**关键问题**:
1. 铺单 4 分钟内全部成交 (单边趋势)
2. 对冲单 0.59~0.79 始终未成交 (价格脱离市场)
3. Merge 多次失败
4. 最终 36 份 UP 以 0.003 止损

---

### 市场 3 (1272196): 01:15 - 01:30

```
01:15:04  铺单完成
01:15:27  UP@0.30 成交 5份, UP@0.26 成交 7份 → net=+12
01:15:36  对冲单: DOWN@0.57 size=5 (progress=0.10)
01:16:14  对冲单扩展: DOWN@0.66 size=6, DOWN@0.83 size=6
01:16:31  DOWN@0.83 部分成交 → 状态检测到 matched
01:16:37  触发 Merge: requested=18, actual=12 (up=12, down=12)
01:16:57  UP@0.22 成交 11份 → net=+20 (部分)
01:17:02  UP@0.18 成交 17份 → net=+40

01:17:17  对冲单: 0.61~0.74 各 5 份
01:19:33  ❌ Merge 失败: unexpected EOF
01:22:47  ❌ Merge 失败: STATE_FAILED
01:22:55  ❌ Merge 失败: STATE_FAILED

01:26:05  DOWN@0.83 成交 5份
01:26:10  DOWN@0.80 成交 5份
01:27:25  DOWN@0.83 成交 5份 → net=0, 状态: HEDGING → RUNNING

01:28:00  状态: RUNNING → ENDGAME
01:28:01  balanced: mined_up=40, mined_down=40
```

**结论**: 虽然 Merge 多次失败，但对冲单最终在高价位成交，实现平衡。

---

## 3. 核心问题分析

### 问题 1: 对冲定价策略在单边行情中失效 (致命)

**现象**: 市场 2 中，对冲单从 0.59 逐步提价到 0.79，持续 12 分钟仍未成交。

**根因分析**:

当 UP 价格暴涨 (说明市场预期 BTC 会涨) 时：
- UP 价格趋近 1.0
- DOWN 价格趋近 0.0
- 市场上**没有人愿意以 0.59~0.79 卖出 DOWN**

按策略公式:
```
maxPrice = max_total_cost - entryPrice
         = 0.99 - 0.23 (加权均价)
         = 0.76
```

但当 UP 涨到 0.95+ 时，DOWN 只值约 0.05。**0.76 的买入价格完全脱离市场**。

**策略假设 vs 实际**:
| 假设 | 实际 |
|------|------|
| 市场震荡回归 | 市场单边趋势 |
| 对冲侧有流动性 | 对冲侧无卖单 |
| 价格会回落到对冲区间 | 价格持续单边运行 |

---

### 问题 2: 对冲单数量响应迟缓

**时间线对比**:

| 时间 | 实际净敞口 | 对冲下单数量 | 差距 | 说明 |
|------|-----------|-------------|------|------|
| 01:01:24 | 5 | 5 | 0 | 正常 |
| 01:05:46 | 19 (up=23, down=4) | 8 | -11 | position 追踪延迟 |
| 01:06:16 | 36 (up=40, down=4) | 36 | 0 | 追上 |

当铺单快速成交时，对冲单数量未能及时跟上净敞口变化。

**原因**:
1. `hedge_retry_interval` 设置为 30 秒，期间净敞口可能已大幅变化
2. Position 追踪存在延迟，fill 事件处理与 balance 查询不同步

---

### 问题 3: Progress 递增算法过于保守

**Progress 变化曲线**:

```
时间      progress  价格上限
01:01:24  0.27      0.59
01:01:45  0.33      -
01:02:16  0.41      -
01:05:46  0.74      0.76
01:06:45  0.79      0.77
01:09:46  0.89      0.78
01:12:46  0.95      0.79
```

**问题**:
1. 从 progress=0.27 到 1.0 需要约 11 分钟
2. 但铺单在 4 分钟内全部成交
3. 当净敞口快速增大时，progress 递增速度未加快
4. progress 仅基于时间，未考虑净敞口大小和成交速度

---

### 问题 4: Merge 操作频繁失败 (外部原因)

> **说明**: 此问题由 Polygon 网络故障引起，非服务端问题。
> 分析期间 Polygon 正在进行维护/修复，导致 relayer 交易超时和状态异常。

**失败记录统计**:

| 时间 | 错误类型 | 影响 |
|------|---------|------|
| 01:09:50 | relayer transaction timeout | 4 份未能 merge |
| 01:13:45 | relayer transaction timeout | 4 份未能 merge |
| 01:19:33 | unexpected EOF | 12 份未能 merge |
| 01:22:47 | STATE_FAILED | 20 份未能 merge |
| 01:22:55 | STATE_FAILED | 20 份未能 merge |
| 01:26:58 | relayer transaction timeout | 20 份未能 merge |
| 01:27:05 | STATE_FAILED | 20 份未能 merge |

**根因**: Polygon 网络当时存在 issue，relayer 无法正常提交交易。

**影响**:
- 资金无法及时回收
- 无法循环做市
- 后续铺单资金可能不足

---

### 问题 4.1: Merge 阈值检查有误 (已修复)

> **状态**: ✅ 已修复 (2026-01-28)

**问题描述**:

`QueueMerge` 使用 `pendingSize >= threshold` 判断是否触发 merge，但 `pendingSize` 是基于本地 position tracker 累计的，可能与实际链上余额不一致。

**问题场景**:
- `threshold = 15`
- `pendingSize = 17` (基于本地 tracker) → 触发 merge
- 但链上 `upBalance = 4`, `downBalance = 4`
- `actualSize = 4` < threshold，仍然执行了 merge

**日志佐证**:
```
01:05:47 [merge] starting requested_size=17 actual_size=4
01:09:50 [merge] starting requested_size=24 actual_size=4
```

**修复方案** (`manager.go`):
```go
// executeMerge 中增加阈值检查
actualSize := min(size, upSize, downSize)

// 没有可 merge 的 token，跳过 (无论是否 force)
if actualSize <= 0 {
    return Result{Size: 0, Timestamp: time.Now()}
}

// 未达阈值，跳过 (force 模式除外，用于市场结束时清空)
if !force && actualSize < m.mergeThreshold {
    return Result{Size: 0, Timestamp: time.Now()}
}
```

---

### 问题 5: 缺乏动态风控机制

策略没有根据以下信号调整行为：

| 信号 | 当前处理 | 建议处理 |
|------|---------|---------|
| 铺单成交速度异常 (4分钟全成交) | 无 | 切换激进对冲模式 |
| 对冲单长时间未成交 (>5分钟) | 继续等待 | 触发预警/Taker对冲 |
| 净敞口过大 (net=40) | 继续挂单等待 | 考虑提前止损 |
| Merge 连续失败 | 重试 | 切换备用 relayer |

---

### 问题 6: Taker 成交追踪 (已修复)

> **状态**: ✅ 已修复 (2026-01-28)

**问题背景**:

Polymarket WebSocket 消息机制：
- **Maker 订单**: 收到 Order PLACEMENT → Order UPDATE → Trade MATCHED
- **Taker 订单**: **仅收到 Trade MATCHED**（无 PLACEMENT 消息）

**日志中的现象** (修复前):
```
01:01:24.811  对冲单 DOWN@0.59 size=5 下达
01:01:25 左右  Trade MATCHED 到达，但 orderID 未识别 → 进入 pendingTrades
01:01:59.073  "pending trade expired" age=34s → 等待超时，成交信息丢失
```

**问题根因**:
1. Taker 订单没有 PLACEMENT 消息，无法通过 PLACEMENT 触发 pendingTrades 处理
2. Trade MATCHED 可能在 HTTP 响应返回前到达（网络竞态）
3. 此时 `orderFilled` 中没有该 orderID，Trade 被暂存到 `pendingTrades`
4. 30 秒后 pendingTrades 超时清理，成交信息丢失

**修复方案**:

1. **预注册机制** (`hedge.go`):
```go
// 下单后立即预注册所有订单 ID
if m.onTakerOrder != nil {
    for _, ao := range activeOrders {
        m.onTakerOrder(ao.OrderID)
    }
}
```

2. **RegisterTakerOrder 处理竞态** (`tracker.go`):
```go
func (t *FillTracker) RegisterTakerOrder(orderID string) {
    // 已注册则跳过（pendingTrades 必定已处理）
    if _, exists := t.orderFilled[orderID]; exists {
        return
    }

    // 首次注册
    t.orderFilled[orderID] = 0

    // 关键：检查并处理已存在的 pendingTrades（竞态场景）
    if pending, exists := t.pendingTrades[orderID]; exists {
        for _, entry := range pending {
            fill := t.processPendingTakerTrade(entry.msg)
            // 触发 Fill 回调...
        }
        delete(t.pendingTrades, orderID)
    }
}
```

**场景覆盖验证**:

| 场景 | 时序 | 处理流程 | 结果 |
|------|------|----------|------|
| 正常 | RegisterTakerOrder → Trade MATCHED | `handleTradeMatched` 识别为 Taker | ✅ |
| 竞态 | Trade MATCHED → RegisterTakerOrder | pendingTrades → RegisterTakerOrder 处理 | ✅ |
| Maker | RegisterTakerOrder → PLACEMENT → Trade MATCHED | TakerOrderID 非我方 → 识别为 Maker | ✅ |

**测试覆盖**: `TestFillTracker_RegisterTakerOrder_ProcessesPendingTrades`

---

### 问题 7: Panic Sell 价格过低

```
01:13:02  panic sell: UP 36份 @ 0.003
```

当 `PanicSellThreshold=0.30` 触发止损时，系统以 0.003 (接近 0) 的价格挂单卖出。

**问题**:
- 0.003 的价格意味着几乎全部亏损
- 应考虑以当前盘口价或略低价挂单

---

## 4. 亏损估算 (市场 2)

### 成本计算

```
铺单成本:
  UP 5份  @ 0.30 = 1.50 USDC
  UP 7份  @ 0.26 = 1.82 USDC
  UP 11份 @ 0.22 = 2.42 USDC
  UP 17份 @ 0.18 = 3.06 USDC
  ─────────────────────────
  总计: 8.80 USDC (40份 UP)
```

### 回收计算

```
对冲成交:
  DOWN 5份 @ ~0.59 = 2.95 USDC (实际成交)
  ⚠️ 系统仅识别 4 份，1 份因 Taker 追踪问题丢失

Merge 回收:
  min(40 UP, 4 DOWN识别) = 4 份配对 → 4.00 USDC
  剩余 1 份 DOWN 未被追踪，无法 merge

Panic Sell:
  36份 @ 0.003 = 0.108 USDC
```

### 净亏损

```
净亏损 = 铺单成本 + 对冲成本 - Merge回收 - PanicSell收入
       = 8.80 + 2.95 - 4.00 - 0.108
       ≈ 7.64 USDC

另有 1 份 DOWN 滞留账户 (成本 0.59 USDC)，
若市场结果为 UP 涨，则额外损失 0.59 USDC，总计约 8.23 USDC
```

---

## 5. 改进建议

### 5.1 动态调整对冲策略

**当前**: 固定按 progress 提价，每 30 秒刷新一次。

**建议**:
```go
// 当检测到以下情况时，切换为激进模式:
// 1. 铺单成交速度 > 阈值
// 2. 对冲单 > 2 分钟未成交
// 3. 净敞口 > 总铺单量的 50%

if 激进模式 {
    // 方案 A: 直接 Taker 买入对冲
    placeTakerOrder(DOWN, askPrice * 1.01, netPosition)

    // 方案 B: 挂单价格直接使用 maxPrice
    placeMakerOrder(DOWN, maxPrice, netPosition)
}
```

### 5.2 基于盘口定价

**当前**: `hedgePrice = maxPrice * (0.6 + 0.4 * progress)`

**建议**:
```go
// 对冲价格应参考实时盘口
marketAsk := getMarketAskPrice(DOWN)
theoreticalPrice := maxPrice * (0.6 + 0.4 * progress)

// 取较高者
hedgePrice := max(theoreticalPrice, marketAsk * 1.02)
```

### 5.3 Progress 算法优化

**当前**: `progress = elapsed / effectiveTotal` (纯时间线性)

**建议**:
```go
// 考虑净敞口大小
positionFactor := float64(netPosition) / float64(totalGridSize)

// 净敞口越大，progress 递增越快
adjustedProgress := timeProgress + positionFactor * 0.3

// 当净敞口 > 50% 时，立即跳到高 progress
if positionFactor > 0.5 {
    adjustedProgress = max(adjustedProgress, 0.8)
}
```

### 5.4 净敞口限制

```go
const MaxNetExposure = 30 // 最大净敞口

if abs(netPosition) >= MaxNetExposure && !hedgeSuccessful {
    // 暂停接受新成交，撤销剩余铺单
    cancelRemainingGridOrders()

    // 进入紧急对冲模式
    enterEmergencyHedgeMode()
}
```

### 5.5 Merge 失败处理

```go
const MaxMergeRetries = 3

func (m *MergeManager) executeMerge(size int) error {
    for i := 0; i < MaxMergeRetries; i++ {
        err := m.tryMerge(size)
        if err == nil {
            return nil
        }

        if i < MaxMergeRetries - 1 {
            // 切换 relayer 端点
            m.switchRelayerEndpoint()
            time.Sleep(time.Second * 2)
        }
    }

    // 记录失败，但不阻塞后续操作
    m.recordMergeFailure(size)
    return ErrMergeExhausted
}
```

### 5.6 Panic Sell 价格优化

**当前**: 固定 0.003

**建议**:
```go
func (e *EndgameHandler) panicSell(outcome string, size int) {
    // 获取当前盘口最高买价
    bestBid := e.getMarketBestBid(outcome)

    // 以略低于盘口的价格挂单 (快速成交)
    sellPrice := bestBid * 0.95

    // 设置最低保护价
    if sellPrice < 0.01 {
        sellPrice = 0.01
    }

    e.placeSellOrder(outcome, sellPrice, size)
}
```

---

## 6. 策略适用性评估

### 适用场景
- 震荡市场 (BTC 价格在窄幅波动)
- 双边有流动性 (UP/DOWN 都有买卖盘)
- 市场情绪中性 (无明显单边预期)

### 不适用场景
- 单边趋势市场 (如重大利好/利空消息)
- 低流动性市场 (某一侧无足够卖单)
- 市场情绪极端 (开盘即单边暴涨/暴跌)

### 建议
考虑增加**市场状态检测**模块，在开盘前判断市场情绪，决定是否参与:

```go
func shouldParticipate(market *Market) bool {
    // 1. 检查盘口深度
    if !hasAdequateLiquidity(market) {
        return false
    }

    // 2. 检查价格偏离度
    if isPriceTooSkewed(market) {
        return false  // UP/DOWN 价格过于悬殊
    }

    // 3. 检查历史波动率
    if isVolatilityTooHigh(market) {
        return false
    }

    return true
}
```

---

## 7. 总结

| 问题类别 | 严重程度 | 发生频率 | 优先级 |
|---------|---------|---------|--------|
| 对冲定价脱离市场 | 致命 | 单边行情时必现 | P0 |
| 对冲数量响应慢 | 高 | 快速成交时出现 | P1 |
| Progress 递增太慢 | 高 | 常见 | P1 |
| Merge 频繁失败 | - | - | 外部原因 (Polygon 网络) |
| Merge 阈值检查有误 | - | - | ✅ 已修复 |
| 缺乏风控机制 | 高 | - | P1 |
| Taker 成交追踪 | - | - | ✅ 已修复 |
| Panic Sell 价格过低 | 中 | 止损时出现 | P2 |

**核心结论**: 当前策略在**单边趋势市场**中存在重大风险，需要增加市场状态检测和动态风控机制。
