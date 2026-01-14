# Trading API 凭证测试工具

## ⚠️ 重要说明

这个工具用于**测试** Trading API 凭证生成，**不会保存到配置文件**。

### 两种 API Key 的区别

| 特性 | Trading API Key (本工具测试) | Builder API Key |
|------|----------------------------|----------------|
| **用途** | CLOB 交易（下单/撤单/查余额） | Gasless 链上操作 |
| **生成方式** | L1 私钥自动衍生 | 网站手动获取 |
| **SDK 管理** | ✅ SDK 自动处理 | ❌ 需手动配置 |
| **保存到配置** | ❌ 不需要 | ✅ 需要 |
| **获取地址** | 自动衍生 | https://polymarket.com/settings?tab=builder |

## 功能说明

本工具会：

1. ✅ 测试 **Derive API Key** (nonce=0)
   - 用于已注册账户找回凭证
   - 确定性返回相同的凭证

2. ✅ 测试 **Create API Key**
   - 如果 Derive 失败，尝试创建新凭证
   - 用于首次注册账户

3. ✅ 显示生成的凭证信息
   - API Key
   - Secret (部分隐藏)
   - Passphrase

4. ❌ **不会保存到配置文件**
   - Trading API Key 由 SDK 自动管理
   - 每次运行自动衍生相同凭证

## 运行方式

```bash
# 从项目根目录运行
go run examples/generate_credentials/main.go
```

## 输出示例

### 成功情况

```
=== Trading API 凭证测试工具 ===

⚠️  重要说明:
   • 本工具测试的是 Trading API Key（L2 凭证）
   • Trading API Key 由 L1 私钥自动衍生，SDK 自动管理
   • 不需要保存到配置文件（每次运行自动衍生）

   • Builder API Key 需从网站获取，无法通过代码生成
   • 访问: https://polymarket.com/settings?tab=builder

钱包地址 (EOA): 0xA13d9C19470194e2Af7849193824531316041Bb5
私钥 (前10位): 07f7dfb150...

正在测试 Trading API 凭证生成...
这需要与 Polymarket API 通信，可能需要几秒钟...

1️⃣ 测试 Derive API Key (nonce=0)
   ✓ 衍生成功

=== Trading API 凭证 (L2) ===
API Key:    0xabc...def
Secret:     xyz1...789z (长度: 64)
Passphrase: mypassphrase

✅ Trading API 凭证测试成功!

📝 重要提示:
   • 这些凭证不需要保存（SDK 每次自动衍生）
   • 可以直接运行: go run examples/trading/main.go

   • 如需 Gasless 操作，需要配置 Builder API Key:
     访问 https://polymarket.com/settings?tab=builder
     然后保存到 confidential/config.json 的 builder 字段
```

### 失败情况（账户未注册）

```
1️⃣ 测试 Derive API Key (nonce=0)
   ❌ 衍生失败: failed to derive API key: API error [405]: Method Not Allowed

   说明: Derive 通常用于已注册账户找回凭证
         如果是新账户，这个错误是正常的

2️⃣ 测试 Create API Key
   ❌ 创建失败: failed to create API key: API error [400]: Could not create api key

   ⚠️  账户未注册

   解决方案:
   1. 访问 https://polymarket.com
   2. 连接钱包地址: 0xA13d9C19470194e2Af7849193824531316041Bb5
   3. 完成账户注册流程
   4. 再次运行此工具

   详细诊断: go run examples/diagnose_account/main.go
```

## 常见问题

### Q: 生成的凭证需要保存吗？

**A:** 不需要！Trading API Key 由 SDK 自动管理：
- 每次运行 SDK 时自动衍生相同的凭证
- 不需要也不应该保存到 `config.json`
- 只需提供 L1 私钥即可

### Q: 如何使用这些凭证？

**A:** SDK 会自动处理：
```go
// SDK 会自动衍生 Trading 凭证
sdk, _ := polymarket.NewSDK(nil, privateKey)

// 自动使用凭证进行认证
creds, _ := sdk.Trading.CreateOrDeriveAPICredentials(ctx)
balance, _ := sdk.Trading.GetCollateralBalance(ctx)
```

### Q: Builder API Key 在哪里配置？

**A:** Builder API Key 无法通过代码生成，必须：
1. 访问 https://polymarket.com/settings?tab=builder
2. 生成 Builder API Key
3. 保存到 `confidential/config.json` 的 `builder` 字段

### Q: 看到 "Could not create api key" 错误？

**A:** 说明账户未在 Polymarket 注册：
1. 访问 https://polymarket.com
2. 连接您的钱包
3. 完成注册流程
4. 运行 `go run examples/diagnose_account/main.go` 进行详细诊断

## 相关工具

- **diagnose_account** - 账户注册状态诊断（推荐优先使用）
- **verify_config** - 验证配置文件地址和私钥匹配
- **trading** - 完整交易测试（需要账户已注册）

## 相关文档

- [认证体系详解](../../zDocs/AUTH_AND_METHODS.md) - **必读：理解两种 API Key 的区别**
- [配置文件说明](../../confidential/README.md) - 配置文件结构
- [故障排查指南](../../zDocs/TROUBLESHOOTING.md) - 常见问题解决方案
