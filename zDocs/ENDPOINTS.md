# Polymarket API Endpoints

Official Documentation: [https://docs.polymarket.com/quickstart/reference/endpoints](https://docs.polymarket.com/quickstart/reference/endpoints)

Official Python Client: [https://github.com/Polymarket/py-clob-client](https://github.com/Polymarket/py-clob-client)

---

## 1. API 基础信息

### Base URLs

| API | Base URL | Description |
|-----|----------|-------------|
| **CLOB API** | `https://clob.polymarket.com` | 订单簿和交易核心功能 |
| **Gamma API** | `https://gamma-api.polymarket.com` | 市场发现和元数据 |
| **Data API** | `https://data-api.polymarket.com` | 用户持仓、活动和历史数据 |

### 认证级别

Polymarket CLOB API 使用两级认证系统：

#### Level 1 认证 (L1 - EIP-712 签名)
用于 API 密钥的创建和衍生。

**请求头：**
```
POLY_ADDRESS: 钱包地址 (小写)
POLY_SIGNATURE: EIP-712 签名 (十六进制)
POLY_TIMESTAMP: Unix 时间戳 (秒)
POLY_NONCE: Nonce 值 (整数)
```

**签名消息：**
```javascript
{
  domain: {
    name: "ClobAuthDomain",
    version: "1",
    chainId: 137
  },
  types: {
    ClobAuth: [
      { name: "address", type: "address" },
      { name: "timestamp", type: "string" },
      { name: "nonce", type: "uint256" },
      { name: "message", type: "string" }
    ]
  },
  message: {
    address: "<wallet-address>",
    timestamp: "<timestamp>",
    nonce: <nonce>,
    message: "This message attests that I control the given wallet"
  }
}
```

#### Level 2 认证 (L2 - HMAC 签名)
用于交易、订单管理等操作。

**请求头：**
```
POLY_ADDRESS: 钱包地址 (小写)
POLY_API_KEY: API Key (UUID)
POLY_PASSPHRASE: API Passphrase
POLY_TIMESTAMP: Unix 时间戳 (毫秒)
POLY_SIGNATURE: HMAC-SHA256 签名 (URL-safe Base64)
```

**签名计算：**
```python
# Message 构造顺序：timestamp + method + path + body
message = str(timestamp) + str(method) + str(requestPath) + str(body)

# Secret 使用 URL-safe Base64 解码
secret_bytes = base64.urlsafe_b64decode(api_secret)

# 计算 HMAC-SHA256
hmac_sig = hmac.new(secret_bytes, message.encode('utf-8'), hashlib.sha256)

# 返回 URL-safe Base64 编码的签名
signature = base64.urlsafe_b64encode(hmac_sig.digest()).decode('utf-8')
```

---

## 2. CLOB API 端点详情

### 2.1 认证管理 (Authentication)

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/time` | GET | None | 获取服务器时间 |
| `/auth/api-key` | POST | L1 | 创建新的 API Key |
| `/auth/api-key` | DELETE | L1 | 删除 API Key |
| `/auth/api-keys` | GET | L1 | 获取所有 API Keys |
| `/auth/derive-api-key` | GET | L1 | 衍生确定性 API Key (推荐) |
| `/auth/ban-status/closed-only` | GET | L2 | 检查账户禁令状态 |

#### 只读 API Key (Read-Only Keys)

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/auth/readonly-api-key` | POST | L2 | 创建只读 API Key |
| `/auth/readonly-api-key` | DELETE | L2 | 删除只读 API Key |
| `/auth/readonly-api-keys` | GET | L2 | 获取所有只读 API Keys |
| `/auth/validate-readonly-api-key` | GET | L2 | 验证只读 API Key |

**说明：**
- **创建 API Key**: 每次生成不同的随机 Key
- **衍生 API Key**: 基于钱包私钥和 nonce 确定性生成，相同输入总是生成相同 Key（推荐使用）

---

### 2.2 订单管理 (Orders)

#### 查询订单

| Endpoint | Method | Auth | Description | Query Params |
|----------|--------|------|-------------|--------------|
| `/data/order/{id}` | GET | L2 | 获取单个订单详情 | - |
| `/data/orders` | GET | L2 | 查询订单列表 | `market`, `asset_id`, `side`, `status`, `next_cursor` |

**`/data/orders` 响应格式 (分页)：**
```json
{
  "data": [
    {
      "id": "order-id",
      "market": "market-id",
      "asset_id": "token-id",
      "side": "BUY",
      "price": "0.55",
      "original_size": "100",
      "size_matched": "50",
      "status": "LIVE"
    }
  ],
  "next_cursor": "base64-cursor-string"
}
```

**游标说明：**
- 初始游标: `"MA=="` (base64 编码的 "0")
- 结束游标: `"END"`

#### 创建订单

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/order` | POST | L2 | 创建单个订单 |
| `/orders` | POST | L2 | 批量创建订单 (最多 15 个) |

**请求体示例 (单个订单)：**
```json
{
  "order": {
    "salt": "12345...",
    "maker": "0x...",
    "signer": "0x...",
    "taker": "0x0000...",
    "tokenId": "12345...",
    "makerAmount": "550000",
    "takerAmount": "1000000",
    "expiration": "0",
    "nonce": "0",
    "feeRateBps": "0",
    "side": "BUY",
    "signatureType": 0,
    "signature": "0x..."
  },
  "owner": "0x...",
  "orderType": "GTC"
}
```

**订单类型：**
- `GTC` (Good Till Cancelled): 持续有效直到成交或取消
- `GTD` (Good Till Date): 有效至指定时间
- `FOK` (Fill Or Kill): 必须完全成交否则取消
- `FAK` (Fill And Kill): 立即成交可成交部分，余额取消

#### 取消订单

| Endpoint | Method | Auth | Description | Body |
|----------|--------|------|-------------|------|
| `/order/{id}` | DELETE | L2 | 取消单个订单 | - |
| `/orders` | DELETE | L2 | 批量取消订单 | `{"orderIDs": ["id1", "id2"]}` |
| `/orders` | DELETE | L2 | 按市场取消 | `{"market": "market-id"}` |
| `/orders` | DELETE | L2 | 按资产取消 | `{"asset_id": "token-id"}` |
| `/cancel-all` | DELETE | L2 | 取消所有订单 | - |
| `/cancel-market-orders` | DELETE | L2 | 取消特定市场订单 | `{"market": "market-id"}` |

**响应示例：**
```json
{
  "canceled": ["order-id-1", "order-id-2"],
  "not_canceled": ["order-id-3"]
}
```

---

### 2.3 市场数据 (Market Data)

#### 价格查询 (无需认证)

| Endpoint | Method | Auth | Description | Query Params |
|----------|--------|------|-------------|--------------|
| `/price` | GET | None | 获取单个 token 价格 | `token_id`, `side` (BUY/SELL) |
| `/prices` | POST | None | 批量获取价格 | Body: `[{"token_id": "...", "side": "BUY"}]` |
| `/midpoint` | GET | None | 获取中间价 | `token_id` |
| `/midpoints` | POST | None | 批量获取中间价 | Body: `[{"token_id": "..."}]` |
| `/spread` | GET | None | 获取价差 | `token_id` |
| `/spreads` | POST | None | 批量获取价差 | Body: `[{"token_id": "..."}]` |
| `/last-trade-price` | GET | None | 获取最后成交价 | `token_id` |
| `/last-trades-prices` | POST | None | 批量获取最后成交价 | Body: `[{"token_id": "..."}]` |

**说明：**
- `side` 参数：`BUY` 返回最佳买价，`SELL` 返回最佳卖价
- 价格以 USDC 计价，精度 6 位小数

#### 订单簿 (无需认证)

| Endpoint | Method | Auth | Description | Query Params |
|----------|--------|------|-------------|--------------|
| `/book` | GET | None | 获取单个订单簿 | `token_id` |
| `/books` | POST | None | 批量获取订单簿 | Body: `[{"token_id": "..."}]` |

**订单簿响应示例：**
```json
{
  "market": "market-id",
  "asset_id": "token-id",
  "bids": [
    {"price": "0.55", "size": "100"},
    {"price": "0.54", "size": "200"}
  ],
  "asks": [
    {"price": "0.56", "size": "150"},
    {"price": "0.57", "size": "250"}
  ],
  "timestamp": 1234567890
}
```

---

### 2.4 交易记录 (Trades)

| Endpoint | Method | Auth | Description | Query Params |
|----------|--------|------|-------------|--------------|
| `/data/trades` | GET | L2 | 获取交易历史 | `market`, `asset_id`, `maker`, `before`, `after`, `limit` |
| `/builder/trades` | GET | L2 | 获取 Builder 交易 | - |

**分页参数：**
- `before`: 查询此时间之前的交易 (ISO 8601)
- `after`: 查询此时间之后的交易 (ISO 8601)
- `limit`: 返回数量限制 (默认 100，最大 1000)

---

### 2.5 账户与余额 (Account)

| Endpoint | Method | Auth | Description | Query Params |
|----------|--------|------|-------------|--------------|
| `/balance-allowance` | GET | L2 | 查询余额和授权 | `asset_type` (COLLATERAL/CONDITIONAL), `token_id` |
| `/balance-allowance/update` | POST | L2 | 更新余额授权 | Body: `{"allowance": "1000000"}` |

**资产类型：**
- `COLLATERAL`: 抵押品 (USDC)
- `CONDITIONAL`: 条件代币 (预测市场 token)

**响应示例：**
```json
{
  "balance": "1000.500000",
  "allowance": "999999999.999999"
}
```

---

### 2.6 市场信息 (Markets)

| Endpoint | Method | Auth | Description | Query Params |
|----------|--------|------|-------------|--------------|
| `/markets` | GET | None | 获取市场列表 | - |
| `/markets/{id}` | GET | None | 获取市场详情 | - |
| `/simplified-markets` | GET | None | 获取简化市场列表 | - |
| `/sampling-markets` | GET | None | 获取采样市场 | - |
| `/sampling-simplified-markets` | GET | None | 获取简化采样市场 | - |

---

### 2.7 高级功能 (Advanced)

#### 通知管理

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/notifications` | GET | L2 | 获取通知 |
| `/notifications` | DELETE | L2 | 删除通知 |

#### 订单评分与风险

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/order-scoring` | GET | L2 | 检查单个订单评分 |
| `/orders-scoring` | POST | L2 | 批量检查订单评分 |
| `/neg-risk` | GET | None | 检查市场是否为 NegRisk |
| `/tick-size` | GET | None | 获取价格最小变动单位 |
| `/fee-rate` | GET | L2 | 获取费率 |

#### 实时活动

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/live-activity/events/{id}` | GET | None | 获取市场实时交易事件 |
| `/v1/heartbeats` | POST | L2 | 发送心跳 (保持连接活跃) |

---

### 2.8 RFQ (Request for Quote)

RFQ 是一种场外交易机制，允许大宗交易。

#### 请求管理

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/rfq/request` | POST | L2 | 创建 RFQ 请求 |
| `/rfq/request` | DELETE | L2 | 取消 RFQ 请求 |
| `/rfq/data/requests` | GET | L2 | 获取 RFQ 请求列表 |
| `/rfq/request/accept` | POST | L2 | 接受 RFQ 请求 |

#### 报价管理

| Endpoint | Method | Auth | Description |
|----------|--------|------|-------------|
| `/rfq/quote` | POST | L2 | 创建报价 |
| `/rfq/quote` | DELETE | L2 | 取消报价 |
| `/rfq/data/requester/quotes` | GET | L2 | 获取请求者的报价 |
| `/rfq/data/quoter/quotes` | GET | L2 | 获取报价者的报价 |
| `/rfq/data/best-quote` | GET | L2 | 获取最佳报价 |
| `/rfq/quote/approve` | POST | L2 | 批准报价 |
| `/rfq/config` | GET | L2 | 获取 RFQ 配置 |

---

## 3. Gamma API (市场数据)

**Base URL**: `https://gamma-api.polymarket.com`

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/events` | GET | 获取事件列表 |
| `/events/{id}` | GET | 获取事件详情 |
| `/markets` | GET | 获取市场列表 |
| `/markets/{condition_id}` | GET | 获取市场详情 |

---

## 4. Data API (历史数据)

**Base URL**: `https://data-api.polymarket.com`

| Endpoint | Method | Description |
|----------|--------|-------------|
| `/positions` | GET | 获取用户持仓 |
| `/activity` | GET | 获取用户活动 |
| `/trades` | GET | 获取交易历史 |

**Rate Limit**: 200 requests / 10 seconds

---

## 5. WebSocket APIs

### 5.1 CLOB WebSocket

**URL**: `wss://ws-subscriptions-clob.polymarket.com/ws/`

#### 频道 (Channels)

**1. Market 频道 (公开)**
```json
{
  "auth": {},
  "markets": ["token-id-1", "token-id-2"],
  "assets_ids": ["token-id-1"],
  "type": "market"
}
```

**更新消息类型：**
- `price_change`: 价格变化
- `book`: 订单簿更新
- `last_trade_price`: 最新成交价

**2. User 频道 (需认证)**
```json
{
  "auth": {
    "apiKey": "...",
    "secret": "...",
    "passphrase": "..."
  },
  "markets": [],
  "assets_ids": [],
  "type": "user"
}
```

**更新消息类型：**
- `order_status`: 订单状态更新
- `trade`: 成交通知

### 5.2 RTDS (实时数据流)

**URL**: `wss://ws-live-data.polymarket.com`

**频道：**
- 加密货币价格推送
- 评论流

---

## 6. Rate Limits

| API | Rate Limit | 说明 |
|-----|-----------|------|
| **CLOB API** | 9,000 requests / 10 seconds | 交易和订单管理 |
| **Gamma API** | 4,000 requests / 10 seconds | 市场数据 |
| **Data API** | 200 requests / 10 seconds | 历史数据 (`/trades` 端点) |

**超出限制响应：**
```json
{
  "error": "rate limit exceeded",
  "retry_after": 10
}
```

---

## 7. 错误响应

### HTTP 状态码

| Status Code | Description |
|------------|-------------|
| 200 | 成功 |
| 400 | 请求参数错误 |
| 401 | 未授权 / API Key 无效 |
| 403 | 禁止访问 |
| 404 | 资源不存在 |
| 405 | 方法不允许 |
| 429 | 速率限制 |
| 500 | 服务器内部错误 |

### 错误响应格式

```json
{
  "error": "error message",
  "code": "ERROR_CODE",
  "details": {
    "field": "additional information"
  }
}
```

---

## 8. 数据格式

### 价格精度
- USDC 使用 **6 位小数**
- 条件代币使用 **6 位小数**
- 价格范围: `0.0001` ~ `0.9999`

### 时间戳格式
- **L1 认证**: Unix 时间戳（秒）
- **L2 认证**: Unix 时间戳（毫秒）
- **API 响应**: ISO 8601 格式 (`2024-01-15T10:30:00Z`)

### Token ID
- 256 位整数的十进制字符串表示
- 示例: `"77225987518111743875229182046770088982626729448073935338939852907198652746165"`

---

## 9. 最佳实践

### 1. API Key 管理
- ✅ 推荐使用 **衍生 API Key** (`/auth/derive-api-key`)，确定性生成
- ✅ 安全存储 Secret 和 Passphrase
- ✅ 定期轮换只读 API Keys
- ❌ 不要在客户端暴露 Secret

### 2. 认证签名
- ✅ Secret 使用 **URL-safe Base64** 编码/解码
- ✅ 签名使用 **URL-safe Base64** 编码
- ✅ Message 构造顺序: `timestamp + method + path + body`
- ✅ Timestamp 使用毫秒级精度

### 3. 订单管理
- ✅ 使用分页查询大量订单
- ✅ 批量操作使用批量端点（最多 15 个）
- ✅ 使用 WebSocket 监听订单状态更新
- ✅ 捕获并处理部分成功场景

### 4. 错误处理
- ✅ 实现指数退避重试
- ✅ 处理速率限制（429）响应
- ✅ 验证请求参数避免 400 错误
- ✅ 检查订单响应的 `success` 字段

### 5. 性能优化
- ✅ 使用批量端点减少请求数
- ✅ 缓存市场元数据
- ✅ WebSocket 优于轮询
- ✅ 并行请求独立资源

---

## 10. 参考链接

- 📚 [官方文档](https://docs.polymarket.com)
- 🐍 [Python 客户端](https://github.com/Polymarket/py-clob-client)
- 📘 [TypeScript 客户端](https://github.com/Polymarket/clob-client)
- 🔐 [EIP-712 规范](https://eips.ethereum.org/EIPS/eip-712)
- 🔑 [HMAC-SHA256 规范](https://tools.ietf.org/html/rfc2104)

---

**文档版本**: v1.1
**最后更新**: 2026-01-15
**基于**: Polymarket py-clob-client (官方 Python 客户端)
