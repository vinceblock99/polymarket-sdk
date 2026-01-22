# WebSocket 模块重构计划

## 背景

当前 `orderbook` 模块只支持 market channel（公开订单簿数据），需要重构为 `websocket` 模块，同时支持：

- **Market Channel**（公开）：订单簿、价格变动等，无需认证
- **User Channel**（私有）：订单和成交推送，需要 API key 认证

## 官方文档参考

- WebSocket 概览：https://docs.polymarket.com/developers/CLOB/websocket/wss-overview
- User Channel：https://docs.polymarket.com/developers/CLOB/websocket/user-channel
- Market Channel：https://docs.polymarket.com/developers/CLOB/websocket/market-channel

---

## 一、Market Channel（公开）

### 端点
```
wss://ws-subscriptions-clob.polymarket.com/ws/market
```

### 订阅格式
```json
{
  "assets_ids": ["token_id_1", "token_id_2"],
  "type": "market"
}
```

### 消息类型
| 消息类型 | event_type | 说明 |
|----------|------------|------|
| Book | `book` | 订单簿完整快照 |
| PriceChange | `price_change` | 价格档位增量更新 |
| TickSizeChange | `tick_size_change` | tick size 变更 |
| LastTradePrice | `last_trade_price` | 最后成交价 |

---

## 二、User Channel（私有，需认证）

### 端点
```
wss://ws-subscriptions-clob.polymarket.com/ws/user
```

### 订阅格式
```json
{
  "auth": {
    "apiKey": "xxx",
    "secret": "xxx",
    "passphrase": "xxx"
  },
  "markets": ["condition_id_1", "condition_id_2"],
  "type": "user"
}
```

### 消息类型

#### Order Message（订单事件）
```json
{
  "event_type": "order",
  "type": "PLACEMENT",  // PLACEMENT | UPDATE | CANCELLATION
  "id": "order_id",
  "market": "condition_id",
  "asset_id": "token_id",
  "outcome": "Yes",
  "price": "0.50",
  "size_matched": "0",
  "original_size": "100",
  "timestamp": "1234567890",
  "associate_trades": []
}
```

| type | 说明 |
|------|------|
| `PLACEMENT` | 订单创建 |
| `UPDATE` | 部分成交 |
| `CANCELLATION` | 订单取消 |

#### Trade Message（成交事件）
```json
{
  "event_type": "trade",
  "id": "trade_id",
  "status": "MATCHED",  // MATCHED | MINED | CONFIRMED | RETRYING | FAILED
  "taker_order_id": "xxx",
  "maker_orders": [{"order_id": "xxx", "matched_amount": "10"}],
  "market": "condition_id",
  "asset_id": "token_id",
  "outcome": "Yes",
  "price": "0.50",
  "size": "10",
  "side": "BUY",
  "timestamp": "1234567890"
}
```

| status | 说明 |
|--------|------|
| `MATCHED` | 初始匹配 |
| `MINED` | 链上确认中 |
| `CONFIRMED` | 最终确认 |
| `RETRYING` | 重试中 |
| `FAILED` | 失败 |

---

## 三、重构方案

### 3.1 目录结构变更

```
internal/orderbook/  →  internal/websocket/

websocket/
├── types.go              # 公共类型（ConnectionState, Side, Config 等）
├── ws_client.go          # WebSocket 客户端（支持 market/user 两种模式）
├── ws_pool.go            # 连接池
├── orderbook.go          # 订单簿数据结构（保持不变）
│
├── market_types.go       # Market Channel 消息类型（原 types.go 中的消息定义）
├── market_manager.go     # Market Channel 管理器（原 manager.go）
├── market_client.go      # Market Channel 客户端（原 client.go）
├── market_client_test.go # 测试（原 client_test.go）
│
├── user_types.go         # User Channel 消息类型（新增）
├── user_manager.go       # User Channel 管理器（新增）
├── user_client.go        # User Channel 客户端（新增）
│
└── refactor.md           # 本文档
```

### 3.2 文件变更清单

| 操作 | 原文件 | 新文件 | 说明 |
|------|--------|--------|------|
| 移动 | `orderbook/types.go` | `websocket/types.go` | 包名改为 websocket，添加 UserWSEndpoint |
| 移动 | `orderbook/ws_client.go` | `websocket/ws_client.go` | 添加 channelType 和 authPayload |
| 移动 | `orderbook/ws_pool.go` | `websocket/ws_pool.go` | 包名改为 websocket |
| 移动 | `orderbook/orderbook.go` | `websocket/orderbook.go` | 包名改为 websocket |
| 重命名 | `orderbook/manager.go` | `websocket/market_manager.go` | Manager → MarketManager |
| 重命名 | `orderbook/client.go` | `websocket/market_client.go` | Client → MarketClient |
| 重命名 | `orderbook/client_test.go` | `websocket/market_client_test.go` | 测试文件 |
| 新增 | - | `websocket/user_types.go` | User Channel 类型定义 |
| 新增 | - | `websocket/user_manager.go` | User Channel 管理器 |
| 新增 | - | `websocket/user_client.go` | User Channel 客户端 |

---

## 四、类型定义

### 4.1 扩展 Config（types.go）

```go
type Config struct {
    // Market Channel 端点（现有）
    WSEndpoint string

    // User Channel 端点（新增）
    UserWSEndpoint string

    // 其他配置保持不变
    MaxTokensPerConn     int
    ReconnectMinInterval int
    ReconnectMaxInterval int
    ReconnectMaxAttempts int
    PingInterval         int
    PongTimeout          int
    MessageBufferSize    int
    UpdateChannelSize    int
}

func DefaultConfig() *Config {
    return &Config{
        WSEndpoint:           "wss://ws-subscriptions-clob.polymarket.com/ws/market",
        UserWSEndpoint:       "wss://ws-subscriptions-clob.polymarket.com/ws/user",
        MaxTokensPerConn:     50,
        ReconnectMinInterval: 1000,
        ReconnectMaxInterval: 30000,
        ReconnectMaxAttempts: 0,
        PingInterval:         30,
        PongTimeout:          10,
        MessageBufferSize:    1000,
        UpdateChannelSize:    1000,
    }
}
```

### 4.2 User Channel 类型（user_types.go）

```go
package websocket

// ChannelType WebSocket 通道类型
type ChannelType string

const (
    ChannelTypeMarket ChannelType = "market"
    ChannelTypeUser   ChannelType = "user"
)

// UserEventType User Channel 事件类型
type UserEventType string

const (
    UserEventOrder UserEventType = "order"
    UserEventTrade UserEventType = "trade"
)

// OrderActionType 订单操作类型
type OrderActionType string

const (
    OrderActionPlacement    OrderActionType = "PLACEMENT"
    OrderActionUpdate       OrderActionType = "UPDATE"
    OrderActionCancellation OrderActionType = "CANCELLATION"
)

// TradeStatus 成交状态
type TradeStatus string

const (
    TradeStatusMatched   TradeStatus = "MATCHED"
    TradeStatusMined     TradeStatus = "MINED"
    TradeStatusConfirmed TradeStatus = "CONFIRMED"
    TradeStatusRetrying  TradeStatus = "RETRYING"
    TradeStatusFailed    TradeStatus = "FAILED"
)

// UserSubscribeRequest User Channel 订阅请求
type UserSubscribeRequest struct {
    Auth    *WSAuthPayload `json:"auth"`
    Markets []string       `json:"markets"`
    Type    string         `json:"type"`
}

// WSAuthPayload WebSocket 认证载荷
type WSAuthPayload struct {
    APIKey     string `json:"apiKey"`
    Secret     string `json:"secret"`
    Passphrase string `json:"passphrase"`
}

// OrderMessage 订单消息（User Channel）
type OrderMessage struct {
    EventType       UserEventType   `json:"event_type"`
    Type            OrderActionType `json:"type"`
    ID              string          `json:"id"`
    Market          string          `json:"market"`
    AssetID         string          `json:"asset_id"`
    Outcome         string          `json:"outcome"`
    Price           string          `json:"price"`
    SizeMatched     string          `json:"size_matched"`
    OriginalSize    string          `json:"original_size"`
    Timestamp       string          `json:"timestamp"`
    AssociateTrades []string        `json:"associate_trades,omitempty"`
}

// TradeMessage 成交消息（User Channel）
type TradeMessage struct {
    EventType    UserEventType    `json:"event_type"`
    ID           string           `json:"id"`
    Status       TradeStatus      `json:"status"`
    TakerOrderID string           `json:"taker_order_id"`
    MakerOrders  []MakerOrderInfo `json:"maker_orders"`
    Market       string           `json:"market"`
    AssetID      string           `json:"asset_id"`
    Outcome      string           `json:"outcome"`
    Price        string           `json:"price"`
    Size         string           `json:"size"`
    Side         Side             `json:"side"`
    Timestamp    string           `json:"timestamp"`
}

// MakerOrderInfo Maker 订单信息
type MakerOrderInfo struct {
    OrderID       string `json:"order_id"`
    MatchedAmount string `json:"matched_amount"`
}

// UserChannelUpdate User Channel 更新事件
type UserChannelUpdate struct {
    EventType UserEventType
    Order     *OrderMessage
    Trade     *TradeMessage
    Timestamp int64
}
```

---

## 五、接口设计

### 5.1 UserClient 接口

```go
// UserClientAPI User Channel 客户端接口
type UserClientAPI interface {
    // 生命周期
    Subscribe(markets []string) error
    Close()

    // 状态
    GetConnectionStatus() ConnectionState

    // 事件通道
    OrderUpdates() <-chan *OrderMessage
    TradeUpdates() <-chan *TradeMessage

    // 回调注册（可选）
    OnOrder(callback func(*OrderMessage))
    OnTrade(callback func(*TradeMessage))
}
```

### 5.2 使用示例

```go
// 创建凭证（从 Trading Client 获取）
creds, _ := tradingClient.CreateOrDeriveAPICredentials(ctx)

// 创建 User Channel 客户端
config := websocket.DefaultConfig()
userClient, _ := websocket.NewUserClient(config, creds)

// 订阅市场
userClient.Subscribe([]string{"condition_id_1", "condition_id_2"})

// 监听事件
go func() {
    for {
        select {
        case order := <-userClient.OrderUpdates():
            log.Printf("Order: type=%s id=%s", order.Type, order.ID)
        case trade := <-userClient.TradeUpdates():
            log.Printf("Trade: status=%s id=%s", trade.Status, trade.ID)
        }
    }
}()
```

---

## 六、测试验证

### 6.1 下单撤单测试

```
1. 启动 User Channel WebSocket
2. 订阅目标市场（condition_id）
3. 下低价 Maker 单（price=0.01, PostOnly=true）
   → 期望收到 OrderMessage{type: "PLACEMENT"}
4. 撤单
   → 期望收到 OrderMessage{type: "CANCELLATION"}
```

### 6.2 成交测试

```
1. 启动 User Channel WebSocket
2. 订阅目标市场
3. 下可成交订单（匹配当前最优对手价）
   → 期望收到 OrderMessage{type: "PLACEMENT"}
   → 期望收到 TradeMessage{status: "MATCHED"}
   → 等待链上确认 TradeMessage{status: "MINED"}
   → 最终确认 TradeMessage{status: "CONFIRMED"}
4. 校验成交详情：price/side/size 与下单一致
```

---

## 七、实施步骤

1. **Phase 1**: 移动文件并更新包名
2. **Phase 2**: 添加 User Channel 类型定义
3. **Phase 3**: 扩展 WSClient 支持认证
4. **Phase 4**: 实现 UserManager 和 UserClient
5. **Phase 5**: 更新 sdk.go 和示例代码引用
6. **Phase 6**: 创建 ws_trading 测试示例
7. **Phase 7**: 实盘验证
