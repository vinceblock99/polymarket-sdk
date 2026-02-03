# 成交消息处理流程

## 概述

MakerLadder 通过 WebSocket 订阅 Polymarket 的订单和交易事件，实现实时成交追踪。
所有成交消息经 FillTracker 处理后，通过 `fillCallback` 统一回调到 `engine.handleFill()` 处理。

## WebSocket 消息类型

| 消息类型 | 说明 |
|---------|------|
| Order PLACEMENT | 订单下达确认 |
| Order UPDATE | 订单状态更新（包含累计成交量） |
| Order CANCELLATION | 订单取消 |
| Trade MATCHED | 交易成交 |
| Trade MINED | 交易上链 |

## 处理流程

```
                              WebSocket 消息
                                    │
                                    ▼
                        FillTracker.HandleMessage()
                                    │
              ┌─────────────────────┴─────────────────────┐
              │                                           │
              ▼                                           ▼
        Order UPDATE                               Trade MATCHED
              │                                           │
              ▼                                           ▼
      handleOrderUpdate()                        handleTradeMatched()
              │                                           │
              ▼                                           ▼
       [我们是 Maker]                              判断 Maker/Taker
              │                                           │
              ▼                               ┌───────────┴───────────┐
       计算成交增量                             │                       │
  (newMatched - prevMatched)                  ▼                       ▼
              │                        [我们是 Taker]          [我们是 Maker]
              │                               │                       │
              │                               │                       ▼
              │                               │              忽略，等 Order UPDATE
              │                               │           (Trade 数据是对手方视角)
              │                               │
              ▼                               ▼
        fillCallback(*fill) ─────────── fillCallback(*fill)
                                 │
                                 ▼
                         engine.handleFill()
                                 │
                                 ▼
                    [engine] order fill received
                                 │
                     ┌───────────┴───────────┐
                     │                       │
                     ▼                       ▼
               更新 MATCHED 仓位          触发状态检查
            (position.ApplyTrade)     (可能进入 HEDGING)
```

## Maker vs Taker 成交

### Maker 成交

当我们挂单被吃时：
- **消息来源**: Order UPDATE
- **处理函数**: `handleOrderUpdate()`
- **数据准确性**: Order UPDATE 中的 `size_matched` 是累计成交量，需计算增量

```go
// 计算本次成交增量
delta := newMatched - prevMatched
```

### Taker 成交

当我们主动吃单时：
- **消息来源**: Trade MATCHED
- **处理函数**: `handleTradeMatched()`
- **数据准确性**: Trade 消息中的 price/size 可直接使用

**注意**: Taker 订单没有 Order PLACEMENT 消息，需要通过 `RegisterTakerOrder()` 预注册订单 ID。

## 消息判断逻辑

`handleTradeMatched()` 中的 Maker/Taker 判断：

```go
// 1. TakerOrderID 在 orderFilled 中 → 我们是 Taker
_, isTaker := t.orderFilled[msg.TakerOrderID]

// 2. MakerOrders 中有我们的订单 → 我们是 Maker
for _, makerOrder := range msg.MakerOrders {
    if _, ok := t.orderFilled[makerOrder.OrderID]; ok {
        isMaker = true
        break
    }
}

// 3. 都不是 → 暂存到 pendingTrades，等待识别
```

## engine.handleFill() 统一处理

所有成交（Maker/Taker）最终都通过 `fillCallback` 回调到 `engine.handleFill()`：

```go
// 数据来源 (由 FillTracker 统一回调):
//   - Maker 成交: Order UPDATE → handleOrderUpdate → fillCallback
//   - Taker 成交: Trade MATCHED → handleTradeMatched → fillCallback
func (e *Engine) handleFill(fill tracker.Fill) {
    // 1. 校验 fill 数据
    // 2. 更新 MATCHED 仓位
    // 3. 输出日志（包含仓位状态）
    // 4. 触发状态检查（可能进入 HEDGING 状态）
}
```

**日志格式**:
```
[engine] order fill received outcome=UP side=BUY price=0.30 size=5 is_maker=true up=5 down=0 net=5
```

## MATCHED vs MINED 仓位

| 仓位类型 | 更新时机 | 用途 |
|---------|---------|------|
| MATCHED | fillCallback 回调时 | 对冲计算 (hedge) |
| MINED | Trade MINED 事件 | 合并计算 (merge) |

- **对冲 (hedge)**: 基于 MATCHED 仓位，尽早对冲风险
- **合并 (merge)**: 基于 MINED 仓位，只有链上确认的 token 才能合并

## 相关代码

| 文件 | 说明 |
|------|------|
| `internal/tracker/tracker.go` | FillTracker，处理 WebSocket 消息 |
| `internal/tracker/watcher.go` | Watcher，管理 WebSocket 连接 |
| `internal/engine/engine_trade.go` | Engine 成交处理和仓位同步 |
| `internal/position/tracker.go` | 仓位追踪器 |