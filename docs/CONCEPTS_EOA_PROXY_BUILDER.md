# 核心概念：EOA、Proxy Wallet 与 Builder 的关系

本文档旨在厘清 Polymarket 开发中三个核心概念及其相互关系。这是理解 SDK 运作机制的基础。

## 1. 角色定义

### 👮 EOA (Externally Owned Account) - 控制者
*   **本质**: 也就是您的 **Magic Link** 账户或 **MetaMask** 钱包地址。
*   **持有**: 私钥 (Private Key)。
*   **职责**: **签名**。它是整个体系的唯一控制者。所有的操作指令（下单、提取资金、拆分头寸）都必须由 EOA 的私钥签名授权。
*   **资金**: 通常只作为“出入金”的通道，不直接持有用于 Polymarket 交易的资产（除非是手动操作）。

### 🏦 Proxy Wallet (Gnosis Safe) - 资产金库
*   **本质**: Polymarket 为每个用户在 Polygon 链上部署的 **智能合约钱包** (1/1 MultiSig)。
*   **控制权**: 仅属于您的 EOA (100% 控制)。
*   **持有**: **所有 Polymarket 资产** (USDC 余额 + YES/NO 头寸)。
*   **职责**: **执行**。它是链上交互的主体。当您在 Polymarket 交易时，实际上是这个钱包在与 CTF 合约或交易所合约交互。
*   **创建时机**: 用户首次在 Polymarket.com 进行操作（如存款/交易）时自动部署。

### 🚚 Builder (Relayer) - 快递员
*   **本质**: Polymarket 提供的 **链上交易转发服务**。
*   **职责**: **代付 Gas**。
*   **工作流程**: 
    1. EOA 签署一个“意图”（例如：我要把 Proxy Wallet 里的 10 USDC 拆分成 Token）。
    2. SDK 将签名发送给 Builder (Relayer)。
    3. Builder 支付 MATIC (Gas)，将交易提交到 Polygon 链上。
    4. 链上验证签名无误后，Proxy Wallet 执行操作。

---

## 2. 关系说明

### Proxy Wallet Address == Builder Address

对于绝大多数用户（特别是 Gasless 用户），**Proxy Wallet 地址** 和 **Builder API Key 绑定的地址** 是**同一个**。

*   **Proxy Wallet 地址**: 链上合约地址，资产的实际持有者。
*   **Builder 地址**: 申请 API Key 时绑定的主体（即该 Proxy Wallet）。

在配置文件 `config.json` 中，`proxy_wallet.address` 和 `builder.address` 应填入相同的值。

---

## 3. 三者关系图解

```mermaid
graph LR
    subgraph 用户侧
    EOA[EOA (MetaMask/Magic)] --1. 签名授权--> SDK
    end

    subgraph Polymarket 服务
    SDK --2. 发送请求--> Builder[Builder / Relayer]
    end

    subgraph Polygon 区块链
    Builder --3. 提交交易 (付 Gas)--> Proxy[Proxy Wallet (合约)]
    Proxy --4. 验证签名 & 执行--> CTF[CTF 合约 / 市场]
    end

    style EOA fill:#e1f5fe,stroke:#01579b
    style Proxy fill:#fff9c4,stroke:#fbc02d
    style Builder fill:#e8f5e9,stroke:#2e7d32
```
### Daily Relayer Txn Limit - 每日中继器 TXN 限制	
* **Unverified 未验证**: 100/day	
* **Verified 已验证**: 1,500/day	
* **Partner 合伙人**: Unlimited

### How to upgrade:
* [Builder Tiers](https://docs.polymarket.com/developers/builders/builder-tiers)
* 请提供您的 Builder API 密钥、使用场景、预期量及相关信息（app、docs、X profile）与我们联系。
* **Contact 联系方式**: builder@polymarket.com

* 

## 4. 常见误区修正

| 误区 | 修正 |
| :--- | :--- |
| ❌ "我的钱在 MetaMask 里" | ✅ **您的交易资金在 Proxy Wallet 里**。MetaMask 只是控制这些资金的“遥控器”。 |
| ❌ "Builder 是用来执行交易的工具" | ✅ **Builder 是用来免 Gas 的通道**。真正的执行者是 Proxy Wallet。 |
| ❌ "Proxy Wallet 只是存 Gasless 结果的" | ✅ **Proxy Wallet 是您的主账户**。它是您在 Polymarket 协议层的“化身”。 |
| ❌ "一定要 Builder 才能操作" | ✅ **不一定**。您可以用 EOA 直接发起交易去驱动 Proxy Wallet (需自付 Gas)，但走 Builder 可以省 Gas。 |

## 5. 总结

*   **EOA** 是 **老板** (负责签字)。
*   **Proxy Wallet** 是 **公司账户** (负责存钱和转账)。
*   **Builder** 是 **跑腿小哥** (负责把老板的签字送到银行，并垫付路费)。

在使用 SDK 开发时，您主要操作 **EOA** 进行签名，通过 **Builder** 接口发送请求，最终查询 **Proxy Wallet** 的状态变化。
