# Polygon 链上操作 - MergePositionGaslessWithTokens 实盘测试

本示例演示如何使用 Polymarket SDK 执行完整的双边买入 + MergePositionGaslessWithTokens 操作。

## 功能说明

这个实盘测试程序会执行以下操作：

1. **加载配置** - 从 `confidential/config.json` 加载 EOA 私钥
2. **初始化 SDK** - 创建完整的 Polymarket SDK（Trading + Polygon）
3. **查询余额** - 检查 USDC 和 POL 余额
4. **选择市场** - 自动选择一个活跃的二元市场
5. **双边买入** - 同时买入 YES 和 NO tokens
6. **执行 Merge** - 使用 MergePositionGaslessWithTokens 将 YES + NO 合并回 USDC
7. **验证结果** - 检查余额变化和交易哈希
8. **清理订单** - 取消任何未成交的订单

## 前置要求

### 1. 配置文件

创建 `confidential/config.json` 文件（从项目根目录）：

```json
{
  "eoa": {
    "address": "0xYourAddress",
    "private_key": "your_private_key_without_0x_prefix"
  },
  "builder": {
    "address": "",
    "api_key": "",
    "secret": "",
    "passphrase": ""
  },
  "proxy_wallet": {
    "address": ""
  }
}
```

**重要**:
- 只需要填写 `eoa.private_key` 字段
- 私钥不要包含 `0x` 前缀
- `eoa.address` 可以留空，SDK 会自动从私钥派生

### 2. USDC 余额

确保钱包中有足够的 USDC：
- **最低要求**: 5 USDC
- **建议余额**: 10+ USDC（包含交易费用和滑点缓冲）

### 3. 无需 POL

使用 Gasless 模式，**不需要** POL 来支付 gas 费！

## 运行方式

```bash
# 进入示例目录
cd examples/polygon

# 运行实盘测试
go run .
```

## 预期输出

```
=== 加载配置 ===
=== 初始化 SDK ===
钱包地址: 0x1234...5678

=== 初始化 Trading 凭证 ===
✓ Trading API Key: 0xabcd...

=== 查询初始余额 ===
USDC 余额: 10.5
POL 余额: 0.000000 POL

=== 选择测试市场 ===
市场问题: Will Bitcoin reach $100,000 by end of 2024?
Condition ID: 0x1234567890abcdef...
流动性: 125000 USDC
24h 交易量: 45000.00 USDC

YES Token ID: 123456789
NO Token ID: 123456790

=== 查询初始 Token 余额 ===
YES Token 余额: 0
NO Token 余额: 0

=== 执行双边买入 ===
目标购买数量: 1 (YES + NO 各)
YES 当前买价: 0.52
NO 当前买价: 0.48

创建买入订单...
YES 买入订单: 1 @ 0.546
✓ YES 订单创建成功 (Order ID: ...)
NO 买入订单: 1 @ 0.504
✓ NO 订单创建成功 (Order ID: ...)

等待订单成交 (5 秒)...
YES 订单状态: MATCHED (成交: 1/1)
NO 订单状态: MATCHED (成交: 1/1)

=== 查询购买后的 Token 余额 ===
YES Token 余额: 1.0 (+1.0)
NO Token 余额: 1.0 (+1.0)

可以 Merge 的数量: 1.0

=== 执行 MergePositionGaslessWithTokens ===
Merge 数量: 1.0
Condition ID: 0x1234567890abcdef...

执行 Merge (Gasless 模式，无需支付 gas)...

✓ Merge 成功!
  交易哈希: 0xabcdef123456...
  Gas 使用: 150000 (由 Polymarket 支付)
  区块高度: 12345678
  执行时间: 3.50 秒
  Gas 节省: 0.019500 POL (~$0.0025 USD)

=== 验证 Merge 结果 ===
YES Token 余额: 0.0 (-1.0)
NO Token 余额: 0.0 (-1.0)

USDC 余额: 9.5 (-1.0)

=== 测试总结 ===
✓ 双边买入成功
✓ MergePositionGaslessWithTokens 执行成功
✓ Gasless 模式无需支付 gas 费
✓ 交易哈希: https://polygonscan.com/tx/0xabcdef123456...

=== 清理未成交订单 ===

测试完成!
```

## 关键特性

### Gasless 模式优势

- **无需 POL Token** - 不需要持有 POL 支付 gas 费
- **节省成本** - 每笔 Merge 节省约 $0.002-0.005 USD
- **自动执行** - SDK 默认启用 Gasless 模式
- **适合高频策略** - 100 笔/天可节省 $0.2-0.5 USD

### Merge 操作说明

MergePositionGaslessWithTokens 将等量的 YES 和 NO tokens 合并回 USDC：

```
输入: 1.0 YES + 1.0 NO
输出: 1.0 USDC
费用: $0 (Gasless)
```

## 套利策略应用

典型的套利流程：

1. **发现机会** - YES + NO 价格 < 1.0 USDC
2. **双边买入** - 同时买入 YES 和 NO
3. **执行 Merge** - 合并为 1.0 USDC
4. **获利** - 差价即为收益

### 示例

```
市场价格:
- YES: 0.48 USDC
- NO: 0.48 USDC
- 总成本: 0.96 USDC

执行 Merge:
- 获得: 1.00 USDC

净收益:
- 利润: 0.04 USDC
- 收益率: 4.17%
- Gas 费: $0 (Gasless)
```

## 代码说明

### 主要流程

```go
// 1. 加载配置
cfg, _ := config.LoadConfig()

// 2. 创建 SDK
sdk, _ := polymarket.NewSDK(nil, cfg.EOA.PrivateKey)

// 3. 选择市场
markets, _ := sdk.Markets.GetActiveMarkets(ctx, 50)
selectedMarket := markets[0] // 选择合适的市场

// 4. 双边买入
yesResp, _ := sdk.Trading.CreateOrder(ctx, yesOrder)
noResp, _ := sdk.Trading.CreateOrder(ctx, noOrder)

// 5. 执行 Merge
gaslessClient := sdk.Polygon.(*polygon.RelayerClient)
response, _ := gaslessClient.MergePositionGaslessWithTokens(conditionID, amount)
```

### 市场选择条件

程序会自动选择满足以下条件的市场：
- 市场类型：二元市场 (`binary`)
- 状态：接受订单 (`AcceptingOrders`)
- 流动性：24h 交易量 > 1000 USDC

### 买入策略

- 使用限价单（GTC）
- 价格：市场价 × 1.05（确保成交）
- 数量：1.0 份（YES + NO 各）
- 自动获取 tick size 和 fee rate

### Merge 条件

程序会检查：
- YES 和 NO 余额是否充足
- 取两者中的较小值作为 Merge 数量
- 最小数量：0.1 份（防止无意义交易）

## 注意事项

### 1. 市场选择

- 优先选择流动性充足的市场（> 10,000 USDC）
- 避免临近截止日期的市场
- 检查市场是否正常接受订单

### 2. 订单成交

- 程序会等待 5 秒让订单成交
- 如果流动性不足，订单可能部分成交
- 未成交订单会自动取消

### 3. 价格波动

- 市场价格可能快速变化
- 设置了 5% 的价格缓冲
- 实际成交价可能与预期不同

### 4. 余额要求

| 项目 | 要求 |
|------|------|
| USDC | 最低 5 USDC |
| POL | 不需要（Gasless） |
| YES/NO Tokens | 由程序自动买入 |

### 5. 费用估算

| 费用类型 | 金额 |
|---------|------|
| Trading Fee | 0-10 bps |
| Gas Fee | $0 (Gasless) |
| Slippage | ~0-5% |

## 故障排查

### "USDC 余额不足"

**原因**: 钱包 USDC 少于 5 USDC
**解决**: 向钱包充值 USDC

### "没有找到合适的二元市场"

**原因**: 当前没有满足条件的市场
**解决**:
- 稍后重试
- 降低流动性要求（修改代码中的 `Volume24hr > 1000`）

### "订单未成交"

**原因**: 流动性不足或价格波动
**解决**:
- 程序会自动取消未成交订单
- 可以调整价格缓冲（修改 1.05 系数）

### "Merge 失败"

**原因**: YES 或 NO 余额不足
**解决**:
- 检查订单是否成交
- 确认持仓余额
- 查看错误信息

## 安全提示

⚠️ **实盘交易注意事项**：

1. **私钥安全** - 不要将 config.json 提交到 Git
2. **小额测试** - 首次运行建议使用小额（1-2 USDC）
3. **网络确认** - 等待区块确认避免重复操作
4. **异常处理** - 程序会自动清理未成交订单
5. **市场风险** - 价格波动可能导致小额损失

## 相关文档

- [Trading 示例](../trading/README.md)
- [Market 查询示例](../markets/README.md)
- [SDK 完整文档](../../README.md)
- [Polygon 链上操作文档](../../polygon/README.md)

## 技术支持

如有问题，请查看：
- SDK 源码: `polygon/gasless.go`
- 测试用例: `polygon/gasless_test.go`
- 交易文档: [Polymarket API Docs](https://docs.polymarket.com)
