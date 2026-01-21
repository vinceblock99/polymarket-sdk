# MakerLadder

Polymarket 15分钟市场做市策略，通过在 UP/DOWN 双边铺设网格单，并在出现净敞口时自动对冲。

## 项目架构

```
apps/makerladder/
├── main.go                     # 入口，加载配置并启动引擎
├── etc/
│   ├── account.yaml            # 账户配置（私钥、签名类型）
│   └── strategy.yaml           # 策略配置
└── internal/
    ├── config/                 # 配置加载与校验
    │   ├── config.go
    │   └── types.go
    ├── strategy/               # 核心策略引擎
    │   ├── engine.go           # 主循环与状态机
    │   ├── state.go            # 状态定义与转换
    │   ├── opening.go          # 开盘铺单
    │   ├── hedge.go            # 对冲管理
    │   ├── endgame.go          # 收盘处理
    │   ├── market_watcher.go   # 市场时间监控
    │   └── stats.go            # 统计输出
    ├── order/                  # 订单管理
    │   ├── manager.go          # 订单跟踪与创建
    │   ├── ladder.go           # 网格/对冲订单生成
    │   └── types.go
    ├── position/               # 仓位跟踪
    │   └── tracker.go          # 持仓与均价计算
    ├── merge/                  # 合并操作
    │   └── manager.go          # 异步批量 merge
    └── lifecycle/              # 市场轮换
        └── manager.go          # 自动切换下一个15分钟市场
```

## 状态机

```
                                ┌─────────────────────────────────────────────────┐
                                │                                                 │
                                v                                                 │
┌──────────┐   market    ┌───────────┐  open_window   ┌─────────┐  close_window   │
│          │   started   │           │   expired      │         │   approaching   │
│   INIT   │ ──────────> │  OPENING  │ ─────────────> │ RUNNING │ ───────────┐    │
│          │             │           │                │         │            │    │
└──────────┘             └───────────┘                └─────────┘            │    │
     │                        │                            │ ^               │    │
     │ too late               │ net != 0         net != 0  │ │ net == 0      │    │
     │ for opening            │ (立即对冲)                  v │               │    │
     │                        │                       ┌─────────┐            │    │
     │                        │                       │         │            │    │
     v                        └─────────────────────> │ HEDGING │ ───────────┤    │
┌──────────────────┐                                  │         │            │    │
│                  │                                  └─────────┘            │    │
│ WAITING_NEXT_MKT │────────────────────────────────────────────────────┐    │    │
│                  │  market ended                                      │    │    │
└──────────────────┘                                                    │    v    │
     ^                                                              ┌─────────┐   │
     │                                                              │         │   │
     │                                                              │ ENDGAME │   │
     │                                                              │         │   │
     │                                                              └─────────┘   │
     │                                                                   │        │
     │  auto_rotate                    ┌───────────────┐  market_ended   │        │
     │  enabled                        │               │ <───────────────┘        │
     └──────────────────────────────── │ MARKET_SWITCH │ ─────────────────────────┘
                                       │               │
                                       └───────────────┘
                                              │
                                              │ auto_rotate disabled
                                              v
                                       ┌───────────┐
                                       │  STOPPED  │
                                       └───────────┘
```

## 状态说明

| 状态 | 说明 | 执行操作 |
|------|------|----------|
| **INIT** | 等待市场开始 | 不下单，监控市场时间 |
| **OPENING** | 开盘铺单阶段 | 赎回上一盘残余 token，在 UP/DOWN 双边铺设网格买单；**铺单成交产生净仓位时立即进入 HEDGING** |
| **RUNNING** | 正常运行 | 监控成交、同步仓位、队列 merge（净仓=0） |
| **HEDGING** | 对冲阶段 | 下对冲单减少净敞口（净仓≠0） |
| **ENDGAME** | 收盘阶段 | 撤销所有订单，评估仓位盈亏 |
| **WAITING_NEXT_MARKET** | 等待下一盘 | 启动太晚，跳过当前市场 |
| **MARKET_SWITCH** | 市场切换 | 撤单、flush merge、赎回、切换市场 |
| **STOPPED** | 终止 | 停止所有操作 |

## 对冲算法

当净仓位 ≠ 0 时触发对冲：

### 1. 对冲方向
- 净仓 > 0（多 UP）→ 买入 DOWN
- 净仓 < 0（多 DOWN）→ 买入 UP

### 2. 最大对冲价格
```
maxPrice = max_total_cost - entryPrice
```
- `max_total_cost`: 配置的最大总成本（如 0.98）
- `entryPrice`: 已持有头寸的均价

### 3. 价格衰减（Progress Decay）
随时间推移，对冲价格逐渐激进：

```go
// 线性衰减
progress = 1 - (remaining / total)

// 指数衰减 (k=3)
progress = 1 - exp(-k * elapsedRatio)
```

### 4. 对冲价格计算
```go
ratio = levelPrice / highestLevelPrice
base = maxPrice * ratio
aggressive = maxPrice * progress
price = base + aggressive * (1 - ratio)
```

- `progress=0`: 保守价格（接近 base）
- `progress=1`: 激进价格（接近 maxPrice）

## 配置说明

### account.yaml
```yaml
# 私钥（也可通过 POLYMARKET_PRIVATE_KEY 环境变量设置）
private_key: "0x..."

# 签名类型: eoa | polyproxy | polygnosissafe
signature_type: "eoa"

# 可选：Builder 中继配置（用于 gasless 交易）
builder:
  address: ""
  api_key: ""
  secret: ""
  passphrase: ""
```

### strategy.yaml
```yaml
market:
  # 仅配置 base_slug 与 step_seconds
  # 其余信息由 SDK 根据 slug 自动解析
  base_slug: "btc-updown-15m-1768747500"
  step_seconds: 900            # 固定 15m 市场

grid:
  # 网格层级（价格降序、数量升序）
  ladder_levels:
    - price: 0.35
      size: 5
    - price: 0.30
      size: 10
    - price: 0.25
      size: 15
    - price: 0.20
      size: 20
    - price: 0.15
      size: 25
    - price: 0.10
      size: 30
  open_window_duration: "5m"   # 开盘窗口时长
  initial_spread: 0.10         # 初始价差要求（UP + DOWN < 1 - spread）

hedge:
  max_total_cost: 0.98         # 最大总成本（UP + DOWN）
  hedge_price_decay: "linear"  # 价格衰减模式: linear | exponential
  hedge_retry_interval: "60s"  # 对冲重试间隔
  max_position_size: 1000      # 单次对冲最大数量

endgame:
  close_window: "1m"           # 收盘前进入 ENDGAME 的时间
  panic_sell_threshold: 0.05   # 恐慌抛售阈值

merge:
  merge_threshold: 50          # 触发 merge 的最小数量
  force_merge_before_close: "30s"  # 收盘前强制 merge

lifecycle:
  auto_rotate: true            # 自动轮换到下一个市场
  resolution_timeout: "10m"    # 等待市场结算超时
  redeem_retry: 3              # 赎回重试次数

system:
  poll_interval: "1s"          # 主循环轮询间隔
  gasless_merge: true          # 使用 gasless merge
  log_level: "info"            # 日志级别: debug | info | warn | error
```

## 启动方式

### 1. 编译
```bash
cd apps/makerladder
go build -o makerladder .
```

### 2. 配置文件
```bash
mkdir -p etc
# 编辑 etc/account.yaml 和 etc/strategy.yaml
```

### 3. 运行
```bash
# 使用默认配置路径
./makerladder

# 指定配置路径
./makerladder -account etc/account.yaml -strategy etc/strategy.yaml

# 通过环境变量设置私钥
export POLYMARKET_PRIVATE_KEY="0x..."
./makerladder
```

### 4. 信号处理
- `SIGINT` (Ctrl+C): 优雅停止
- `SIGTERM`: 优雅停止

## 核心流程

### 开盘 (OPENING)
1. 赎回上一盘残余 token（如果存在）
2. 检查抵押品余额
3. 生成 UP/DOWN 双边网格订单
4. 校验价差安全性 (`UP + DOWN < 1 - spread`)
5. 提交订单

### 运行 (RUNNING)
1. 同步订单状态和成交
2. 更新仓位（持仓数量、均价）
3. 检测净仓位，触发对冲或队列 merge
4. 监控市场时间

### 对冲 (HEDGING)
1. 计算对冲方向和数量
2. 根据时间进度计算对冲价格
3. 撤销对向网格单
4. 提交对冲订单
5. 净仓位归零后返回 RUNNING

### 收盘 (ENDGAME)
1. 撤销所有订单
2. 评估剩余仓位：
   - 价格 < `panic_sell_threshold`: 恐慌抛售
   - 价格 > 均价: 获利卖出
   - 否则: 持有到期

### 市场切换 (MARKET_SWITCH)
1. 撤销所有订单
2. 强制 flush 待处理 merge
3. 等待市场结算
4. 赎回剩余仓位
5. 重置状态，切换到下一个市场

## 交易时序流程

### 成交同步与对冲触发

```
铺单成交 → syncTrades() → position.ApplyTrade() → checkStateTransition() → HEDGING → checkAndHedge() → 下对冲单
```

#### syncTrades 流程

> **TODO**: 当前每 1 秒轮询一次，后续优化为 WebSocket 订单簿推送

```
1. 拉取最近成交记录 (limit=50)
2. 从旧到新遍历，跳过已处理的 (lastSeenID)
3. 解析并更新仓位 (position.ApplyTrade)
4. 检查可合并数量，推入 merge 队列
5. 有新成交时立即触发状态检查 (checkStateTransition)
   - Opening 状态 + 净仓位 ≠ 0 → 立即转换到 Hedging
   - 状态转换触发 onStateEnter(Hedging) → checkAndHedge()
```

#### 对冲触发时机
1. **成交触发**: 铺单成交后立即触发状态转换，进入 HEDGING 后自动执行对冲（延迟几乎为 0）
2. **定时触发**: 每 `hedge_retry_interval` 检查一次

#### 对冲节流
- 已有对冲单且未到重试间隔时跳过
- 避免频繁撤单/下单

### 对冲订单生成

```
hedgeSize (净仓位) → 计算档位数 → 分配数量 → 生成价格梯度 → 订单列表
```

#### 约束条件
- 最小下单量: 5 shares
- 价格精度: 0.01 (向下取整)
- 最多档位: 6 档

#### 价格计算
```
maxPrice = max_total_cost - entryPrice  // 向下取整到 0.01

// 价格区间随 progress 递增
progress=0: [maxPrice*0.6, maxPrice*0.8]  // 保守
progress=1: [maxPrice*0.9, maxPrice*1.0]  // 激进
```

### 时序图

```mermaid
sequenceDiagram
    participant E as Engine
    participant S as syncTrades
    participant P as Position
    participant ST as StateMachine
    participant H as HedgeManager
    participant M as MergeQueue

    loop 每 1 秒轮询
        E->>S: syncTrades()
        S->>S: 拉取成交记录
        alt 有新成交
            S->>P: ApplyTrade(outcome, side, size, price)
            P-->>S: 更新仓位
            S->>M: Push(mergeableSize)
            S->>ST: checkStateTransition()
            alt Opening + 净仓 ≠ 0
                ST->>ST: 转换到 HEDGING
                ST->>H: onStateEnter(HEDGING) → checkAndHedge()
                H->>H: 计算对冲参数
                H->>H: 撤销对向网格单
                H->>H: 下对冲单
            end
        end
    end
```

## 资金配置建议

保守型配置，从 0.35 开始向下铺单。

### 网格配置 (ladder_levels)

统一覆盖 0.35-0.10 价格区间（6层），通过 size 控制成本：

| 资金 | ladder_levels (price/size) | 网格成本 |
|------|---------------------------|---------|
| 200u | 0.35/5, 0.30/10, 0.25/15, 0.20/20, 0.15/25, 0.10/30 | 32u |
| 500u | 0.35/20, 0.30/30, 0.25/40, 0.20/50, 0.15/60, 0.10/70 | 104u |
| 1000u | 0.35/50, 0.30/70, 0.25/90, 0.20/110, 0.15/130, 0.10/150 | 235u |
| 3000u | 0.35/150, 0.30/220, 0.25/290, 0.20/360, 0.15/430, 0.10/500 | 755u |

### 其他参数配置

| 资金 | initial_spread | max_total_cost | max_position_size | merge_threshold | panic_sell_threshold |
|------|----------------|----------------|-------------------|-----------------|----------------------|
| 200u | 0.30 | 0.94 | 50 | 15 | 0.08 |
| 500u | 0.30 | 0.95 | 120 | 35 | 0.06 |
| 1000u | 0.30 | 0.96 | 250 | 80 | 0.05 |
| 3000u | 0.30 | 0.97 | 750 | 200 | 0.05 |

### 参数说明

| 参数 | 作用 |
|------|------|
| `ladder_levels` | 网格价格/数量，价格降序、数量升序 |
| `initial_spread` | 配置校验，确保 `price*2 < 1-spread` |
| `max_total_cost` | 对冲最大成本，`持仓均价+对冲价 ≤ 此值` |
| `max_position_size` | 单次对冲上限 |
| `merge_threshold` | 触发合并的最小数量 |
| `panic_sell_threshold` | 恐慌抛售价格阈值 |

### 风险应对

| 场景 | 调整方案 |
|------|---------|
| 单边行情 | 降低 `max_total_cost`（如 0.92） |
| 高波动 | 提高 `panic_sell_threshold`（如 0.10） |
| 低流动性 | 减小 `max_position_size`，增大 `merge_threshold` |
