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
    │   ├── types.go
    │   └── config_test.go
    ├── engine/                 # 核心引擎 (状态机、生命周期)
    │   ├── engine.go           # 引擎定义、构造器、Start/Stop
    │   ├── engine_state.go     # 状态机逻辑、状态转换
    │   ├── engine_trade.go     # WebSocket 成交处理
    │   ├── engine_internal.go  # 内部辅助方法
    │   ├── state.go            # 状态枚举定义
    │   ├── stats.go            # 统计输出
    │   └── market_watcher.go   # 市场时间监控
    ├── strategy/               # 交易策略
    │   ├── opening.go          # 开盘铺单
    │   ├── hedge.go            # 对冲管理
    │   └── endgame.go          # 收盘处理
    ├── order/                  # 订单管理
    │   ├── manager.go          # 订单跟踪与创建
    │   ├── ladder.go           # 网格/对冲订单生成
    │   └── types.go
    ├── position/               # 仓位跟踪
    │   └── tracker.go          # 持仓与均价计算 (MATCHED/MINED 双层)
    ├── tracker/                # WebSocket 成交监听
    │   ├── watcher.go          # 成交监听器
    │   └── types.go
    ├── merge/                  # 合并操作
    │   └── manager.go          # 异步批量 merge
    ├── lifecycle/              # 市场轮换
    │   └── manager.go          # 自动切换下一个15分钟市场
    └── types/                  # 公共类型
        └── market.go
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
| **OPENING** | 开盘铺单阶段 | 异步赎回上一盘残余 token，在 UP/DOWN 双边铺设网格买单；**铺单成交产生净仓位时立即进入 HEDGING**；openWindow 内双侧完全成交后自动重新铺单 |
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

### account.yaml (本地配置)
```yaml
# 私钥（也可通过 POLYMARKET_PRIVATE_KEY 环境变量设置）
private_key: "0x..."

# 签名类型: 0=EOA, 1=Proxy, 2=Safe
signature_type: 1

# 可选：Builder 中继配置（用于 gasless 交易）
builder:
  address: "0x..."
  api_key: "..."
  secret: "..."
  passphrase: "..."
```

### AWS Secret 格式 (当 account-source=aws)

在 AWS Secrets Manager 中存储的账户配置 JSON 格式：

```json
{
  "private_key": "0x...",
  "signature_type": 1,
  "builder": {
    "address": "0x...",
    "api_key": "...",
    "secret": "...",
    "passphrase": "..."
  }
}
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

lifecycle:
  auto_rotate: true            # 自动轮换到下一个市场
  redeem_retry: 3              # 赎回重试次数

system:
  poll_interval: "1s"          # 市场时间轮询间隔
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

#### 本地配置文件 (默认)
```bash
# 使用默认配置路径
./makerladder

# 指定配置路径
./makerladder -account etc/account.yaml -strategy etc/strategy.yaml

# 通过环境变量设置私钥
export POLYMARKET_PRIVATE_KEY="0x..."
./makerladder
```

#### AWS Secrets Manager (推荐生产环境)
```bash
# 从 AWS Secrets Manager 加载账户配置
./makerladder -account-source aws -account-secret "polymarket/account" -strategy etc/strategy.yaml
```

### 命令行参数

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `-account-source` | `local` | 账户配置来源: `local` 或 `aws` |
| `-account` | `etc/account.yaml` | 本地账户配置文件路径 (source=local) |
| `-account-secret` | - | AWS Secrets Manager 密钥名称 (source=aws) |
| `-strategy` | `etc/strategy.yaml` | 策略配置文件路径 |
| `-logDir` | `apps/makerladder/logs` | 日志目录 |

### 4. 信号处理
- `SIGINT` (Ctrl+C): 优雅停止
- `SIGTERM`: 优雅停止

## 核心流程

### 开盘 (OPENING)
1. **异步**赎回上一盘残余 token（不阻塞铺单）
2. 检查抵押品余额
3. 生成 UP/DOWN 双边网格订单
4. 校验价差安全性 (`UP + DOWN < 1 - spread`)
5. 提交订单
6. **双侧完全成交后自动重新铺单**（仅 openWindow 时间窗口内）

### 运行 (RUNNING)
1. WebSocket 实时接收成交事件
2. 更新仓位（MATCHED 用于对冲计算，MINED 用于 merge 计算）
3. 检测净仓位，触发对冲或队列 merge
4. 监控市场时间

### 对冲 (HEDGING)
1. 计算对冲方向和数量 (hedgeSize = |net|)
2. 根据时间进度计算对冲价格 (progress 越大价格越激进)
3. 撤销旧对冲单 (如有)，下新对冲单
4. **保留双侧网格单**：成交侧继续挂单，对冲侧防止价格下跌时吃不到低价铺单
5. 净仓位归零后返回 RUNNING

> 详细策略参见 [docs/order-strategy.md](docs/order-strategy.md)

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

### WebSocket 成交监听

系统通过 WebSocket 实时接收成交事件，实现毫秒级对冲触发：

```
WebSocket Trade Event → handleFill() → position.ApplyTrade() → checkStateTransition() → HEDGING → checkAndHedge()
```

#### 仓位双层设计

| 仓位类型 | 更新时机 | 用途 | 延迟 |
|---------|---------|------|------|
| **MATCHED 仓位** | Trade MATCHED 事件 | Hedge 计算 (GetNetPosition) | 实时 |
| **MINED 仓位** | Trade MINED 事件 | Merge 计算 (MergeableSize) | ~15 秒 |

- MATCHED 表示订单撮合成功，但 token 尚未上链
- MINED 表示交易已上链确认，token 可用于 merge 操作

#### 成交处理流程

```
1. WebSocket 收到 MATCHED 事件
2. 解析并更新 MATCHED 仓位 (position.ApplyTrade)
3. 立即触发状态检查 (checkStateTransition)
   - Opening/Running 状态 + 净仓位 ≠ 0 → 转换到 Hedging
   - 状态转换触发 onStateEnter(Hedging) → checkAndHedge()
4. WebSocket 收到 MINED 事件
5. 更新 MINED 仓位 (position.ApplyMinedTrade)
6. 检查可合并数量，推入 merge 队列
```

#### 对冲触发时机
1. **成交触发**: WebSocket 成交事件后立即触发状态转换（延迟 < 100ms）
2. **定时触发**: 每 `hedge_retry_interval` 检查一次

#### 断连处理
- WebSocket 断开后自动重连（指数退避）
- 重连失败超过阈值后进入 STOPPED 状态
- 断连时自动撤销所有订单

### 时序图

```mermaid
sequenceDiagram
    participant WS as WebSocket
    participant E as Engine
    participant P as Position
    participant ST as StateMachine
    participant H as HedgeManager
    participant M as MergeQueue

    WS->>E: Trade MATCHED Event
    E->>P: ApplyTrade(outcome, side, size, price)
    P-->>E: 更新 MATCHED 仓位
    E->>ST: checkStateTransition()
    alt 净仓 ≠ 0
        ST->>ST: 转换到 HEDGING
        ST->>H: onStateEnter(HEDGING) → checkAndHedge()
        H->>H: 计算对冲参数 (方向/价格/数量)
        H->>H: 撤销旧对冲单 (如有)
        H->>H: 下新对冲单 (保留双侧网格单)
    end

    WS->>E: Trade MINED Event
    E->>P: ApplyMinedTrade(outcome, side, size)
    P-->>E: 更新 MINED 仓位
    E->>M: QueueMerge(mergeableSize)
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
