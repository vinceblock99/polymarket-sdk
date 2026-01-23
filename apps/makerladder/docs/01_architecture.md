# Maker Ladder 策略 - 系统架构设计

## 1. 概述

Maker Ladder 是一个双向做市对冲策略，通过在 BTC/ETH 15 分钟涨跌预测市场上同时布设 YES (Up) 和 NO (Down) 两侧的阶梯买单，捕捉价格波动获利。

### 1.1 核心目标

1. **赚取价差**：通过 `$1 - (P_up + P_down)` 的价差获利
2. **赚取 Maker 返佣**：所有挂单都作为 Maker，获得负费率返佣
3. **降低风险**：双边对冲，避免单向敞口

### 1.2 技术栈

- **语言**: Go 1.24+
- **SDK**: polymarket-sdk (内部模块)
- **配置**: YAML
- **日志**: slog (结构化日志)

---

## 2. 系统架构图

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                           Maker Ladder Strategy                             │
├─────────────────────────────────────────────────────────────────────────────┤
│                                                                             │
│  ┌──────────────────────────────────────────────────────────────────────┐  │
│  │                         Strategy Engine                               │  │
│  │  ┌────────────┐  ┌────────────┐  ┌────────────┐  ┌────────────────┐  │  │
│  │  │  Opening   │  │  Dynamic   │  │  EndGame   │  │   Lifecycle    │  │  │
│  │  │   Grid     │──▶│  Balance   │──▶│  Handler   │  │   Manager      │  │  │
│  │  │  Manager   │  │  Manager   │  │            │  │                │  │  │
│  │  └────────────┘  └────────────┘  └────────────┘  └────────────────┘  │  │
│  └──────────────────────────────────────────────────────────────────────┘  │
│                              │                                              │
│                              ▼                                              │
│  ┌──────────────────────────────────────────────────────────────────────┐  │
│  │                       Position & Risk Manager                         │  │
│  │  ┌────────────────┐  ┌────────────────┐  ┌────────────────────────┐  │  │
│  │  │   Position     │  │    Risk        │  │      Balance           │  │  │
│  │  │   Tracker      │  │    Control     │  │      Manager           │  │  │
│  │  └────────────────┘  └────────────────┘  └────────────────────────┘  │  │
│  │                                              (Reserve Capital)       │  │
│  └──────────────────────────────────────────────────────────────────────┘  │
│                              │                                              │
│                              ▼                                              │
│  ┌──────────────────────────────────────────────────────────────────────┐  │
│  │                        SDK Integration Layer                          │  │
│  │                                                                       │  │
│  │  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐  │  │
│  │  │   Market    │  │  OrderBook  │  │   Trading   │  │   Polygon   │  │  │
│  │  │   Client    │  │   Client    │  │   Client    │  │   Client    │  │  │
│  │  │  (Gamma)    │  │    (WS)     │  │   (CLOB)    │  │ (Async/Wrk) │  │  │
│  │  └─────────────┘  └─────────────┘  └─────────────┘  └─────────────┘  │  │
│  └──────────────────────────────────────────────────────────────────────┘  │
│                                                                             │
└─────────────────────────────────────────────────────────────────────────────┘
                                    │
                                    ▼
          ┌──────────────────────────────────────────────────────┐
          │                  Polymarket Platform                  │
          │  ┌────────────┐  ┌────────────┐  ┌────────────────┐  │
          │  │ Gamma API  │  │ CLOB API   │  │ Polygon Chain  │  │
          │  │ (Markets)  │  │ (Trading)  │  │  (Gasless)     │  │
          │  └────────────┘  └────────────┘  └────────────────┘  │
          └──────────────────────────────────────────────────────┘
```

---

## 3. 核心模块说明

### 3.1 Strategy Engine (策略引擎)

策略执行的核心，包含四个子模块：

| 模块 | 职责 | 触发时机 |
|------|------|----------|
| **Opening Grid Manager** | 开盘铺单，布设双边阶梯买单 | 市场开盘 / 策略启动 |
| **Dynamic Balance Manager** | 监控持仓，动态对冲 (Optimistic Hedge) | 持续运行 |
| **EndGame Handler** | 收盘前强制平仓/结算 | 收盘前 1 分钟 |
| **Lifecycle Manager** | 管理市场轮次切换 | 市场结算后 |

### 3.2 Position & Risk Manager (持仓与风控)

| 模块 | 职责 |
|------|------|
| **Position Tracker** | 跟踪 Up/Down 持仓，计算净敞口 |
| **Risk Control** | 最大持仓限制、价差风控、紧急止损 |
| **Balance Manager** | USDC 余额管理、资金分配、**备用金(Reserve)管理** |

### 3.3 SDK Integration Layer (SDK 集成层)

直接调用 polymarket-sdk 的各个模块：

| SDK 模块 | 用途 |
|----------|------|
| **Market Client** | 获取市场信息、Token IDs |
| **OrderBook Client** | WebSocket 实时订单簿数据 |
| **Trading Client** | 下单、取消订单、查询订单 |
| **Polygon Client** | Gasless Merge 操作 (**Worker 异步执行**) |

---

## 4. 数据流

```
┌─────────────┐                    ┌─────────────┐
│  WebSocket  │ ──── 行情推送 ────▶│  OrderBook  │
│  (Polymarket)│                   │   Client    │
└─────────────┘                    └──────┬──────┘
                                          │
                                          ▼
                                   ┌─────────────┐
                                   │  Strategy   │
                                   │   Engine    │
                                   └──────┬──────┘
                                          │
           ┌──────────────────────────────┼──────────────────────────────┐
           │                              │                              │
           ▼                              ▼                              ▼
    ┌─────────────┐              ┌─────────────┐              ┌─────────────┐
    │  创建订单   │              │  取消订单   │              │ Async Merge │
    │  (CLOB)     │              │  (CLOB)     │              │   Worker    │
    └─────────────┘              └─────────────┘              └──────┬──────┘
           │                                                         │
           ▼                                                         ▼
    (优先使用 Reserve)                                        (批量/异步执行)
```

---

## 5. 并发模型

### 5.1 Goroutine 结构

```go
main goroutine
    │
    ├── orderbook.Subscribe()      // WebSocket 连接管理
    │       └── Updates() channel  // 行情更新通道
    │
    ├── strategyLoop()             // 主策略循环
    │       ├── processUpdate()    // 处理行情更新
    │       ├── checkHedge()       // 检查对冲需求 (Optimistic)
    │       └── checkEndgame()     // 检查收盘处理
    │
    ├── mergeWorker()              // 异步 Merge 工作流
    │       └── mergeChan          // 接收 Merge 任务
    │
    ├── positionSyncLoop()         // 持仓同步 (定时)
    │
    └── metricsLoop()              // 指标上报 (定时)
```

### 5.2 Channel 设计

| Channel | 方向 | 用途 |
|---------|------|------|
| `orderbook.Updates()` | 单向读 | 接收订单簿更新 |
| `orderChan` | 内部 | 订单执行队列 |
| `mergeChan` | 内部 | **发送异步 Merge 请求** |
| `shutdownChan` | 内部 | 优雅关闭信号 |

---

## 6. 状态机

### 6.1 策略状态

```
                                 ┌─────────────┐
                                 │    INIT     │
                                 └──────┬──────┘
                                        │ 初始化完成
                                        ▼
                                 ┌─────────────┐
        ┌───────── 窗口期结束 ───│   OPENING   │
        │                        └──────┬──────┘
        │                               │ 铺单完成
        │                               ▼
        │                        ┌─────────────┐
        │    ┌───── 对冲完成 ───│   RUNNING   │◀──┐
        │    │                   └──────┬──────┘   │
        │    │                          │ 成交触发 │
        │    │                          ▼          │
        │    │                   ┌─────────────┐   │
        │    │                   │   HEDGING   │───┘
        │    │                   └─────────────┘
        │    │                          │
        │    ▼                          │ 收盘前 1 分钟
        │  ┌─────────────┐              │
        └─▶│   ENDGAME   │◀─────────────┘
           └──────┬──────┘
                  │ 处理完成
                  ▼
           ┌─────────────┐
           │   STOPPED   │
           └─────────────┘
```

### 6.2 订单状态

```
PENDING ──▶ LIVE ──┬──▶ MATCHED (部分/全部)
                   │
                   └──▶ CANCELED
```

---

## 7. 文件结构

```
apps/makerladder/
├── main.go                    # 入口
├── etc/
│   ├── account.yaml           # 账户配置 (私钥、API凭证)
│   └── strategy.yaml          # 策略配置
├── internal/
│   ├── config/                # 配置加载与类型定义
│   │   ├── config.go
│   │   └── types.go
│   ├── engine/                # 策略引擎 (状态机、生命周期)
│   │   ├── engine.go          # 核心定义、构造器、Start/Stop
│   │   ├── engine_state.go    # 状态机逻辑 (状态转换、处理)
│   │   ├── engine_trade.go    # WebSocket 成交处理
│   │   ├── engine_internal.go # 内部辅助方法
│   │   ├── state.go           # 状态枚举定义
│   │   ├── stats.go           # 运行统计
│   │   └── market_watcher.go  # 市场状态监控
│   ├── strategy/              # 策略组件
│   │   ├── opening.go         # 开盘铺单逻辑
│   │   ├── hedge.go           # 对冲逻辑
│   │   └── endgame.go         # 收盘处理
│   ├── position/              # 持仓跟踪 (MATCHED/MINED 双层)
│   │   └── tracker.go
│   ├── order/                 # 订单管理
│   │   └── manager.go
│   ├── tracker/               # WebSocket 成交监听
│   │   ├── watcher.go         # 连接管理、消息分发
│   │   └── types.go           # Fill 等类型定义
│   ├── merge/                 # Gasless Merge 管理
│   │   └── manager.go
│   ├── lifecycle/             # 市场生命周期管理
│   │   └── manager.go
│   └── types/                 # 公共类型定义
│       └── market.go
└── docs/                      # 设计文档
```

---

## 8. 依赖关系

```go
import (
    // 内部 SDK 模块
    "poly/polymarket-sdk"
    "poly/polymarket-sdk/auth"
    "poly/polymarket-sdk/config"
    "poly/polymarket-sdk/market"
    "poly/polymarket-sdk/orderbook"
    "poly/polymarket-sdk/trading"
    "poly/polymarket-sdk/polygon"

    // 标准库
    "context"
    "log/slog"
    "time"

    // 第三方
    "github.com/shopspring/decimal"
    "gopkg.in/yaml.v3"
)
```

---

## 9. 部署架构

```
┌─────────────────────────────────────────────────┐
│              Production Environment              │
├─────────────────────────────────────────────────┤
│                                                 │
│  ┌─────────────┐      ┌─────────────────────┐  │
│  │   Server    │      │    Config Files     │  │
│  │ (makerladder│      │ ┌─────────────────┐ │  │
│  │   binary)   │◀────▶│ │ account.yaml    │ │  │
│  └─────────────┘      │ │ (encrypted)     │ │  │
│         │             │ ├─────────────────┤ │  │
│         │             │ │ strategy.yaml   │ │  │
│         ▼             │ └─────────────────┘ │  │
│  ┌─────────────┐      └─────────────────────┘  │
│  │   Logs      │                               │
│  │ (stdout/    │                               │
│  │  file)      │                               │
│  └─────────────┘                               │
│                                                 │
└─────────────────────────────────────────────────┘
```

---

## 10. 下一步

详见以下文档：
- [02_modules.md](./02_modules.md) - 核心模块详解
- [03_config.md](./03_config.md) - 配置文件说明
- [04_flow.md](./04_flow.md) - 执行流程详解
- [05_risk.md](./05_risk.md) - 风控机制
