# MakerLadder 策略分析报告

> **分析日期**: 2026-01-28
> **数据来源**: `logs/info.log`, `logs/ws.log`
> **分析周期**: 2026-01-27 23:52 ~ 2026-01-28 01:29
> **最后更新**: 2026-01-28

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

## 3. 问题总览

| 优先级 | 问题 | 严重程度 | 状态 | 解决方案 |
|--------|------|---------|------|---------|
| **P0** | 对冲定价策略在单边行情中失效 | 致命 | ✅ 已解决 | 多因子 Progress - Deviation Factor |
| **P0** | 对冲单数量响应迟缓 | 致命 | ✅ 已解决 | Grid fill 直接触发 + 缓存优化 |
| **P1** | 缺乏动态风控机制 | 高 | ✅ 已解决 | Exposure Factor + Timeout Factor |
| **P1** | Progress 递增算法过于保守 | 高 | ✅ 已解决 | 多因子 Progress 模型 |
| **P2** | Panic Sell 价格过低 | 中 | ✅ 已解决 | WebSocket 买一价 + FAK 订单 |
| - | Merge 操作频繁失败 | - | ⚡ 外部原因 (Polygon 网络) |
| - | Merge 阈值检查有误 | - | ✅ 已修复 |
| - | Merge QueueMerge 竞态条件 | - | ✅ 已修复 |
| - | Merge 市场切换残留请求 | - | ✅ 已修复 |
| - | Taker 成交追踪 | - | ✅ 已修复 |
| - | 日志冗余与缺失 | - | ✅ 已修复 |
| - | 订单参数缓存优化 | - | ✅ 已修复 |

> **更新日期**: 2026-02-02
> **状态**: ✅ 所有问题已完全解决

---

## 4. 待解决问题

### P0: 对冲定价策略在单边行情中失效 (致命)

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

**改进建议**:

方案 A - 动态调整对冲策略:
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

方案 B - 基于盘口定价:
```go
// 对冲价格应参考实时盘口
marketAsk := getMarketAskPrice(DOWN)
theoreticalPrice := maxPrice * (0.6 + 0.4 * progress)

// 取较高者
hedgePrice := max(theoreticalPrice, marketAsk * 1.02)
```

---

### P0: 对冲单数量响应迟缓 (致命)

**现象**: 铺单快速成交时，对冲数量严重滞后于实际净敞口。

**时间线对比**:

| 时间 | 实际净敞口 | 对冲下单数量 | 差距 | 说明 |
|------|-----------|-------------|------|------|
| 01:01:24 | 5 | 5 | 0 | 正常 |
| 01:05:46 | 19 (up=23, down=4) | 8 | **-11** | 快照过时 |
| 01:06:16 | 36 (up=40, down=4) | 36 | 0 | 30秒后追上 |

**根因分析**:

根本原因**不是** position 追踪延迟（position 更新是实时的），而是对冲触发机制的缺陷：

**根因 1: HEDGING 状态下 fill 不重新触发对冲**

```
01:05:34  handleFill(UP, 7) → net=8
            ↓
          checkStateTransition → RUNNING → HEDGING
            ↓
          go checkAndHedge()   ← 异步启动，读取 net=8

01:05:40  handleFill(UP, 11) → net=19
            ↓
          checkStateTransition → 已经是 HEDGING，状态不变
            ↓
          ❌ 不会重新触发 checkAndHedge
```

`handleFill` 只触发 `checkStateTransition`，如果已经在 HEDGING 状态且 net != 0，不会重新调用 `checkAndHedge`。新 fill 必须等待 hedgeTicker (30秒) 才能刷新对冲单。

**根因 2: checkAndHedge 快照在 API 调用期间过时** ✅ 已优化

```go
func (m *HedgeManager) CheckAndHedge(...) {
    net := m.position.GetNetPosition()  // ← 读取 net=8
    // ... enrichOrderParams: 3 个 HTTP 请求，耗时 ~12 秒 ...
    // 期间新 fill 将 net 改为 19，但对冲单用的还是 net=8
}
```

从读取 net 到下单完成需要 `GetTickSize` + `GetFeeRate` + `GetNegRisk` + `CreateOrders` 共 4 个 HTTP 请求，耗时约 6~12 秒。期间新 fill 改变了 net，但对冲单用的是旧值。

**已优化 (2026-01-28)**: 将 `GetTickSize`、`GetFeeRateBps` 缓存到 MarketInfo（`NegRisk` 已从 Gamma API 解析），引擎启动时一次性获取，订单创建时直接使用缓存值。现在下单只需 1 个 `CreateOrders` 请求。

**根因 3: 节流机制阻止快速响应** ✅ 已修复

已移除 `retryInterval` 节流机制。每次 Grid fill 或 hedgeTicker 触发 `checkAndHedge` 时都即时执行撤旧下新，不再跳过。hedgeTicker 的间隔本身就是天然节流，无需额外限制。

**三个根因的叠加效果**:

```
01:05:34  fill → HEDGING → checkAndHedge(net=8)   ← 根因2: 快照过时
01:05:40  fill → 已是 HEDGING，无事发生             ← 根因1: 不重新触发
01:05:46  对冲下单完成: size=8 (实际 net=19)
          下次 checkAndHedge 需要等 hedgeTicker     ← 根因1+3: 30秒间隔+节流
01:06:16  hedgeTicker → checkAndHedge(net=36)      ← 30秒后才追上
```

**改进建议**:

1. fill 触发即时对冲刷新 (不依赖状态转换):
```go
func (e *Engine) handleFill(fill tracker.Fill) {
    e.position.ApplyTrade(...)
    e.checkStateTransition()

    // 新增: 在 HEDGING 状态下，fill 直接触发对冲刷新
    if e.getState() == StateHedging {
        go e.checkAndHedge()
    }
}
```

2. checkAndHedge 在下单前重新读取 net:
```go
func (m *HedgeManager) CheckAndHedge(...) {
    // ... enrichOrderParams 完成后 ...

    // 下单前重新读取最新净仓位
    latestNet := m.position.GetNetPosition()
    if latestNet != net {
        hedgeSize = abs(latestNet)  // 用最新值
    }
}
```

3. 降低节流阈值或改为增量对冲:
```go
// 当净敞口变化超过阈值时，跳过节流直接刷新
if abs(currentNet - lastHedgedNet) > hedgeRefreshThreshold {
    // 立即刷新，不受 retryInterval 限制
}
```

---

### P1: 缺乏动态风控机制

策略没有根据以下信号调整行为：

| 信号 | 当前处理 | 建议处理 |
|------|---------|---------|
| 铺单成交速度异常 (4分钟全成交) | 无 | 切换激进对冲模式 |
| 对冲单长时间未成交 (>5分钟) | 继续等待 | 触发预警/Taker对冲 |
| 净敞口过大 (net=40) | 继续挂单等待 | 考虑提前止损 |
| Merge 连续失败 | 重试 | 切换备用 relayer |

**改进建议** - 净敞口限制:
```go
const MaxNetExposure = 30 // 最大净敞口

if abs(netPosition) >= MaxNetExposure && !hedgeSuccessful {
    // 暂停接受新成交，撤销剩余铺单
    cancelRemainingGridOrders()

    // 进入紧急对冲模式
    enterEmergencyHedgeMode()
}
```

---

### P1: Progress 递增算法过于保守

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

**改进建议**:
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

---

### P2: Panic Sell 价格过低

```
01:13:02  panic sell: UP 36份 @ 0.003
```

当 `PanicSellThreshold=0.30` 触发止损时，系统以 0.003 (接近 0) 的价格挂单卖出。

**问题**:
- 0.003 的价格意味着几乎全部亏损
- 应考虑以当前盘口价或略低价挂单

**改进建议**:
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

## 5. 已解决问题

### ✅ Taker 成交追踪 (2026-01-28)

**问题**: Taker 订单没有 Order PLACEMENT 消息，Trade MATCHED 可能在 HTTP 响应前到达，导致成交信息丢失。

**修复方案**:

1. **预注册机制** (`hedge.go`): 下单后立即预注册订单 ID 到 FillTracker
2. **RegisterTakerOrder 处理竞态** (`tracker.go`): 注册时检查并处理已暂存的 pendingTrades

**场景覆盖验证**:

| 场景 | 时序 | 处理流程 | 结果 |
|------|------|----------|------|
| 正常 | RegisterTakerOrder → Trade MATCHED | `handleTradeMatched` 识别为 Taker | ✅ |
| 竞态 | Trade MATCHED → RegisterTakerOrder | pendingTrades → RegisterTakerOrder 处理 | ✅ |
| Maker | RegisterTakerOrder → PLACEMENT → Trade MATCHED | TakerOrderID 非我方 → 识别为 Maker | ✅ |

**测试覆盖**: `TestFillTracker_RegisterTakerOrder_ProcessesPendingTrades`

---

### ✅ Merge 阈值检查有误 (2026-01-28)

**问题**: `executeMerge` 未对实际链上余额做阈值检查，导致 `actualSize=4` 远小于 `requestedSize=17` 时仍执行 merge。

**修复**: 在 `executeMerge` 中增加 `actualSize` 的阈值检查 (force 模式除外)。

---

### ✅ Merge QueueMerge 竞态条件 (2026-01-28)

**问题**: `QueueMerge` 释放锁后到清零 `pendingSize` 之间，可能丢失其他协程新增的 size。

**修复**: 在锁内完成判断和清零，发送失败时将 pending 恢复。

---

### ✅ Merge 市场切换残留请求 (2026-01-28)

**问题**: `requestCh` 中可能残留旧市场的请求，市场切换后会用新市场的 tokenID 执行。

**修复**: Request 中携带 `ConditionID`，worker 执行前校验是否属于当前市场，不匹配则丢弃。

---

### ✅ 日志优化 (2026-01-28)

| 修复项 | 说明 |
|--------|------|
| 网络错误去重 | 相同错误只输出首次和恢复，不再每秒刷屏 |
| 对冲定价依据 | 日志中添加 `entry_price`、`max_price` |
| 状态转换原因 | 日志中添加 `reason` 字段 |
| 取消订单日志简化 | 不再输出完整 orderID 列表，只输出数量 |
| 成交日志合并 | tracker 层改为 Debug，engine 层添加仓位状态 (`up`, `down`, `net`) |

---

### ✅ 订单参数缓存优化 (2026-01-28)

**问题**: 每次创建订单时需调用 HTTP API (`GetTickSize`, `GetFeeRateBps`)，耗时数秒，导致对冲单数量在下单期间过时。

**修复方案**:

1. 在 `types.MarketInfo` 中添加缓存字段:
   - `UpTickSize`, `DownTickSize`: UP/DOWN token 的 tick size
   - `FeeRateBps`: 手续费率
   - `OrderParamsCached`: 缓存标记
   - (注: `NegRisk` 已在 `MarketInfoFromMarket` 中从 Gamma API 解析)

2. 引擎启动时 (`engine.Start`) 调用 `cacheOrderParams()` 一次性获取并缓存这些值

3. 策略模块 (`hedge.go`, `opening.go`, `endgame.go`) 直接使用缓存值，未初始化时报错（确保初始化正确性）

**效果**: 对冲下单从 3+ 个 HTTP 请求减少到 1 个 (`CreateOrders`)，延迟大幅降低。

---

### ⚡ Merge 操作频繁失败 (外部原因)

此问题由 Polygon 网络故障引起，非服务端问题。分析期间 Polygon 正在进行维护/修复，导致 relayer 交易超时和状态异常。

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

**影响**: 资金无法及时回收，无法循环做市，后续铺单资金可能不足。

---

## 6. 亏损估算 (市场 2)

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

## 7. 策略适用性评估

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

## 8. 总结

**核心结论**: 当前策略在**单边趋势市场**中存在重大风险，需要增加市场状态检测和动态风控机制。

**下一步优先事项**:
1. **P0** - 解决对冲定价脱离市场问题 (需要盘口数据订阅)
2. ~~**P0** - 解决对冲数量响应迟缓~~ ✅ 已全部解决
   - ✅ API 缓存优化 (消除 3 个 HTTP 请求延迟)
   - ✅ Grid fill 直接触发 checkAndHedge (去掉 HEDGING 独立状态)
   - ✅ 移除节流机制 (retryInterval + lastHedgeAt)，每次触发都即时撤旧下新
3. **P1** - 增加动态风控机制 (净敞口限制、紧急对冲模式)
4. **P1** - 优化 Progress 算法 (结合净敞口大小)
5. **P2** - 优化 Panic Sell 定价
