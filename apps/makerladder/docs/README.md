# Maker Ladder 策略实现方案

> 双向 Maker 阶梯做市对冲策略

## 文档目录

| 文档 | 内容 |
|------|------|
| [01_architecture.md](./01_architecture.md) | 系统架构设计 |
| [02_modules.md](./02_modules.md) | 核心模块详解 |
| [03_config.md](./03_config.md) | 配置文件说明 |
| [04_flow.md](./04_flow.md) | 执行流程详解 |
| [05_risk.md](./05_risk.md) | 风控机制 |
| [06_optimizations.md](./06_optimizations.md) | **设计优化 (v2)** |
| [07_gaps_and_improvements.md](./07_gaps_and_improvements.md) | **缺陷分析与优化建议** |

---

## 快速概览

### 策略核心逻辑

```
1. 开盘铺单    → 双边布设阶梯买单 (Up + Down)
2. 动态对冲    → 一边成交后，在另一边挂对冲单
3. 循环做市    → 配平后 Merge 回收资金，继续铺单
4. 收盘决断    → 处理残余敞口，止损或持有
```

### 系统架构

```
┌─────────────────────────────────────────┐
│              Engine                     │
│  ┌─────────┐ ┌──────┐ ┌─────────────┐  │
│  │ Opening │ │Hedge │ │   EndGame   │  │
│  │  Mgr    │ │Mgr   │ │   Handler   │  │
│  └────┬────┘ └──┬───┘ └──────┬──────┘  │
│       └─────────┼────────────┘         │
│                 ▼                      │
│  ┌────────────────────────────────┐   │
│  │   Position Tracker + Merge     │   │
│  └────────────────────────────────┘   │
│                 │                      │
│                 ▼                      │
│  ┌────────────────────────────────┐   │
│  │     SDK Integration Layer      │   │
│  │ (Market/Trading/Polygon)       │   │
│  └────────────────────────────────┘   │
└─────────────────────────────────────────┘
```

### 文件结构

```
apps/makerladder/
├── main.go                    # 入口
├── etc/
│   ├── account.yaml           # 账户配置
│   └── strategy.yaml          # 策略配置
├── internal/
│   ├── config/                # 配置加载
│   ├── engine/                # 策略引擎 (状态机、生命周期)
│   ├── strategy/              # 策略组件 (Opening, Hedge, EndGame)
│   ├── position/              # 持仓跟踪 (MATCHED/MINED 双层)
│   ├── order/                 # 订单管理
│   ├── tracker/               # WebSocket 成交监听
│   ├── merge/                 # Gasless Merge 管理
│   ├── lifecycle/             # 市场生命周期管理
│   └── types/                 # 公共类型定义
└── docs/                      # 设计文档
```

### 核心参数

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `ladder_levels` | 5 级 | 阶梯挂单配置 |
| `max_total_cost` | 0.95 | 目标总成本上限 |
| `initial_spread` | 0.05 | 双边价差保护 |
| `panic_sell_threshold` | 0.30 | 恐慌卖出阈值 |
| `close_window` | 1m | 收盘前窗口 |

### SDK 依赖

- **Market 模块**: 获取市场信息
- **Trading 模块**: CLOB 下单/取消、WebSocket 成交推送
- **Polygon 模块**: Gasless Merge

---

## 评审要点

请重点评审以下内容：

1. **架构设计** ([01_architecture.md](./01_architecture.md))
   - 模块划分是否合理
   - 状态机设计是否完整
   - 并发模型是否安全

2. **执行流程** ([04_flow.md](./04_flow.md))
   - 开盘铺单逻辑
   - 对冲触发时机
   - Merge 循环机制
   - 收盘处理策略

3. **风控机制** ([05_risk.md](./05_risk.md))
   - 价差风控是否充分
   - 持仓限制是否合理
   - 紧急处理是否完备

4. **配置设计** ([03_config.md](./03_config.md))
   - 参数是否易于调整
   - 默认值是否合理
