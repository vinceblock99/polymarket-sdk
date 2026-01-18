# Polymarket SDK 示例指南

本目录包含了一系列示例代码，涵盖了 SDK 的核心功能模块。建议按照以下顺序进行测试和学习。

## 目录结构

- `generate_credentials/`: API 凭证生成
- `check_balance/`: 余额查询
- `markets/`: 市场查询
- `trading/`: 交易操作 (Order)
- `polygon/`: 链上操作 (Split/Merge/Redeem)

## 推荐测试顺序

### 1. 凭证生成 (`generate_credentials`)
**功能**: 根据 EOA 私钥生成 Trading API Key (L2) 和相关凭证。
**目的**: 验证私钥配置，获取后续交易所需的 API Key。
**运行**: `go run examples/generate_credentials/main.go`

### 2. 余额检查 (`check_balance`)
**功能**: 查询并展示三种视角的余额：
- **CLOB**: 交易所可用余额（用于挂单）
- **EOA**: 钱包地址链上余额
- **Proxy Wallet**: 代理钱包链上余额（实际资产持有者）
**目的**: 理解 Polymarket 的账户结构和资金分布。
**运行**: `go run examples/check_balance/main.go`

### 3. 市场查询 (`markets`)
**功能**:
- `markets/`: 查询热门、活跃市场列表。
- `markets/market_rotator/`: 演示如何通过算法定位特定的周期性市场（如 15m 市场）。
**目的**: 学会获取 `ConditionID`、`TokenID` 和 `Slug` 等关键参数。
**运行**: `go run examples/markets/main.go`

### 4. 交易操作 (`trading`)
**功能**: 演示完整的下单撤单流程。
- 创建订单 (GTC/FOK/GTD)
- 查询订单状态
- 取消订单
**目的**: 掌握核心交易接口的使用。
**运行**: `go run examples/trading/main.go`

### 5. 链上操作 (`polygon`)
**功能**: 演示 Gasless 链上交互。
- `polygon/main.go`: 综合流程（买入 -> Merge -> 验证）。
- `polygon/redeem_position/`: 专项测试市场决议后的赎回 (Redeem)。
**目的**: 掌握 Split/Merge/Redeem 操作及 Relayer 配置。
**运行**: `go run examples/polygon/main.go`

## 配置说明

所有示例均依赖项目根目录下的 `confidential/config.json`。请确保在使用前已参考 `config.example.json` 正确配置：
- **EOA Private Key**: 用于 Trading 签名。
- **Builder API Key**: 用于 Polygon Gasless 操作。
- **Proxy Wallet Address**: 你的资产实际所在地址。
