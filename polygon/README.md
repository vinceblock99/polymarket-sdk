# Polymarket Polygon 模块

Polygon 模块提供直接与 Polygon 链上 CTF Exchange 智能合约交互的功能，支持条件代币的 Split、Merge 和 Redeem 操作。

## 功能特性

### 核心功能

1. **Split Position** (分割头寸)
   - USDC → YES + NO 条件代币
   - 用于做市、套利策略
   - 1:1 分割比例

2. **Merge Position** (合并头寸)
   - YES + NO → USDC
   - 提前退出市场
   - 无需等待结算

3. **Redeem Position** (赎回头寸)
   - 获胜代币 → USDC
   - 市场结算后执行
   - 收取 0.8% 手续费

4. **余额查询**
   - POL (Polygon 原生代币)
   - USDC (ERC-20)
   - 条件代币 (ERC-1155)

### Gasless 模式 ⭐

- **无需 POL**: 只需要 USDC 即可操作
- **零 Gas 费**: Polymarket Builder 代付 gas
- **节省成本**: 每笔交易节省 $0.01 - $0.05
- **高频友好**: 适合做市和套利策略

## 快速开始

### 安装

```go
go get github.com/polymarket/go-sdk
```

### 基本使用

```go
package main

import (
    "context"
    "log"
    "math/big"

    "github.com/polymarket/go-sdk"
    "github.com/ethereum/go-ethereum/common"
)

func main() {
    privateKey := "your-private-key"

    // 创建 SDK (默认启用 Gasless)
    sdk, err := polymarket.NewSDK(nil, privateKey)
    if err != nil {
        log.Fatal(err)
    }
    defer sdk.Close()

    ctx := context.Background()

    // 查询 USDC 余额
    address := common.HexToAddress(sdk.GetAddress())
    balance, _ := sdk.Polygon.GetUSDCBalance(address)
    log.Printf("USDC 余额: %s", formatUSDC(balance))

    // Split: 1 USDC → 1 YES + 1 NO
    conditionID := common.HexToHash("0x...")
    amount := big.NewInt(1000000) // 1.0 USDC (6 decimals)

    receipt, err := sdk.Polygon.SplitPosition(conditionID, amount)
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("Split 成功: %s", receipt.TxHash.Hex())
}
```

## API 参考

### Client Interface

```go
type Client interface {
    // Split/Merge/Redeem
    SplitPosition(conditionID common.Hash, amount *big.Int) (*types.Receipt, error)
    MergePosition(conditionID common.Hash, amount *big.Int) (*types.Receipt, error)
    RedeemPosition(conditionID common.Hash, indexSets []*big.Int) (*types.Receipt, error)

    // Gasless 模式
    SplitPositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error)
    MergePositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error)

    // 余额查询
    GetPOLBalance() (*big.Int, error)
    GetUSDCBalance(address common.Address) (*big.Int, error)
    GetTokenBalance(tokenID *big.Int, address common.Address) (*big.Int, error)

    // Approval
    ApproveUSDC(spender common.Address, amount *big.Int) (*types.Receipt, error)
    GetUSDCAllowance(owner, spender common.Address) (*big.Int, error)
}
```

### 创建客户端

#### 方式 1: 使用 SDK (推荐)

```go
// 默认启用 Gasless
sdk, _ := polymarket.NewSDK(nil, privateKey)
sdk.Polygon.SplitPosition(...)

// 禁用 Gasless
config := polymarket.DefaultConfig()
config.UseGasless = false
sdk, _ := polymarket.NewSDK(config, privateKey)
```

#### 方式 2: 直接创建

```go
import "github.com/polymarket/go-sdk/polygon"

// Gasless 客户端
config := polygon.DefaultConfig()
client, _ := polygon.NewGaslessClient(privateKey, config)

// 标准客户端
client, _ := polygon.NewStandardClient(privateKey, config)
```

## 使用示例

### 1. Split Position (做市策略)

```go
// 分割 100 USDC 为条件代币
conditionID := common.HexToHash("0x...")
amount := big.NewInt(100000000) // 100 USDC

// Gasless 模式 (推荐)
gaslessClient := sdk.Polygon.(*polygon.GaslessClient)
response, err := gaslessClient.SplitPositionGasless(conditionID, amount)

fmt.Println("结果:")
fmt.Println("  -100 USDC")
fmt.Println("  +100 YES tokens")
fmt.Println("  +100 NO tokens")
fmt.Printf("  Gas: $0 (Polymarket 支付)\n")
```

### 2. Merge Position (套利平仓)

```go
// 合并 50 YES + 50 NO → 50 USDC
amount := big.NewInt(50000000)

response, err := gaslessClient.MergePositionGasless(conditionID, amount)

fmt.Println("结果:")
fmt.Println("  -50 YES tokens")
fmt.Println("  -50 NO tokens")
fmt.Println("  +50 USDC")
```

### 3. Redeem Position (结算赎回)

```go
// 市场结算后赎回获胜代币
amount := big.NewInt(5000000) // 5 tokens

// 计算预期收益
// 计算赎回金额（扣除 0.8% 手续费）
netAmount := new(big.Int).Mul(amount, big.NewInt(992))
netAmount.Div(netAmount, big.NewInt(1000))
fee := new(big.Int).Mul(amount, big.NewInt(8))
fee.Div(fee, big.NewInt(1000))

fmt.Printf("理论收益: %s USDC\n", formatUSDC(amount))       // 5.00
fmt.Printf("手续费:   %s USDC\n", formatUSDC(fee))         // 0.04 (0.8%)
fmt.Printf("实际收到: %s USDC\n", formatUSDC(netAmount))    // 4.96

// 赎回 YES tokens (indexSet = 1)
receipt, err := sdk.Polygon.RedeemPosition(
    conditionID,
    []*big.Int{big.NewInt(1)}, // YES = 1, NO = 2
)
```

### 4. 余额查询

```go
address := common.HexToAddress(sdk.GetAddress())

// POL 余额
polBalance, _ := sdk.Polygon.GetPOLBalance()
fmt.Printf("POL: %s\n", formatPOL(polBalance))

// USDC 余额
usdcBalance, _ := sdk.Polygon.GetUSDCBalance(address)
fmt.Printf("USDC: %s\n", formatUSDC(usdcBalance))

// 条件代币余额
tokenID := big.NewInt(123456)
tokenBalance, _ := sdk.Polygon.GetTokenBalance(tokenID, address)
fmt.Printf("Token: %s\n", formatBalance(tokenBalance, 6))

// 批量查询
balances, _ := client.GetAllBalances([]*big.Int{
    big.NewInt(123456),
    big.NewInt(789012),
})
```

## 量化策略示例

### 套利策略

```go
// 检测价格偏离
yesPrice := 0.60  // 60¢
noPrice  := 0.50  // 50¢
total := yesPrice + noPrice  // 1.10 > 1.00 ✓ 套利机会

// 1. Split USDC
amount := big.NewInt(1000000000) // 1000 USDC
sdk.Polygon.SplitPosition(conditionID, amount)

// 2. 卖出双边
sdk.Trading.CreateOrder(..., yesPrice)  // 卖出 1000 YES @ 60¢ = 600
sdk.Trading.CreateOrder(..., noPrice)   // 卖出 1000 NO @ 50¢ = 500

// 利润: 600 + 500 - 1000 = 100 USDC (10%)
```

### 做市策略

```go
// 创建双边流动性
amount := big.NewInt(10000000000) // 10,000 USDC

// 1. Split
sdk.Polygon.SplitPosition(conditionID, amount)

// 2. 挂双边卖单
sdk.Trading.CreateOrder(..., YES, 0.55)  // 卖 YES @ 55¢
sdk.Trading.CreateOrder(..., NO, 0.47)   // 卖 NO @ 47¢

// 收入: 0.55 + 0.47 = 1.02 (2% spread)
```

### 对冲策略

```go
// 持有 1000 YES @ 成本 40¢
// 当前价格: YES 70¢

// 对冲: Split USDC 获得 NO
amount := big.NewInt(1000000000)
sdk.Polygon.SplitPosition(conditionID, amount)

// 现在持有: 1000 YES + 1000 NO
// 可随时 Merge 回 1000 USDC
// 锁定利润: 1000 - 400 = 600 USDC
```

## Gas 成本对比

| 操作 | 标准模式 | Gasless 模式 | 节省 |
|------|---------|-------------|------|
| Split | ~$0.02 | $0.00 | 100% |
| Merge | ~$0.02 | $0.00 | 100% |
| Redeem | ~$0.01 | $0.00 | 100% |

**高频策略节省估算**:
- 100 笔/天 × $0.02 = $2.00/天
- 30 天 = **$60/月**
- 年节省: **$720**

## 重要说明

### ⚠️ 当前实现状态

**本模块是原型实现**，包含以下限制：

1. **ABI 编码**: 使用简化的 ABI 编码，实际生产环境需要：
   ```bash
   # 生成正确的合约绑定
   abigen --abi CTFExchange.abi --pkg contracts --type CTFExchange --out ctf_exchange.go
   ```

2. **Token ID 计算**: `getOutcomeTokenIDs()` 使用占位符逻辑，需要实现：
   ```go
   // 正确的 Solidity keccak256 + encodePacked
   collectionId = keccak256(abi.encodePacked(parentCollectionId, conditionId))
   tokenId = uint256(keccak256(abi.encodePacked(collectionId, indexSet)))
   ```

3. **测试**: 需要在测试网或主网进行实际交易测试

### 🔧 生产环境准备

1. **生成合约绑定**:
   ```bash
   cd contracts
   abigen --abi CTFExchange.abi --pkg contracts --type CTFExchange --out ctf_exchange.go
   abigen --abi ERC20.abi --pkg contracts --type ERC20 --out erc20.go
   abigen --abi ConditionalTokens.abi --pkg contracts --type ConditionalTokens --out conditional_tokens.go
   ```

2. **更新实现**: 替换手动 ABI 编码为生成的绑定

3. **测试**: 在 Polygon Mumbai 测试网测试所有功能

## 配置

### 默认配置

```go
config := &polygon.Config{
    RPCEndpoint:             "https://polygon-rpc.com",
    CTFExchangeAddress:      "0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e",
    CollateralAddress:       "0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174", // USDC
    ConditionalTokenAddress: "0x4D97DCd97eC945f40cF65F87097ACe5EA0476045",
    RelayerURL:              "https://relayer-v2.polymarket.com",        // Gasless Relayer
    SignServerURL:           "https://builder-signing-server.vercel.app/sign", // Builder签名服务器
    ChainID:                 137, // Polygon Mainnet
}
```

### 自定义 RPC

```go
config := polygon.DefaultConfig()
config.RPCEndpoint = "https://your-rpc-endpoint.com"
config.GasPrice = big.NewInt(50000000000) // 50 Gwei

client, _ := polygon.NewStandardClient(privateKey, config)
```

## 测试

```bash
# 运行所有测试
go test ./polygon/... -v

# 运行特定测试
go test ./polygon/... -run TestSplitPosition -v

# 测试覆盖率
go test ./polygon/... -cover
```

## 相关文档

- [GASLESS_TRANSACTIONS.md](../zDocs/GASLESS_TRANSACTIONS.md) - **Gasless 交易完整指南** ⭐
- [TRANSACTION_ANALYSIS.md](../zDocs/TRANSACTION_ANALYSIS.md) - 实际交易链上执行分析
- [QUANTITATIVE_TRADING_ANALYSIS.md](../zDocs/QUANTITATIVE_TRADING_ANALYSIS.md) - Web3 功能在量化策略中的重要性
- [AUTH_AND_METHODS.md](../zDocs/AUTH_AND_METHODS.md) - 认证架构详解

## 测试覆盖

本模块包含完整的测试套件，覆盖：

- ✅ **Gasless 功能测试** - Nonce 获取、签名、提交流程
- ✅ **输入验证测试** - 参数验证、边界条件
- ✅ **错误处理测试** - 网络错误、无效响应
- ✅ **配置测试** - 默认配置、自定义配置
- ✅ **性能基准测试** - 关键操作的性能基准

运行测试：
```bash
# 所有测试
go test -v ./polygon/...

# Gasless 专项测试
go test -v -run "Gasless" ./polygon/...

# 性能基准测试
go test -bench=. ./polygon/...

# 测试覆盖率
go test -cover ./polygon/...
```

## License

MIT
