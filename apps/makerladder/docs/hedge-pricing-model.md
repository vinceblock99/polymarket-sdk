# 对冲定价数学模型

> **问题**: 对冲定价策略在单边行情中失效 (致命)
> **目标**: 在单边行情中实现有效对冲，避免大额亏损
> **方案**: 动态 Progress 回归模型 + 混合定价

---

## 目录

- [1. 问题分析](#1-问题分析)
- [2. 解决方案设计](#2-解决方案设计)
- [3. 数学模型](#3-数学模型)
- [4. 实现方案](#4-实现方案)
- [5. 配置参数](#5-配置参数)
- [6. 案例验证](#6-案例验证)
- [7. 实施计划](#7-实施计划)

---

## 1. 问题分析

### 1.1 失败案例 (Market 2)

**时间线**:
```
01:00:08  铺单完成 (UP/DOWN 各 40 份挂单)
01:01:22  UP@0.30 成交 5份   → 对冲单 DOWN@0.59
01:05:34  UP@0.26 成交 7份   → 净敞口累积
01:05:40  UP@0.22 成交 11份  → 对冲单 DOWN@0.76 (36份)
01:05:49  UP@0.18 成交 17份  → 净敞口 36 份

          [对冲单 0.59~0.79 持续 12 分钟未成交]

01:13:00  状态: HEDGING → ENDGAME
01:13:02  ❌ PANIC SELL: UP 36份 @ 0.003
```

**亏损**: 7.64 USDC (如果市场最终涨，总计 8.23 USDC)

### 1.2 根本原因

| 维度 | 策略假设 | 实际情况 | 结果 |
|------|---------|---------|------|
| **市场方向** | 震荡回归 | 单边趋势 (UP 持续下跌) | DOWN 价格持续上涨不回落 |
| **流动性** | DOWN 价格合理 | DOWN 涨到 0.9+ | 我们出价 0.7 太低，无人卖 |
| **定价依据** | 基于利润的目标价 | 市场实时盘口价 | 脱离市场现实 |

**市场演变过程**:
```
UP 价格下跌: 0.30 → 0.26 → 0.22 → 0.18
→ UP 侧铺单全部成交，持有大量 UP（净敞口 +36）

DOWN 价格上涨: 0.70 → 0.74 → 0.78 → 0.82+
→ 需要买 DOWN 对冲
→ 我们的对冲单: 0.59 ~ 0.76
→ 市场盘口价: 0.82+ (甚至 0.9+)
→ ❌ 出价太低，12 分钟无人成交
```

**核心矛盾**:
- **目标价格（基于利润）**: 0.7 左右（期望低价买入，争取利润）
- **市场现实**: DOWN 涨到 0.9+，**我们出价 0.7 远低于市场，无人愿意卖**

### 1.3 当前策略问题

```go
// 当前逻辑
maxPrice = max_total_cost - entryPrice  // 基于成本控制的理论上限
progress = timeProgress                  // 仅基于时间
hedgePrice = maxPrice * (0.6 + 0.4*progress)  // 价格随时间递增

// 问题：
// 1. hedgePrice 基于 maxPrice 计算，不考虑市场实际盘口
// 2. Progress 仅基于时间，忽略市场价格偏离
// 3. 单边行情中：
//    - 市场价 0.9，我们出价 0.7 → 太低，无人卖
//    - 对冲单持续未成交，风险敞口持续暴露
```

---

## 2. 解决方案设计

### 2.1 核心思想

**从"利润定价"转向"市场定价"，通过动态 Progress 实现平滑过渡**

```
┌─────────────────────────────────────────────────────┐
│  Progress = 0                 Progress = 1          │
│  ↓                            ↓                     │
│  利润价格                      盘口价格               │
│  (低价买入，争取利润)            (跟随市场，确保成交)     │
│                                                     │
│  震荡市场 ───────────────────→ 单边市场                │
│  (价格合理，Progress 慢增)      (市场暴涨，Progress 快增)│
└─────────────────────────────────────────────────────┘
```

**示例**:
```
震荡市场:  市场价 0.7, 目标价 0.65 → Progress 低 → 在 0.66 挂单（争取利润）
单边市场:  市场价 0.9, 目标价 0.65 → Progress 高 → 在 0.88 挂单（确保成交）
```

### 2.2 设计原则

| 原则 | 说明 | 实现方式 |
|------|------|---------|
| **统一框架** | 所有市场情况通过 Progress 统一处理 | 回归模型 |
| **平滑过渡** | 从保守到激进渐进变化，无突变 | 线性插值 |
| **易于调优** | 只需调整 Progress 权重 | 配置文件 |
| **贴近市场** | 考虑实时盘口数据 | 混合定价 |

### 2.3 两层设计

#### Layer 1: 动态 Progress 计算

使用**多元线性回归模型**综合考虑多个风险因子：

```
Progress = f(时间进度, 净敞口, 对冲超时, 价格偏离)
```

#### Layer 2: 混合定价

Progress 控制利润价格和盘口价格的权重：

```
HedgePrice = TargetPrice × (1 - Progress) + MarketPrice × Progress

其中:
  TargetPrice (目标价格): 基于利润的期望买入价（越低越好）
  MarketPrice (市场价格): 实时盘口价（确保成交）
  Progress ∈ [0, 1]: 动态调整权重
```

---

## 3. 数学模型

### 3.1 回归模型定义

#### 模型公式

```
Progress = a₁·x₁ + a₂·x₂ + a₃·x₃ + a₄·x₄

其中:
  x₁, x₂, x₃, x₄ ∈ [0, 1]  (归一化因子)
  a₁, a₂, a₃, a₄ ≥ 0        (可配置权重)

最终: Progress = min(1.0, a₁·x₁ + a₂·x₂ + a₃·x₃ + a₄·x₄)
```

#### 因子定义

| 因子 | 符号 | 含义 | 计算公式 | 范围 | 状态 |
|------|------|------|---------|------|------|
| **时间因子** | x₁ | 市场时间进度 | `(total - remaining) / (total - closeWindow)` | [0, 1] | ✅ 启用 |
| **敞口因子** | x₂ | 净敞口比例 | `abs(netPosition) / singleSideGridSize` | [0, 1] | ✅ 启用 |
| **超时因子** | x₃ | 对冲超时程度 | `(duration - threshold) / maxOvertime` | [0, 1] | ✅ 启用 |
| **偏离因子** | x₄ | 市场价高于目标价的程度 | `(market - target) / target` 归一化 | [0, 1] | ✅ 启用 |
| **流动性因子** | x₅ | 订单簿流动性深度 | 基于前 N 档订单簿总量 | [0, 1] | 🟡 预留 (暂不启用) |

#### 权重配置

| 权重 | 符号 | 默认值 | 含义 | 调优建议 | 状态 |
|------|------|--------|------|---------|------|
| **时间权重** | a₁ | 0.4 | 时间驱动的重要性 | 保守策略↑，激进策略↓ | ✅ 启用 |
| **敞口权重** | a₂ | 0.3 | 风险敏感度 | 风险厌恶↑ | ✅ 启用 |
| **超时权重** | a₃ | 0.4 | 成交紧迫性 | 快速成交需求↑ | ✅ 启用 |
| **偏离权重** | a₄ | 0.5 | 市场适应性 | 单边市场响应↑ | ✅ 启用 |
| **流动性权重** | a₅ | 0.4 | 流动性响应 | 小币种市场启用 | 🟡 预留 |

**注意**:
- 权重总和可以 > 1.0，允许多因子叠加快速达到 Progress = 1.0
- 流动性因子暂不启用（BTC 15min 流动性充足），预留扩展

### 3.2 因子计算详解

#### Factor 1: 时间因子 x₁

**物理含义**: 市场从开始到收盘的时间进度

```go
x₁ = (effectiveTotal - effectiveRemaining) / effectiveTotal

其中:
  effectiveTotal = total - closeWindow
  effectiveRemaining = remaining - closeWindow
```

**特点**:
- 线性增长，平稳可预测
- 作为 Progress 的基准值
- 保留原有的时间驱动机制

**示例**:
```
市场周期: 15 分钟
收盘窗口: 3 分钟
有效对冲时间: 12 分钟

时刻 0 分钟: x₁ = 0/12 = 0.0
时刻 6 分钟: x₁ = 6/12 = 0.5
时刻 12 分钟: x₁ = 12/12 = 1.0 (进入收盘窗口)
```

---

#### Factor 2: 敞口因子 x₂

**物理含义**: 当前净敞口占单边铺单量的比例

```go
x₂ = abs(netPosition) / singleSideGridSize
```

**说明**:
- `singleSideGridSize`: 单边（UP 或 DOWN）的铺单总量
- 因为不可能 UP 和 DOWN 同时产生净敞口，只会有一侧铺单未配平
- 因此分母使用单边铺单量而非双侧总和

**特点**:
- 直接反映风险暴露程度
- 敞口越大，Progress 越快，越激进对冲
- 单边行情中会快速增大

**示例**:
```
单边铺单量: 40 份 (UP 侧或 DOWN 侧)

净敞口 0 份:  x₂ = 0/40 = 0.0   (无风险)
净敞口 20 份: x₂ = 20/40 = 0.5  (中等风险)
净敞口 36 份: x₂ = 36/40 = 0.9  (高风险)
净敞口 40 份: x₂ = 40/40 = 1.0  (极端风险，单边全部成交)
```

---

#### Factor 3: 超时因子 x₃

**物理含义**: 对冲单未成交的超时程度

```go
if hedgeDuration ≤ threshold:
    x₃ = 0
else:
    overtime = hedgeDuration - threshold
    x₃ = min(overtime / maxOvertime, 1.0)
```

**配置参数**:
- `threshold`: 超时阈值 (默认 3 分钟)
- `maxOvertime`: 最大超时 (默认 5 分钟)

**特点**:
- 对冲单长时间未成交，说明价格偏离市场
- 超时后加速 Progress，提高成交概率
- 阈值前为 0，不影响初期定价

**示例**:
```
threshold = 3 分钟
maxOvertime = 5 分钟

对冲 1 分钟: x₃ = 0.0         (未超时)
对冲 3 分钟: x₃ = 0.0         (刚到阈值)
对冲 5 分钟: x₃ = 2/5 = 0.4   (超时 2 分钟)
对冲 8 分钟: x₃ = 5/5 = 1.0   (超时 5 分钟，拉满)
对冲 10 分钟: x₃ = 1.0        (限制为 1.0)
```

---

#### Factor 4: 偏离因子 x₄

**物理含义**: 市场价格高于目标价格的偏离程度

**核心逻辑**:
- 策略是 BUY (买入对冲 token)，我们期望低价买入争取利润
- **目标价格 (TargetPrice)**: 基于利润的期望买入价（越低越好）
- **市场价格 (MarketPrice)**:
  - **Running 阶段**: Best Bid (买一价，maker 挂单参考)
  - **End 阶段**: Best Ask (卖一价，taker 快速成交参考)
- **当市场价 >> 目标价时**: 说明单边行情，市场暴涨，必须提价跟随市场才能成交

```go
// 计算偏离率 (市场价相对目标价的溢价比例)
deviation = (marketPrice - targetPrice) / targetPrice

if deviation ≤ threshold:
    x₄ = 0  // 偏离不大，按目标价买入
else:
    overDeviation = deviation - threshold
    x₄ = min(overDeviation / (maxDeviation - threshold), 1.0)
```

**配置参数**:
- `threshold`: 偏离阈值 (默认 0.15，即 15%)
- `maxDeviation`: 最大偏离 (默认 0.50，即 50%)

**特点**:
- 检测市场价是否严重高于目标价 (单边上涨特征)
- 偏离严重时快速提高 Progress，提升出价跟随市场
- 震荡市场中偏离小，保持低价买入争取利润
- 当市场价低于目标价时 (deviation < 0)，x₄ = 0，保持目标价即可

**示例**:
```
threshold = 0.15 (15%)
maxDeviation = 0.50 (50%)

目标价 0.65, 盘口 0.70: deviation = (0.70-0.65)/0.65 = 7.7%   → x₄ = 0.0 (未超阈值)
目标价 0.65, 盘口 0.75: deviation = (0.75-0.65)/0.65 = 15.4%  → x₄ = (0.154-0.15)/0.35 = 0.011
目标价 0.65, 盘口 0.82: deviation = (0.82-0.65)/0.65 = 26.2%  → x₄ = (0.262-0.15)/0.35 = 0.32
目标价 0.65, 盘口 0.90: deviation = (0.90-0.65)/0.65 = 38.5%  → x₄ = (0.385-0.15)/0.35 = 0.67
目标价 0.65, 盘口 0.98: deviation = (0.98-0.65)/0.65 = 50.8%  → x₄ = 1.0 (拉满)
目标价 0.70, 盘口 0.60: deviation = (0.60-0.70)/0.70 = -14.3% → x₄ = 0.0 (市场更低，不需调整)
```

**单边市场检测器**:
当 DOWN 侧价格暴涨 (如从 0.7 涨到 0.9)，偏离因子快速上升，触发 Progress 增加，将我们的出价从目标价 0.65 提升到接近市场价 0.9，确保成交！

---

#### Factor 5: 流动性因子 x₅ (预留，暂不启用)

**物理含义**: 订单簿流动性深度

**状态**: 🟡 **预留设计，当前暂不实现**（BTC 15min 流动性充足）

**核心逻辑**:
```go
x₅ = f(订单簿前 N 档总量)

流动性充足 (>1000 shares) → x₅ = 0.0
流动性一般 (500-1000)      → x₅ = 0.0-0.5 (线性)
流动性差 (<500)           → x₅ = 0.5-1.0 (线性)
```

**使用场景**: 小币种市场、流动性枯竭时期

**配置示例**:
```yaml
liquidity_factor:
  enabled: false           # 当前不启用
  depth_levels: 5          # 扫描前 5 档
  good_threshold: 1000     # 充足阈值
  fair_threshold: 500      # 一般阈值
```

**如果启用**: `Progress = a₁·x₁ + a₂·x₂ + a₃·x₃ + a₄·x₄ + a₅·x₅`

---

### 3.3 混合定价公式 (Running 阶段)

**重要说明**: 此公式仅用于 **Running 阶段**对冲定价。End 阶段直接使用 Best Ask 卖一价平仓，不使用此公式。

```
// 1. 计算成本控制上限
maxPrice = max_total_cost - entryPrice

// 2. 计算目标价格 (期望买入价)
targetPrice = entryPrice + (maxPrice - entryPrice) × profitRatio

// 3. 获取市场参考价 (Running 阶段)
marketPrice = bestBid  // 买一价，maker 挂单参考

// 4. 混合定价 (基于 Progress)
hedgePrice = targetPrice × (1 - progress) + marketPrice × progress
```

**参数详解**:

| 参数 | 含义 | 计算方式 | 示例 |
|------|------|------|----|
| `entryPrice` | 已持有头寸的平均成本价 | UP 均价或 DOWN 均价 | 0.23 (UP 均价) |
| `max_total_cost` | 最大总成本约束 | 配置参数 | 0.99 |
| `maxPrice` | 对冲价格上限 | max_total_cost - entryPrice | 0.99 - 0.23 = 0.76 |
| `profitRatio` | 定价进度系数 (越小利润空间越大) | 配置参数 (如 0.6, 表示 40% 利润空间) | 0.6 |
| `targetPrice` | 目标买入价 | entryPrice + (maxPrice - entryPrice) × profitRatio | 0.23 + 0.53×0.6 = 0.548 |
| `marketPrice` | 市场参考价 | Best Bid (买一价) | 0.88 |

**Running 阶段定价策略**:
- **Progress = 0.0**: 100% 目标价格（低价买入，争取最大利润 + 返利）
- **Progress = 0.5**: 50% 目标 + 50% 买一（平衡利润和成交）
- **Progress = 1.0**: 100% 买一价格（跟随市场，以 maker 挂单确保成交）

**End 阶段定价策略**:
- **不使用此公式**，直接以 Best Ask (卖一价) taker 吃单快速平仓

**示例 (Running 阶段)**:
```
entryPrice: 0.23 (UP 均价)
maxPrice: 0.76 (成本上限)
profitRatio: 0.3 (定价进度 30%)
targetPrice: 0.23 + (0.76-0.23)×0.3 = 0.23 + 0.159 = 0.389 (期望买入价)
marketPrice: 0.88 (买一价，maker 参考)

Progress: 0.0 → HedgePrice = 0.389 × 1.0 + 0.88 × 0.0 = 0.389 (争取利润)
Progress: 0.5 → HedgePrice = 0.389 × 0.5 + 0.88 × 0.5 = 0.635 (平衡)
Progress: 1.0 → HedgePrice = 0.389 × 0.0 + 0.88 × 1.0 = 0.88 (跟随市场)

注: 当 Progress=1.0 时 HedgePrice=0.88 > maxPrice=0.76
    不做限制，直接使用 0.88，接受成本超支以确保对冲成交
```

### 3.4 对冲档位设计

**档位策略**: 限制最多 3 档，每档至少 5 shares，**高价档是基准（必有），中低价档是尝试**，Progress 高时取消低价档

**核心理念**:
- **高价档（档位 1）**: 使用原始 hedgePrice（Progress × 1.00），这是计算出的对冲价格，必须保证成交
- **中价档（档位 2）**: 价格略低（Progress × 0.95），尝试更好的成交价格
- **低价档（档位 3）**: 价格更低（Progress × 0.90），尝试利润空间

```go
// 档位数量和分配决策（集成 Progress）
if hedgeSize > 25:
  // 基础 3 档
  numLevels = 3

  // Progress 影响分配比例
  if progress > 0.8:
    // 单边市场（Progress 高）：取消低价档，集中高价
    档位 1 (高价): hedgeSize × 70% @ hedgePrice × 1.00
    档位 2 (中价): hedgeSize × 30% @ hedgePrice × 0.95
    // 注：实际只有 2 档
  else:
    // 震荡市场（Progress 正常）：保留低价档"捡漏"
    档位 1 (高价): hedgeSize × 50% @ hedgePrice × 1.00
    档位 2 (中价): hedgeSize × 30% @ hedgePrice × 0.95
    档位 3 (低价): hedgeSize × 20% @ hedgePrice × 0.90

else if hedgeSize > 15:
  // 基础 2 档 (16 ≤ hedgeSize ≤ 25)
  numLevels = 2

  if progress > 0.8:
    // Progress 高时降为 1 档
    档位 1 (高价): hedgeSize × 100% @ hedgePrice × 1.00
  else:
    // 正常 2 档
    档位 1 (高价): hedgeSize × 66.7% @ hedgePrice × 1.00
    档位 2 (中价): hedgeSize × 33.3% @ hedgePrice × 0.95

else:
  // 单档 (hedgeSize ≤ 15)
  numLevels = 1
  档位 1 (高价): hedgeSize × 100% @ hedgePrice × 1.00
```

**分配比例策略（集成 Progress）**:

| 档位数 | hedgeSize 条件 | Progress 条件 | 档位 1 (高价) | 档位 2 (中价) | 档位 3 (低价) |
|--------|---------------|--------------|-------------|-------------|-------------|
| 1 档 | size ≤ 15 | - | 100% @ 1.00× | - | - |
| 2 档 | 15 < size ≤ 25 | progress ≤ 0.8 | 66.7% @ 1.00× | 33.3% @ 0.95× | - |
| 1 档 | 15 < size ≤ 25 | **progress > 0.8** | **100% @ 1.00×** | **-** | **-** |
| 3 档 | size > 25 | progress ≤ 0.8 | 50% @ 1.00× | 30% @ 0.95× | 20% @ 0.90× |
| 2 档 | size > 25 | **progress > 0.8** | **70% @ 1.00×** | **30% @ 0.95×** | **0% (取消)** |

**设计理由**:
1. **高价档是基准**: 档位 1 始终使用 hedgePrice × 1.00，这是计算出的对冲价格，必须保证成交
2. **数量集中高价档**: 大部分数量（50%-70%）在高价档，确保成交率
3. **中低价档是尝试**: 少量在中价档（30%）和低价档（20%），尝试更好的成交价格和利润
4. **Progress 自适应**:
   - **Progress ≤ 0.8** (震荡市场): 保留低价档 (0.90×)，争取"捡漏"机会
   - **Progress > 0.8** (单边市场): 取消低价档，70% 集中高价档，确保成交
5. **价格梯度 1.00/0.95/0.90**: 从高到低，梯度清晰
6. **每档 ≥5**: 确保单笔订单有意义的成交量

**示例**:

```
震荡市场: hedgeSize=30, hedgePrice=0.65, progress=0.3
  档位 1 (高价): 15 @ 0.65 (50%)  档位 2 (中价): 9 @ 0.618 (30%)  档位 3 (低价): 6 @ 0.585 (20%)
  → 保留低价档"捡漏"

单边市场: hedgeSize=30, hedgePrice=0.88, progress=0.95
  档位 1 (高价): 21 @ 0.88 (70%)  档位 2 (中价): 9 @ 0.836 (30%)
  → 取消低价档，70% 集中高价档确保成交
```

---

## 4. 实现方案

### 4.1 核心数据结构

```go
// ProgressFactors Progress 计算因子（归一化后）
type ProgressFactors struct {
    Time      float64 // x₁: 时间进度 [0, 1]
    Exposure  float64 // x₂: 净敞口比例 [0, 1]
    Timeout   float64 // x₃: 对冲超时 [0, 1]
    Deviation float64 // x₄: 价格偏离 [0, 1]
    Liquidity float64 // x₅: 流动性深度 [0, 1] (可选，暂不使用)
}

// ProgressWeights Progress 回归权重
type ProgressWeights struct {
    Time      float64 // a₁: 时间因子权重
    Exposure  float64 // a₂: 敞口因子权重
    Timeout   float64 // a₃: 超时因子权重
    Deviation float64 // a₄: 偏离因子权重
}

// ProgressConfig Progress 配置
type ProgressConfig struct {
    Weights             ProgressWeights // 回归权重
    TimeoutThreshold    Duration        // 超时阈值 (如 3m)
    TimeoutMax          Duration        // 最大超时 (如 5m)
    DeviationThreshold  float64         // 偏离阈值 (如 0.2)
    DeviationMax        float64         // 最大偏离 (如 0.9)
}
```

### 4.2 因子计算 (伪代码)

#### 时间因子 x₁
```go
function calculateTimeFactor(remaining, total, closeWindow):
    effectiveTotal = total - closeWindow
    effectiveRemaining = remaining - closeWindow

    if effectiveTotal <= 0 or effectiveRemaining <= 0:
        return 1.0

    elapsed = effectiveTotal - effectiveRemaining
    x1 = elapsed / effectiveTotal

    return clamp(x1, 0, 1)
```

#### 敞口因子 x₂
```go
function calculateExposureFactor(netPosition, singleSideGridSize):
    if singleSideGridSize == 0:
        return 0.0

    x2 = abs(netPosition) / singleSideGridSize

    return clamp(x2, 0, 1)
```

#### 超时因子 x₃
```go
function calculateTimeoutFactor(hedgeDuration, config):
    if hedgeDuration <= config.TimeoutThreshold:
        return 0.0  // 未超时

    overtime = hedgeDuration - config.TimeoutThreshold
    x3 = overtime / config.TimeoutMax

    return clamp(x3, 0, 1)
```

#### 偏离因子 x₄
```go
function calculateDeviationFactor(targetPrice, marketPrice, config):
    if marketPrice == 0:
        return 0.0  // 盘口不可用

    // 计算偏离率 (市场价相对目标价的溢价比例)
    deviation = (marketPrice - targetPrice) / targetPrice

    if deviation <= config.DeviationThreshold:
        return 0.0  // 偏离不大，市场价格合理

    // 市场价明显高于目标价，需要提价跟随
    overDeviation = deviation - config.DeviationThreshold
    maxOverDeviation = config.DeviationMax - config.DeviationThreshold
    x4 = overDeviation / maxOverDeviation

    return clamp(x4, 0, 1)
```

#### 流动性因子 x₅ (可选，暂不启用)

```go
function calculateLiquidityFactor(tokenID, orderBookWatcher, config):
    // 注：当前策略暂不启用此因子（BTC 15min 流动性充足）
    if !config.LiquidityFactor.Enabled:
        return 0.0  // 未启用

    // 获取订单簿前 N 档深度
    depth = orderBookWatcher.GetDepth(tokenID, config.LiquidityFactor.DepthLevels)
    if depth == nil:
        return 0.0  // 订单簿不可用

    // 计算卖单总量（我们要买入对冲）
    totalAskSize = sum(depth.asks[i].size for i in 0..N)

    // 根据流动性阈值计算因子
    goodThreshold = config.LiquidityFactor.GoodThreshold
    fairThreshold = config.LiquidityFactor.FairThreshold
    poorThreshold = config.LiquidityFactor.PoorThreshold

    if totalAskSize >= goodThreshold:
        return 0.0  // 流动性充足
    else if totalAskSize >= fairThreshold:
        // 流动性一般，线性映射到 [0, 0.5]
        ratio = (goodThreshold - totalAskSize) / (goodThreshold - fairThreshold)
        return ratio * 0.5
    else if totalAskSize >= poorThreshold:
        // 流动性差，线性映射到 [0.5, 1.0]
        ratio = (fairThreshold - totalAskSize) / (fairThreshold - poorThreshold)
        return 0.5 + ratio * 0.5
    else:
        return 1.0  // 流动性极差，拉满

    return clamp(x5, 0, 1)
```

### 4.3 Progress 计算

#### 回归模型
```go
function calculateProgress(factors, weights):
    // Progress = a₁·x₁ + a₂·x₂ + a₃·x₃ + a₄·x₄
    progress = weights.Time * factors.Time +
               weights.Exposure * factors.Exposure +
               weights.Timeout * factors.Timeout +
               weights.Deviation * factors.Deviation

    // 限制在 [0, 1]
    return clamp(progress, 0, 1)
```

### 4.4 混合定价 (Running 阶段)

**重要**: 此函数仅用于 Running 阶段。End 阶段直接返回 Best Ask。

#### 定价公式
```go
function calculateMixedPriceForRunning(targetPrice, marketBid, progress):
    // HedgePrice = TargetPrice × (1 - Progress) + MarketBid × Progress
    // 仅用于 Running 阶段，MarketBid = Best Bid (买一价)

    if marketBid == 0:
        // 盘口不可用，使用目标价格
        return targetPrice

    hedgePrice = targetPrice * (1 - progress) + marketBid * progress

    // 直接返回计算出的对冲价格，不做成本上限限制
    // 极端情况下允许超出 maxPrice，接受成本超支以确保对冲成交，避免 panic sell
    return hedgePrice
```

### 4.5 主流程整合 (伪代码)

**触发时机**:
1. **Grid 铺单成交后立即触发** - 有新的净敞口产生时实时对冲
2. **hedge_retry_interval 定时兜底触发** - 定期检查并调整对冲单价格

#### Running 阶段对冲流程

```go
function CheckAndHedge_Running(ctx, remaining, total, orderBookWatcher):
    // 1. 获取净仓位
    netPosition = position.GetNetPosition()
    if netPosition == 0:
        return  // 无需对冲

    // 2. 计算对冲参数
    hedgeTokenID, outcome, entryPrice, hedgeSize = calculateHedgeParams(netPosition)

    // 3. 计算成本上限
    maxPrice = maxTotalCost - entryPrice
    if maxPrice <= 0:
        error "max price <= 0"

    // 4. 获取盘口价格 (Running 阶段用买一价)
    marketBid = orderBookWatcher.GetBestBid(hedgeTokenID)  // 买一价，maker 参考

    // 5. 计算目标价格（基于利润的期望买入价）
    profitRatio = config.ProfitRatio  // 从配置读取，越小利润空间越大
    targetPrice = entryPrice + (maxPrice - entryPrice) * profitRatio

    // 6. 计算各个因子
    factors = ProgressFactors{
        Time:      calculateTimeFactor(remaining, total, closeWindow),
        Exposure:  calculateExposureFactor(netPosition, singleSideGridSize),
        Timeout:   calculateTimeoutFactor(getHedgeDuration(), config.Timeout),
        Deviation: calculateDeviationFactor(targetPrice, marketBid, config.Deviation),
        // Liquidity: calculateLiquidityFactor(hedgeTokenID, orderBookWatcher, config.Liquidity),  // 可选，暂不启用
    }

    // 7. 计算 Progress
    progress = calculateProgress(factors, config.Weights)

    // 8. 混合定价 (Running 阶段)
    // 不对 hedgePrice 做 maxPrice 限制，接受成本超支以确保成交
    hedgePrice = calculateMixedPriceForRunning(targetPrice, marketBid, progress)

    // 9. 生成订单并下单
    orders = generateHedgeOrders(hedgeSize, hedgePrice, hedgeTokenID)

    // 10. 撤销旧对冲单
    cancelOldHedgeOrders()

    // 11. 下新对冲单 (maker 挂单)
    placeOrders(orders)

    log "Running 对冲: progress=%.3f, target=%.2f, bid=%.2f, final=%.2f",
        progress, targetPrice, marketBid, hedgePrice
```

#### End 阶段平仓流程

```go
function PanicSell_End(ctx, orderBookWatcher):
    // End 阶段不使用混合定价公式，直接用卖一价 taker 平仓

    netPosition = position.GetNetPosition()
    if netPosition == 0:
        return

    // 确定卖出方向
    sellTokenID = if netPosition > 0 then upTokenID else downTokenID
    sellSize = abs(netPosition)

    // 获取卖一价 (taker 快速成交)
    marketAsk = orderBookWatcher.GetBestAsk(sellTokenID)
    if marketAsk == 0:
        marketAsk = 0.01  // fallback 最低价

    // 直接以卖一价下单 (taker 吃单)
    order = createMarketOrder(sellTokenID, sellSize, marketAsk)
    placeOrder(order)

    log "End 平仓: taker 卖出 %d @ %.3f", sellSize, marketAsk
```

### 4.6 关键辅助函数

```go
// 获取单边铺单量
function getSingleSideGridSize():
    total = sum(gridConfig.Levels[i].Size for all i)
    return total

// 获取对冲持续时间
function getHedgeDuration():
    if hedgeStartTime is not set:
        return 0
    return now() - hedgeStartTime

// 获取市场参考价 (Running 阶段对冲)
function getMarketBidForRunning(tokenID, orderBookWatcher):
    // Running 阶段用买一价作为 maker 挂单参考
    bbo = orderBookWatcher.GetOrderBookBBO()
    bidPrice = bbo.GetBid(tokenID)

    if bidPrice is null:
        return 0  // 盘口不可用

    return bidPrice  // Best Bid (买一价)

// 获取市场价格 (End 阶段平仓)
function getMarketAskForEnd(tokenID, orderBookWatcher):
    // End 阶段用卖一价作为 taker 快速成交价
    bbo = orderBookWatcher.GetOrderBookBBO()
    askPrice = bbo.GetAsk(tokenID)

    if askPrice is null:
        return 0.01  // fallback 最低价

    return askPrice  // Best Ask (卖一价)
```

**阶段区分说明**:

| 阶段 | 函数 | 使用价格 | 定价方式 | 目的 |
|------|------|---------|---------|------|
| **Running** | `getMarketBidForRunning` | Best Bid | 使用混合定价公式 | Maker 挂单，争取返利 |
| **End** | `getMarketAskForEnd` | Best Ask | 直接用卖一价 | Taker 吃单，快速平仓 |

**关键差异**:
- **Running**: 计算 Progress → 混合定价 → maker 挂单 → 等待成交
- **End**: 不计算 Progress → 直接卖一价 → taker 吃单 → 立即成交

---

## 5. 配置参数

### 5.1 strategy.yaml 配置

```yaml
hedge:
  # 基础配置
  max_total_cost: 0.99          # 成本目标（非硬性上限，极端情况可超出）
  hedge_retry_interval: "60s"   # 对冲重试间隔（定时兜底触发）
  profit_ratio: 0.3             # 定价进度系数（越小利润空间越大，建议 0.3-0.5）

  # Progress 回归模型配置
  progress:
    # 回归权重 (a₁, a₂, a₃, a₄)
    weights:
      time: 0.4        # a₁: 时间因子权重
      exposure: 0.3    # a₂: 敞口因子权重
      timeout: 0.4     # a₃: 超时因子权重
      deviation: 0.5   # a₄: 偏离因子权重
      # 注意: 总和可以 > 1.0，允许多因子叠加快速达到 1

    # 超时因子配置
    timeout_factor:
      threshold: "3m"      # 超时阈值：3 分钟开始计算
      max_overtime: "5m"   # 最大超时：超时 5 分钟后 x₃ = 1.0

    # 偏离因子配置
    deviation_factor:
      threshold: 0.15      # 偏离阈值：15% 开始计算 (市场价比目标价高 15%)
      max_deviation: 0.50  # 最大偏离：50% 后 x₄ = 1.0 (市场价比目标价高 50%+)

    # 流动性因子配置（可选，当前暂不启用）
    liquidity_factor:
      enabled: false            # 是否启用流动性因子
      depth_levels: 5           # 扫描订单簿前 N 档
      good_threshold: 1000      # 流动性充足阈值 (shares)
      fair_threshold: 500       # 流动性一般阈值 (shares)
      poor_threshold: 200       # 流动性差阈值 (shares)
```

### 5.2 Config 结构体

```go
// config/hedge.go
type HedgeConfig struct {
    MaxTotalCost       float64 `yaml:"max_total_cost"`
    HedgeRetryInterval string  `yaml:"hedge_retry_interval"`
    ProfitRatio        float64 `yaml:"profit_ratio"`

    Progress ProgressConfig `yaml:"progress"`
}

type ProgressConfig struct {
    Weights         ProgressWeights        `yaml:"weights"`
    TimeoutFactor   TimeoutFactorConfig    `yaml:"timeout_factor"`
    DeviationFactor DeviationFactorConfig  `yaml:"deviation_factor"`
    LiquidityFactor LiquidityFactorConfig  `yaml:"liquidity_factor"`  // 可选
}

type ProgressWeights struct {
    Time      float64 `yaml:"time"`
    Exposure  float64 `yaml:"exposure"`
    Timeout   float64 `yaml:"timeout"`
    Deviation float64 `yaml:"deviation"`
    Liquidity float64 `yaml:"liquidity"`  // 可选，暂不使用
}

type TimeoutFactorConfig struct {
    Threshold   string `yaml:"threshold"`    // "3m"
    MaxOvertime string `yaml:"max_overtime"` // "5m"
}

type DeviationFactorConfig struct {
    Threshold    float64 `yaml:"threshold"`
    MaxDeviation float64 `yaml:"max_deviation"`
}

type LiquidityFactorConfig struct {
    Enabled        bool    `yaml:"enabled"`          // 是否启用
    DepthLevels    int     `yaml:"depth_levels"`     // 前 N 档
    GoodThreshold  float64 `yaml:"good_threshold"`   // 流动性充足
    FairThreshold  float64 `yaml:"fair_threshold"`   // 流动性一般
    PoorThreshold  float64 `yaml:"poor_threshold"`   // 流动性差
}
```

### 5.3 推荐配置方案

#### 方案 A: 保守配置（偏向理论价格）

```yaml
weights:
  time: 0.6        # 主要依赖时间
  exposure: 0.2    # 敞口影响小
  timeout: 0.2     # 超时影响小
  deviation: 0.3   # 偏离影响中等
  liquidity: 0.0   # 不启用
```

**适用场景**: 震荡市场为主，追求利润最大化

---

#### 方案 B: 激进配置（快速响应市场）

```yaml
weights:
  time: 0.3        # 时间影响小
  exposure: 0.5    # 敞口高权重
  timeout: 0.6     # 超时高权重
  deviation: 0.7   # 偏离高权重
  liquidity: 0.0   # 不启用
```

**适用场景**: 单边市场较多，追求成交率和风险控制

---

#### 方案 C: 平衡配置（推荐起点，当前使用）

```yaml
weights:
  time: 0.4        # 40% 时间基准
  exposure: 0.3    # 30% 风险控制
  timeout: 0.4     # 40% 成交紧迫性
  deviation: 0.5   # 50% 市场适应性
  liquidity: 0.0   # 不启用（BTC 15min 流动性充足）
  # 总和 1.6，允许多因子叠加
```

**适用场景**: 通用场景，平衡利润和风险

---

#### 方案 D: 启用流动性因子（小币种市场）

```yaml
weights:
  time: 0.3
  exposure: 0.3
  timeout: 0.3
  deviation: 0.5
  liquidity: 0.4   # 启用流动性因子

liquidity_factor:
  enabled: true
  depth_levels: 5
  good_threshold: 1000
  fair_threshold: 500
  poor_threshold: 200
```

**适用场景**: 流动性较差的小币种市场

---

## 6. 案例验证

### 6.1 Market 2 (单边上涨) - 核心时刻

**配置**: `weights: {time: 0.4, exposure: 0.3, timeout: 0.4, deviation: 0.5}`

#### 时刻: 01:05:46 (UP 累计 36份，DOWN 暴涨到 0.88/0.90)

```
市场状态:
  净敞口: +36 (持有 UP，平均成本 0.23)
  DOWN 盘口: Bid 0.88 / Ask 0.90 (暴涨)
  对冲单: 已挂 4 分钟未成交

成本计算:
  entryPrice: 0.23 | maxPrice: 0.76 | profitRatio: 0.3
  targetPrice: 0.23 + (0.76-0.23)×0.3 = 0.389
  marketBid: 0.88

因子计算:
  x₁ (time): 5/12 = 0.417
  x₂ (exposure): 36/40 = 0.9
  x₃ (timeout): (4-3)/5 = 0.2
  x₄ (deviation): (0.88-0.389)/0.389 = 1.262 → 1.0 (拉满)

Progress = 0.4×0.417 + 0.3×0.9 + 0.4×0.2 + 0.5×1.0 = 1.017 → 1.0

定价:
  HedgePrice = 0.389×0.0 + 0.88×1.0 = 0.88

结果: 在 0.88 挂单 (超出 maxPrice 0.76，但不限制)
```

**关键观察**:
- 偏离因子 x₄ = 1.0，检测到市场价 (0.88) 远高于目标价 (0.389)
- Progress 达到 1.0，完全跟随市场价
- 接受成本超支 (0.88 > 0.76)，确保对冲成交

---

### 6.2 Market 3 (震荡市场) - 核心时刻

#### 时刻: 01:17:02 (UP 累计 40份，DOWN 盘口 0.58/0.60)

```
市场状态:
  净敞口: +40 (持有 UP，平均成本 0.41)
  DOWN 盘口: Bid 0.58 / Ask 0.60 (温和上涨)

成本计算:
  entryPrice: 0.41 | maxPrice: 0.58 | profitRatio: 0.3
  targetPrice: 0.41 + (0.58-0.41)×0.3 = 0.461
  marketBid: 0.58

因子计算:
  x₁ (time): 2/12 = 0.167
  x₂ (exposure): 40/40 = 1.0
  x₃ (timeout): 0.0
  x₄ (deviation): (0.58-0.461)/0.461 = 0.258 → 0.309

Progress = 0.4×0.167 + 0.3×1.0 + 0 + 0.5×0.309 = 0.522

定价:
  HedgePrice = 0.461×0.478 + 0.58×0.522 = 0.523

结果: 在 0.52 挂单 (混合定价，保持利润空间)
```

**关键观察**:
- Progress 适中 (0.522)，主要由敞口因子驱动
- 市场价略高于目标价，但偏离不大，适度跟随
- 震荡市场中平衡利润和成交率

---

### 6.3 对比总结

| 场景 | 旧策略 | 新策略 | 效果 |
|------|--------|--------|------|
| **Market 2 单边** | 目标价 0.7，市场 0.9，无法成交 | Progress 1.0，出价 0.88，跟随市场 | 减少 panic sell ✅ |
| **Market 3 震荡** | 固定理论价 | Progress 0.52，出价 0.52，平衡定价 | 保持利润空间 ✅ |

---
