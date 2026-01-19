# Polymarket Polygon 模块使用示例

本目录包含 Polygon 链上操作的完整示例代码，涵盖了 **Gasless** 模式下的 Split、Merge 和 Redeem 操作。

## 功能列表

1. **Split** (拆分): 将 USDC 拆分为 YES 和 NO 条件代币。
2. **Merge** (合并): 将 YES 和 NO 条件代币合并回 USDC。
3. **Redeem** (赎回): 市场决议后，将获胜的条件代币赎回为 USDC。
4. **Gasless**: 所有操作均通过 Relayer 执行，用户无需支付 MATIC Gas 费。

## 前置条件

1. **Builder API Key**: 在 [Polymarket 官网](https://polymarket.com/settings?tab=builder) 申请，用于 Relayer 鉴权。
2. **Proxy Wallet**: 确保你的账户已激活 Proxy Wallet（在官网进行过一次充值或交易）。
3. **配置文件**: 填写 `confidential/config.json`（参考 `config.example.json`）。

## 示例代码

### 1. 综合流程测试 (`main.go`)

这是一个端到端的完整测试脚本，演示了：
1. **查询余额**: 包括 USDC、POL 和条件代币。
2. **寻找市场**: 自动定位当前活跃的 15m 市场。
3. **执行交易**: 挂单买入 YES 和 NO 代币（Taker 单）。
4. **执行 Merge**: 将持有的 YES+NO 合并回 USDC（Gasless）。
5. **收益计算**: 估算节省的 Gas 费用。

**运行方式**:
```bash
go run examples/polygon/main.go
```

### 2. Redeem 专项测试 (`redeem_position/main.go`)

专门用于测试市场决议后的赎回功能。

**功能**:
- 验证配置有效性。
- 查询初始 YES/NO 余额。
- 执行 Gasless Redeem (自动赎回 YES+NO)。
- 查询最终余额验证结果。

**运行方式**:
1. 修改 `main.go` 中的 `MarketSlug` 为已决议的市场 Slug。
2. 运行:
```bash
go run examples/polygon/redeem_position/main.go
```

## 常见问题

- **401 Unauthorized**: 检查 `config.json` 中的 `builder` 字段是否正确填写。
- **Insufficient Balance**: 确保 Proxy Wallet 中有足够的 USDC（Split/Buy）或条件代币（Merge/Redeem）。
- **Invalid Market**: 确保 `MarketSlug` 正确且市场处于预期状态（如 Redeem 需要市场已决议）。
