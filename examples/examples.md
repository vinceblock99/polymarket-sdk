# Polymarket SDK 示例代码

本目录包含各种使用场景的示例代码。

## 📁 示例列表

### 🌐 公开 API（无需认证）

#### 1. `markets/` - 市场数据 API（推荐新手）
获取市场数据和订单簿信息，**无需任何认证**。

```bash
go run examples/markets/main.go
```

**功能**:
- ✅ 获取活跃市场列表
- ✅ Token IDs 详解和使用
- ✅ 订阅实时订单簿（WebSocket）
- ✅ 获取精选市场
- ✅ 搜索市场（关键词）
- ✅ 获取单个市场详情
- ✅ 获取 NegRisk 市场

**优点**: 无需任何配置或账户，推荐首先运行

**详见**: [markets/markets.md](markets/markets.md)

---

### 💰 余额查询

#### 2. `check_balance/` - USDC 余额对比
查询并对比三种不同的 USDC 余额。

```bash
go run examples/check_balance/main.go
```

**功能**:
- ✅ CLOB 交易系统余额（用于订单交易）
- ✅ EOA 链上余额（Magic.link 钱包）
- ✅ Proxy Wallet 链上余额（智能合约钱包）

**输出示例**:
```
📊 CLOB 交易系统余额:
   ✓ USDC: 100.5

⛓️  链上余额:
   EOA:   0.000000 USDC
   Proxy: 199.882760 USDC
   总计:  199.882760 USDC
```

**详见**: [check_balance/balance.md](check_balance/balance.md)

---

### 📈 交易示例

#### 3. `trading/` - 完整交易测试
完整的 CLOB 交易流程示例。

```bash
go run examples/trading/main.go
```

**功能**:
- ✅ 自动生成/衍生 Trading API 凭证
- ✅ 查询 USDC 余额和授权
- ✅ 获取市场并提取 Token IDs
- ✅ 获取当前价格（订单簿）
- ✅ 创建订单（限价单）
- ✅ 查询活跃订单
- ✅ 取消订单

**注意**: 需要账户已在 Polymarket 注册

---

### 🔧 工具示例

#### 4. `generate_credentials/` - Trading API 凭证测试
测试 Trading API 凭证生成（不会保存到配置文件）。

```bash
go run examples/generate_credentials/main.go
```

**功能**:
- ✅ 测试 Derive API Key（已注册账户）
- ✅ 测试 Create API Key（新账户）
- ✅ 显示生成的凭证信息
- ❌ 不会保存到配置文件（SDK 自动管理）

**重要说明**:
- 测试的是 **Trading API Key** (L2 凭证)
- 由 L1 私钥自动衍生，SDK 自动管理
- **不需要保存到配置文件**
- **Builder API Key** 无法通过代码生成，需从网站获取

**详见**: [generate_credentials/credential.md](generate_credentials/credential.md)

---

### ⛓️ 链上操作

#### 5. `polygon/` - Polygon 链上操作
演示 Split、Merge、Redeem 等链上操作。

```bash
go run examples/polygon/main.go
```

**功能**:
- ✅ 查询余额（EOA 和 Proxy Wallet）
- ✅ Split Position（USDC → YES + NO tokens）
- ✅ Merge Position（YES + NO → USDC）
- ✅ Redeem Position（赎回获胜代币）

**注意**: 
- 需要 L1 私钥
- 默认启用 Gasless 模式（无需 POL）
- 需要 Builder API Key（从网站获取）

---

## 🎯 使用建议

### 新手入门顺序

1. **第一步**: 运行 `markets` 测试公开 API（无需配置）
   ```bash
   go run examples/markets/main.go
   ```

2. **第二步**: 运行 `check_balance` 查看余额
   ```bash
   go run examples/check_balance/main.go
   ```

3. **第三步**: 运行 `generate_credentials` 测试凭证生成
   ```bash
   go run examples/generate_credentials/main.go
   ```

4. **第四步**: 运行 `trading` 进行交易测试
   ```bash
   go run examples/trading/main.go
   ```

5. **第五步**: 运行 `polygon` 测试链上操作
   ```bash
   go run examples/polygon/main.go
   ```

---

## 📊 示例对照表

| 示例 | 用途 | 需要配置 | 需要注册 | 运行时间 |
|-----|------|---------|---------|---------|
| `markets` | 市场数据+订单簿 | ❌ | ❌ | ~5秒 |
| `check_balance` | 查询余额 | ✅ | ❌ | ~5秒 |
| `generate_credentials` | Trading 凭证测试 | ✅ | ✅ | ~10秒 |
| `trading` | 完整交易 | ✅ | ✅ | ~30秒 |
| `polygon` | 链上操作 | ✅ | ✅ | ~60秒 |

---

## 常见问题

### Q: 运行示例出现 "Could not create api key" 错误？

**A**: 账户未注册。解决方案：
1. 访问 https://polymarket.com
2. 连接您的钱包
3. 完成账户注册
4. 再次运行示例

### Q: 看到 "invalid private key" 错误？

**A**: 私钥格式错误。解决方案：
1. 确保私钥不含 `0x` 前缀
2. 检查配置文件格式
3. 查看相关文档

### Q: 三种余额有什么区别？

**A**:
- **CLOB 余额**: Polymarket 交易所系统（用于订单交易）
- **EOA 余额**: 您的钱包链上余额（用于充值、转账）
- **Proxy 余额**: 智能合约钱包余额（Gasless 操作结果）

详见: [check_balance/balance.md](check_balance/balance.md)

### Q: Trading API Key 和 Builder API Key 有什么区别？

**A**:

| 特性 | Trading API Key | Builder API Key |
|------|----------------|-----------------|
| **用途** | CLOB 交易 | Gasless 链上操作 |
| **生成方式** | L1 私钥自动衍生 | 网站手动获取 |
| **SDK 管理** | ✅ 自动处理 | ❌ 需手动配置 |
| **保存配置** | ❌ 不需要 | ✅ 需要 |

---

## 🔗 相关文档

- [API Endpoints 参考](../zDocs/ENDPOINTS.md)
- [认证体系详解](../zDocs/AUTH_AND_METHODS.md)
- [Gasless 交易指南](../zDocs/GASLESS_TRANSACTIONS.md)
- [主 README](../README.md)

---

## 💡 提示

- 所有示例都需要从项目根目录运行
- `markets` 示例无需任何配置，推荐首先运行
- 确保 `confidential/config.json` 配置正确（需要认证的示例）
- Trading API Key 由 SDK 自动管理，无需手动配置
- Builder API Key 需从网站获取：https://polymarket.com/settings?tab=builder
