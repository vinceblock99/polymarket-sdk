# Polymarket Polygon Module

The Polygon module provides functionality for interacting directly with the on-chain CTF Exchange smart contract on Polygon, supporting Split, Merge, and Redeem operations for conditional tokens.

## Features

### Core Functionality

1. **Split Position**
   - USDC → YES + NO conditional tokens
   - Used for market-making and arbitrage strategies
   - 1:1 split ratio

2. **Merge Position**
   - YES + NO → USDC
   - Exit a market early
   - No need to wait for settlement

3. **Redeem Position**
   - Winning tokens → USDC
   - Executed after market settlement
   - Charges a 0.8% fee

4. **Balance queries**
   - POL (Polygon native token)
   - USDC (ERC-20)
   - Conditional tokens (ERC-1155)

### Trading Modes and Gasless ⭐

The core advantage of this module is support for **Gasless** transactions.

- **How it works**: User signs → relayer pays gas and submits on-chain → Proxy Wallet executes.
- **Fees**: Gas fees are covered by Polymarket; users only need to hold USDC.
- **Wallet types** (configured via `signature_type`):
    - `1` = **Proxy Wallet** (Magic/Email users, default)
    - `2` = **Safe Wallet** (MetaMask/Gnosis Safe users)
- **Market types**:
    - **Standard markets**: Call Split/Merge/Redeem directly.
    - **NegRisk markets**: Call the methods with the `*NegRisk` suffix (which route through the `NegRiskAdapter` contract under the hood).

> **Conclusion**: Wallet type and NegRisk are two independent dimensions and can be combined freely.

## Quick Start

### Installation

```bash
go get github.com/polymarket/go-sdk
```

### Initialization (Gasless Mode)

```go
package main

import (
    "math/big"
    "github.com/polymarket/go-sdk/polygon"
    "github.com/ethereum/go-ethereum/common"
)

func main() {
    // 1. Configure the Builder API Key (required)
    config := polygon.DefaultConfig()
    config.BuilderConfig = &polygon.BuilderConfig{
        Address:    "0xProxyWalletAddress...", // Usually your Proxy Wallet address
        APIKey:     "your-builder-api-key",
        Secret:     "your-builder-secret",
        Passphrase: "your-builder-passphrase",
    }

    // 2. Create the relayer client
    // privateKey: your EOA private key (used for signing)
    client, err := polygon.NewRelayerClient("your-private-key-hex", config)
    if err != nil { panic(err) }
    
    // ... start operating
}
```

## API Reference

### 1. Split Position (USDC → Tokens)

Split USDC into equal amounts of YES and NO tokens.

```go
// Standard market
resp, err := client.SplitPositionGasless(
    conditionID, // The market's ConditionID (bytes32)
    amount,      // Split amount (wei), e.g. 1 USDC = 1000000
)

// NegRisk market
resp, err := client.SplitPositionGaslessNegRisk(conditionID, amount)
```

### 2. Merge Position (Tokens → USDC)

Merge equal amounts of YES and NO tokens back into USDC.
**Note**: You must pass explicit Token IDs (obtainable from the `Market` object).

```go
// Standard market
resp, err := client.MergePositionGaslessWithTokens(
    conditionID,
    amount,
    yesTokenID, // YES Token ID (big.Int)
    noTokenID,  // NO Token ID (big.Int)
)

// NegRisk market
resp, err := client.MergePositionGaslessWithTokensNegRisk(
    conditionID, amount, yesTokenID, noTokenID,
)
```

### 3. Redeem Position (Winning Tokens → USDC)

After a market resolves, redeem the winning tokens.
**Note**: By default this redeems both YES and NO (to cover every possible winning outcome).

```go
// Standard market (automatically redeems all outcomes)
resp, err := client.RedeemPositionGasless(conditionID)

// NegRisk market (requires specifying the redeem amount for each token)
// amounts follow the outcome index order
resp, err := client.RedeemPositionGaslessNegRisk(conditionID, amounts)
```

### 4. Balance Queries

```go
// Query USDC
bal, _ := client.GetUSDCBalance(proxyAddress)

// Query a specific token (YES/NO)
bal, _ := client.GetTokenBalance(tokenID, proxyAddress)

// Query POL (Matic)
bal, _ := client.GetPOLBalance()
```

## Configuration

Key fields of `polygon.Config`:

| Field | Description | Default |
| :--- | :--- | :--- |
| `RPCEndpoint` | Polygon RPC node | `https://polygon-rpc.com` |
| `ChainID` | Chain ID | `137` (Mainnet) |
| `SignatureType` | Wallet type (`0`=EOA, `1`=Proxy, `2`=Safe) | `1` |
| `BuilderConfig` | Relayer authentication info | `nil` (must be configured manually) |
| `NegRiskAdapterAddress` | NegRisk adapter contract address | (built-in mainnet address) |

## FAQ

1.  **Where does the ConditionID come from?**
    Get the `ConditionID` field from the `sdk.Market` object. Each market has a unique ConditionID.

2.  **Where does the TokenID come from?**
    Get the `TokenID` (CLOB Token ID) from the `sdk.Market` object, or use the `GetYesNoTokenIDs()` method.

3.  **Why is a Builder Key needed?**
    Gasless transactions are sent through a relayer, and the Builder Key is the credential for using the relayer service. You can apply for one on the settings page of the Polymarket website.
