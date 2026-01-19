# Maker Ladder 策略 - 配置文件说明

## 1. 配置文件概览

策略使用两个 YAML 配置文件：

| 文件 | 用途 | 安全级别 |
|------|------|----------|
| `etc/account.yaml` | 账户、私钥、API凭证 | **高敏感** (不应提交到 Git) |
| `etc/strategy.yaml` | 策略参数 | 普通 |

---

## 2. account.yaml 完整示例

```yaml
# ===========================================
# 账户配置 (高敏感，请勿提交到版本控制)
# ===========================================

# 钱包私钥 (0x 开头的十六进制字符串)
private_key: "0x1234567890abcdef..."

# 签名类型
# - EOA: 标准以太坊钱包
# - PolyProxy: Polymarket Proxy 钱包 (Magic 账户)
# - PolyGnosisSafe: Gnosis Safe 钱包
signature_type: "PolyProxy"

# Builder 配置 (用于 Gasless 交易)
# 如果不使用 Gasless，可以省略此部分
builder:
  # builder.address == Proxy Wallet Address
  address: "0xProxyWalletAddress..."
  api_key: "builder-api-key"
  secret: "builder-secret"
  passphrase: "builder-passphrase"
```

### 2.1 字段说明

| 字段 | 类型 | 必填 | 说明 |
|------|------|------|------|
| `private_key` | string | 是 | 以太坊钱包私钥，用于签名交易 |
| `signature_type` | string | 是 | 钱包类型：`EOA` / `PolyProxy` / `PolyGnosisSafe` |
| `builder` | object | 否 | Gasless 交易配置，不使用可省略 |

### 2.2 签名类型选择

| 类型 | 说明 | 推荐场景 |
|------|------|----------|
| `EOA` | 标准以太坊外部账户 | 新用户、简单测试 |
| `PolyProxy` | Polymarket 代理钱包 | **推荐**，Magic 链接登录用户 |
| `PolyGnosisSafe` | Gnosis Safe 多签钱包 | 高安全需求、团队管理 |

---

## 3. strategy.yaml 完整示例

```yaml
# ===========================================
# 策略配置
# ===========================================

# -----------------------------------------
# 市场配置
# -----------------------------------------
market:
  # 市场 ID (从 Gamma API 获取)
  market_id: "0x1234..."

  # CLOB Token IDs (从市场数据的 clobTokenIds 字段获取)
  up_token_id: "12345678901234567890"
  down_token_id: "09876543210987654321"

  # 链上 Condition ID (用于 Merge 操作)
  condition_id: "0xabcdef..."

  # 是否为 NegRisk 市场
  neg_risk: false

# -----------------------------------------
# 开盘铺单配置 (Grid)
# -----------------------------------------
grid:
  # 阶梯挂单配置
  # 价格越低，数量越大 (金字塔型)
  ladder_levels:
    - price: 0.30
      size: 10
    - price: 0.25
      size: 20
    - price: 0.20
      size: 30
    - price: 0.15
      size: 50
    - price: 0.10
      size: 100

  # 开盘观察窗口时长
  # 超过此时间后停止铺单，仅维护已有订单
  open_window_duration: "5m"

  # 双边成本风控
  # 确保 Bid(Up) + Bid(Down) <= 1.0 - initial_spread
  # 防止双边挂单价格总和超过 1.0 导致亏损
  initial_spread: 0.05

# -----------------------------------------
# 对冲配置 (Hedge)
# -----------------------------------------
hedge:
  # 两腿合计最大目标成本
  # 低于此值才有利润空间
  max_total_cost: 0.95

  # 对冲单价格衰减算法
  # - linear: 线性衰减 (每次 +0.01)
  # - exponential: 指数衰减 (时间越紧迫涨幅越大)
  hedge_price_decay: "linear"

  # 对冲单未成交时的价格重算间隔
  hedge_retry_interval: "60s"

  # 单轮最大持仓限制
  # 防止单边敞口过大
  max_position_size: 1000

# -----------------------------------------
# 收盘处理配置 (EndGame)
# -----------------------------------------
endgame:
  # 收盘前进入强制结算/风控阶段的时间窗口
  close_window: "1m"

  # 恐慌卖出阈值
  # 当持仓方向的价格 <= 此值时，视为败局，直接市价止损
  panic_sell_threshold: 0.30

# -----------------------------------------
# 系统配置 (System)
# -----------------------------------------
system:
  # 市场数据轮询间隔 (WebSocket 推送优先)
  poll_interval: "100ms"

  # 是否启用 Gasless Merge
  # 开启后使用 Builder Relayer 代付 Gas
  gasless_merge: true

  # 日志级别: debug, info, warn, error
  log_level: "info"
```

### 3.1 Market 配置获取方法

```bash
# 1. 从 Gamma API 获取市场列表
curl "https://gamma-api.polymarket.com/markets?active=true&limit=10"

# 2. 找到目标市场，提取以下字段：
# - id -> market_id
# - clobTokenIds[0] -> up_token_id (通常 YES)
# - clobTokenIds[1] -> down_token_id (通常 NO)
# - conditionId -> condition_id
# - negRisk -> neg_risk
```

### 3.2 Grid 配置说明

#### 阶梯配置原则

```
价格      数量
$0.30     10   ← 最高价，最小量（容易成交）
$0.25     20
$0.20     30
$0.15     50
$0.10    100   ← 最低价，最大量（捕捉极端波动）
```

**设计思路**：
- 高价单量小：正常波动时成交，风险可控
- 低价单量大：极端行情时抄底，获利空间大

#### initial_spread 计算

```
假设 initial_spread = 0.05

则挂单约束为：
  Bid(Up) + Bid(Down) <= 0.95

示例：
  Up 侧挂 $0.30，则 Down 侧最高只能挂 $0.65
  这样即使双边都成交，总成本 = 0.30 + 0.65 = 0.95 < 1.0
  确保不会亏损
```

### 3.3 Hedge 配置说明

#### max_total_cost 详解

```
假设 max_total_cost = 0.95

场景：Up 侧在 $0.30 成交了 10 股

对冲计算：
  Down 侧挂单上限 = 0.95 - 0.30 = $0.65

对冲阶梯示例：
  $0.60 x 2 股
  $0.55 x 3 股
  $0.50 x 5 股

若全部成交，加权平均：
  (0.60*2 + 0.55*3 + 0.50*5) / 10 = $0.535
  总成本 = 0.30 + 0.535 = $0.835
  利润 = 1.0 - 0.835 = $0.165 (每股)
```

#### hedge_price_decay 算法

**Linear (线性)**：
```
初始价格: base_price
每次调整: +step (e.g., +$0.01)

时间 t0: $0.55
时间 t1: $0.56
时间 t2: $0.57
...
```

**Exponential (指数)**：
```
初始价格: base_price
调整公式: base_price * (1 + decay_rate)^n

剩余时间越少，涨幅越大
```

### 3.4 EndGame 配置说明

#### close_window 行为

```
假设市场 15:00 结束，close_window = 1m

14:59:00 - 进入 EndGame 阶段
  - 停止新的铺单
  - 检查净敞口
  - 执行平仓逻辑

15:00:00 - 市场关闭
```

#### panic_sell_threshold 触发条件

```
假设 panic_sell_threshold = 0.30

场景 A: 持有 Up 10 股，当前 Up 价格 $0.25
  判断: 0.25 < 0.30 → 触发恐慌卖出
  动作: 以市价卖出 Up 止损

场景 B: 持有 Up 10 股，当前 Up 价格 $0.60
  判断: 0.60 > 0.30 → 不触发
  动作: 继续等待对冲或持有到期
```

---

## 4. 配置验证规则

### 4.1 必填字段检查

```go
func (c *Config) Validate() error {
    // Account
    if c.Account.PrivateKey == "" {
        return errors.New("private_key is required")
    }
    if c.Account.SignatureType == "" {
        return errors.New("signature_type is required")
    }

    // Market
    if c.Strategy.Market.MarketID == "" {
        return errors.New("market_id is required")
    }
    if c.Strategy.Market.UpTokenID == "" {
        return errors.New("up_token_id is required")
    }
    if c.Strategy.Market.DownTokenID == "" {
        return errors.New("down_token_id is required")
    }

    // Grid
    if len(c.Strategy.Grid.LadderLevels) == 0 {
        return errors.New("ladder_levels is required")
    }

    return nil
}
```

### 4.2 数值范围检查

| 参数 | 有效范围 | 说明 |
|------|----------|------|
| `price` | (0, 1.0) | 预测市场价格范围 |
| `size` | > 0 | 正整数 |
| `initial_spread` | [0.01, 0.20] | 合理的安全边际 |
| `max_total_cost` | [0.90, 0.99] | 保证有利润空间 |
| `panic_sell_threshold` | (0, 0.50] | 低于 50% 视为败局 |

### 4.3 逻辑一致性检查

```go
// 确保阶梯价格递减
for i := 1; i < len(levels); i++ {
    if levels[i].Price >= levels[i-1].Price {
        return errors.New("ladder prices must be descending")
    }
}

// 确保阶梯数量递增（金字塔型）
for i := 1; i < len(levels); i++ {
    if levels[i].Size <= levels[i-1].Size {
        return errors.New("ladder sizes should be ascending")
    }
}

// 确保最高价 <= 1 - initial_spread / 2
// (双边挂单约束)
maxPrice := levels[0].Price
if maxPrice > 1.0 - cfg.Grid.InitialSpread/2 {
    return errors.New("max ladder price violates spread constraint")
}
```

---

## 5. 环境变量覆盖

支持通过环境变量覆盖敏感配置：

```bash
export POLYMARKET_PRIVATE_KEY="0x1234..."
export BUILDER_API_KEY="your-builder-api-key"
export BUILDER_SECRET="your-builder-secret"
export BUILDER_PASSPHRASE="your-builder-passphrase"
```

优先级：`环境变量 > account.yaml`

---

## 6. 配置热更新

策略运行时支持以下参数的热更新（无需重启）：

| 参数 | 支持热更新 | 说明 |
|------|-----------|------|
| `ladder_levels` | 是 | 新铺单使用新配置 |
| `max_total_cost` | 是 | 新对冲单使用新配置 |
| `log_level` | 是 | 立即生效 |
| `market_id` | **否** | 需要重启 |
| `private_key` | **否** | 需要重启 |

热更新触发方式：
```bash
# 发送 SIGHUP 信号
kill -HUP <pid>
```

---

## 7. 配置模板

### 7.1 最小化配置

```yaml
# account.yaml
private_key: "0x..."
signature_type: "PolyProxy"

# strategy.yaml
market:
  market_id: "0x..."
  up_token_id: "123..."
  down_token_id: "456..."
  condition_id: "0x..."

grid:
  ladder_levels:
    - price: 0.30
      size: 10
```

### 7.2 生产环境配置

```yaml
# account.yaml
private_key: "${POLYMARKET_PRIVATE_KEY}"
signature_type: "PolyProxy"
builder:
  address: "0x..."
  api_key: "${BUILDER_API_KEY}"
  secret: "${BUILDER_SECRET}"
  passphrase: "${BUILDER_PASSPHRASE}"

# strategy.yaml
market:
  market_id: "0x..."
  up_token_id: "123..."
  down_token_id: "456..."
  condition_id: "0x..."
  neg_risk: false

grid:
  ladder_levels:
    - price: 0.35
      size: 5
    - price: 0.30
      size: 10
    - price: 0.25
      size: 20
    - price: 0.20
      size: 30
    - price: 0.15
      size: 50
    - price: 0.10
      size: 100
  open_window_duration: "5m"
  initial_spread: 0.05

hedge:
  max_total_cost: 0.95
  hedge_price_decay: "linear"
  hedge_retry_interval: "30s"
  max_position_size: 500

endgame:
  close_window: "2m"
  panic_sell_threshold: 0.25

system:
  poll_interval: "50ms"
  gasless_merge: true
  log_level: "info"
```

---

## 8. 下一步

- [04_flow.md](./04_flow.md) - 执行流程详解
- [05_risk.md](./05_risk.md) - 风控机制
