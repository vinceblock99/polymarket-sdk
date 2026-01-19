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

## 相关文档

- [认证体系详解](../../../zDocs/AUTH_AND_METHODS.md) - **必读：理解两种 API Key 的区别**
