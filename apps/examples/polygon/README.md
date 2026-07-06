# Polymarket Polygon Module Usage Examples

This directory contains complete example code for Polygon on-chain operations, covering the Split, Merge, and Redeem operations in **Gasless** mode.

## Feature List

1. **Split**: Split USDC into YES and NO conditional tokens.
2. **Merge**: Merge YES and NO conditional tokens back into USDC.
3. **Redeem**: After a market resolves, redeem the winning conditional tokens for USDC.
4. **Gasless**: All operations are executed through a relayer, so users pay no MATIC gas fees.

## Prerequisites

1. **Builder API Key**: Apply on the [Polymarket website](https://polymarket.com/settings?tab=builder), used for relayer authentication.
2. **Proxy Wallet**: Make sure your account has an activated Proxy Wallet (i.e. you have made at least one deposit or trade on the website).
3. **Config file**: Fill out `confidential/config.json` (see `config.example.json`).

## Example Code

### 1. End-to-End Flow Test (`main.go`)

This is a complete end-to-end test script that demonstrates:
1. **Query balances**: Including USDC, POL, and conditional tokens.
2. **Find a market**: Automatically locates the currently active 15m market.
3. **Execute trades**: Place orders to buy YES and NO tokens (taker orders).
4. **Execute Merge**: Merge the held YES+NO back into USDC (Gasless).
5. **Profit calculation**: Estimate the gas fees saved.

**How to run**:
```bash
go run examples/polygon/main.go
```

### 2. Dedicated Redeem Test (`redeem_position/main.go`)

Dedicated to testing the redeem functionality after a market resolves.

**Features**:
- Validate configuration.
- Query initial YES/NO balances.
- Execute a Gasless Redeem (automatically redeems YES+NO).
- Query final balances to verify the result.

**How to run**:
1. Change `MarketSlug` in `main.go` to the slug of a resolved market.
2. Run:
```bash
go run examples/polygon/redeem_position/main.go
```

## FAQ

- **401 Unauthorized**: Check that the `builder` field in `config.json` is filled out correctly.
- **Insufficient Balance**: Make sure the Proxy Wallet has enough USDC (Split/Buy) or conditional tokens (Merge/Redeem).
- **Invalid Market**: Make sure `MarketSlug` is correct and the market is in the expected state (e.g. Redeem requires the market to be resolved).
