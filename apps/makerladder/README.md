# MakerLadder

A market-making strategy for Polymarket 15-minute markets. It places grid orders on both the UP and DOWN sides and automatically hedges whenever a net exposure appears.

## Project Architecture

```
apps/makerladder/
├── main.go                     # Entry point: loads config and starts the engine
├── etc/
│   ├── account.yaml            # Account config (private key, signature type)
│   └── strategy.yaml           # Strategy config
└── internal/
    ├── config/                 # Config loading and validation
    │   ├── config.go
    │   ├── types.go
    │   └── config_test.go
    ├── engine/                 # Core engine (state machine, lifecycle)
    │   ├── engine.go           # Engine definition, constructor, Start/Stop
    │   ├── engine_state.go     # State machine logic, state transitions
    │   ├── engine_trade.go     # WebSocket trade handling
    │   ├── engine_internal.go  # Internal helper methods
    │   ├── state.go            # State enum definitions
    │   ├── stats.go            # Stats output
    │   └── market_watcher.go   # Market time monitoring
    ├── strategy/               # Trading strategies
    │   ├── opening.go          # Opening grid placement
    │   ├── hedge.go            # Hedge management
    │   └── endgame.go          # Closing handling
    ├── order/                  # Order management
    │   ├── manager.go          # Order tracking and creation
    │   ├── ladder.go           # Grid/hedge order generation
    │   └── types.go
    ├── position/               # Position tracking
    │   └── tracker.go          # Holdings and average price calc (MATCHED/MINED two-layer)
    ├── tracker/                # WebSocket trade listener
    │   ├── watcher.go          # Trade listener
    │   └── types.go
    ├── merge/                  # Merge operations
    │   └── manager.go          # Async batch merge
    ├── lifecycle/              # Market rotation
    │   └── manager.go          # Auto-switch to the next 15-minute market
    └── types/                  # Common types
        └── market.go
```

## State Machine

```
┌──────────┐   market    ┌───────────┐  grid_placed    ┌─────────┐  close_window
│          │   started   │           │  (instant)      │         │   approaching
│   INIT   │ ──────────> │  OPENING  │ ─────────────> │ RUNNING │ ────────┐
│          │             │ (transits │                │         │         │
└──────────┘             │  after    │                └─────────┘         │
     │  ^                │  placing) │                                    │
     │  │                └───────────┘                                    │
     │  │ switch                                                          v
     │  │ completed            ┌───────────────┐  market_ended  ┌─────────┐
     │  └───────────────────── │               │ <───────────── │         │
     │                         │ MARKET_SWITCH │                │ ENDGAME │
     │                         │               │                │         │
     │  too late               └───────────────┘                └─────────┘
     │  for opening                    ^                              ^
     v                                 │ market ended                 │
┌──────────────────┐                   │                              │
│                  │ ──────────────────┘                              │
│ WAITING_NEXT_MKT │                                                 │
│                  │ (auto_rotate disabled) ──────────────────────────┘
└──────────────────┘                                                 │
                                                                     v
                                                              ┌───────────┐
   (any non-terminal state can transition directly) ────────> │  STOPPED  │
                                                              └───────────┘
```

## State Descriptions

| State | Description | Actions |
|------|------|----------|
| **INIT** | Waiting for the market to start | Places no orders; monitors market time |
| **OPENING** | Opening grid placement (instant) | Places the UP/DOWN two-sided grid buy orders, then immediately transitions to RUNNING |
| **RUNNING** | Normal operation | Monitors fills, syncs positions, queues merges; automatically re-places grids after both sides are fully filled within the gridWindow; grid fills trigger a hedge check; hedgeTicker provides a periodic fallback hedge |
| **ENDGAME** | Closing phase | Cancels all orders and evaluates position P&L |
| **WAITING_NEXT_MARKET** | Waiting for the next round | Started too late; skips the current market |
| **MARKET_SWITCH** | Market switch | Cancels orders, flushes merges, redeems, switches market |
| **STOPPED** | Terminated | Stops all operations |

## Hedging Algorithm

When a grid order fill causes the net position ≠ 0, a hedge check is triggered immediately (with hedgeTicker as a periodic fallback):

### 1. Hedge Direction
- Net position > 0 (long UP) → buy DOWN
- Net position < 0 (long DOWN) → buy UP

### 2. Maximum Hedge Price
```
maxPrice = max_total_cost - entryPrice
```
- `max_total_cost`: the configured maximum total cost (e.g. 0.98)
- `entryPrice`: the average price of the already-held position

### 3. Progress Decay
Over time, the hedge price becomes progressively more aggressive:

```go
// Linear decay
progress = 1 - (remaining / total)

// Exponential decay (k=3)
progress = 1 - exp(-k * elapsedRatio)
```

### 4. Hedge Price Calculation
```go
ratio = levelPrice / highestLevelPrice
base = maxPrice * ratio
aggressive = maxPrice * progress
price = base + aggressive * (1 - ratio)
```

- `progress=0`: conservative price (close to base)
- `progress=1`: aggressive price (close to maxPrice)

## Configuration

### account.yaml (local config)
```yaml
# Private key (can also be set via the POLYMARKET_PRIVATE_KEY environment variable)
private_key: "0x..."

# Signature type: 0=EOA, 1=Proxy, 2=Safe
signature_type: 1

# Optional: Builder relayer config (for gasless transactions)
builder:
  address: "0x..."
  api_key: "..."
  secret: "..."
  passphrase: "..."
```

### AWS Secret Format (when account-source=aws)

The JSON format for the account config stored in AWS Secrets Manager:

```json
{
  "private_key": "0x...",
  "signature_type": 1,
  "builder": {
    "address": "0x...",
    "api_key": "...",
    "secret": "...",
    "passphrase": "..."
  }
}
```

### strategy.yaml
```yaml
market:
  # Only configure base_slug and step_seconds
  # The rest is resolved automatically by the SDK from the slug
  base_slug: "btc-updown-15m-1768747500"
  step_seconds: 900            # Fixed 15m market

grid:
  # Grid levels (price descending, size ascending)
  ladder_levels:
    - price: 0.35
      size: 5
    - price: 0.30
      size: 10
    - price: 0.25
      size: 15
    - price: 0.20
      size: 20
    - price: 0.15
      size: 25
    - price: 0.10
      size: 30
  grid_window_duration: "5m"   # Opening window duration
  initial_spread: 0.10         # Initial spread requirement (UP + DOWN < 1 - spread)

hedge:
  max_total_cost: 0.98         # Maximum total cost (UP + DOWN)
  hedge_price_decay: "linear"  # Price decay mode: linear | exponential
  hedge_retry_interval: "60s"  # Hedge retry interval
  max_position_size: 1000      # Max size per single hedge

endgame:
  close_window: "1m"           # Time before close to enter ENDGAME

merge:
  merge_threshold: 50          # Minimum size to trigger a merge

lifecycle:
  auto_rotate: true            # Automatically rotate to the next market
  redeem_retry: 3              # Redeem retry count

system:
  poll_interval: "1s"          # Market time polling interval
  gasless_merge: true          # Use gasless merge
  log_level: "info"            # Log level: debug | info | warn | error
```

## How to Start

### 1. Build
```bash
cd apps/makerladder
go build -o makerladder .
```

### 2. Config Files
```bash
mkdir -p etc
# Edit etc/account.yaml and etc/strategy.yaml
```

### 3. Run

#### Local config files (default)
```bash
# Use the default config paths
./makerladder

# Specify config paths
./makerladder -account etc/account.yaml -strategy etc/strategy.yaml

# Set the private key via an environment variable
export POLYMARKET_PRIVATE_KEY="0x..."
./makerladder
```

#### AWS Secrets Manager (recommended for production)
```bash
# Load account config from AWS Secrets Manager
./makerladder -aws-secret "polymarket/account" -strategy etc/strategy.yaml
```

### Command-Line Flags

| Flag            | Default | Description |
|---------------|--------|------|
| `-aws-secret` | - | AWS Secrets Manager secret name (source=aws) |
| `-account`    | `etc/account.yaml` | Local account config file path (source=local) |
| `-strategy`   | `etc/strategy.yaml` | Strategy config file path |
| `-logDir`     | `apps/makerladder/logs` | Log directory |

### 4. Signal Handling
- `SIGINT` (Ctrl+C): graceful stop
- `SIGTERM`: graceful stop

## Core Flow

### Opening (OPENING → RUNNING)
1. Check collateral balance
2. Generate UP/DOWN two-sided grid orders
3. Validate spread safety (`UP + DOWN < 1 - spread`)
4. Submit orders
5. Transition to RUNNING immediately after placement (regardless of success or failure)
6. **Automatically re-place grids after both sides are fully filled** (executed by the RUNNING state within the gridWindow time window)

### Running (RUNNING)
1. Receive trade events in real time over WebSocket
2. Update positions (MATCHED for hedge calculation, MINED for merge calculation)
3. Trigger a hedge check immediately when a grid order fills; hedgeTicker provides a periodic fallback
4. Monitor market time

### Hedge Logic
Hedging is no longer a separate state; it is driven by grid fill events while in the Running state:
1. Grid order fills → `handleFill()` detects it as a grid order → immediately calls `checkAndHedge()`
2. Compute hedge direction and size (hedgeSize = |net|)
3. Compute the hedge price based on time progress (higher progress → more aggressive price)
4. Cancel the old hedge order (if any) and place a new one
5. **Keep both-sided grid orders**: the filled side keeps its orders posted, and the hedge side prevents missing low-priced grid orders when the price falls

> For the detailed strategy, see [docs/order-strategy.md](docs/order-strategy.md)

### Closing (ENDGAME)
1. Cancel all orders
2. Handle remaining positions:
   - Net position = 0: balanced, no action needed
   - Net position ≠ 0: unconditionally sell as a taker at the best bid

### Market Switch (MARKET_SWITCH)
1. Cancel all orders
2. Force-flush pending merges
3. Wait for market settlement
4. Redeem remaining positions
5. Reset state and switch to the next market

## Trade Timing Flow

### WebSocket Trade Listening

The system receives trade events in real time over WebSocket, and grid fills directly trigger hedging:

```
WebSocket Trade Event → handleFill() → isGridFill? → checkAndHedge()
```

#### Two-Layer Position Design

| Position Type | Update Trigger | Purpose | Latency |
|---------|---------|------|------|
| **MATCHED position** | Trade MATCHED event | Hedge calculation (GetNetPosition) | Real-time |
| **MINED position** | Trade MINED event | Merge calculation (MergeableSize) | ~15 seconds |

- MATCHED means the order was matched successfully, but the tokens are not yet on-chain
- MINED means the transaction is confirmed on-chain and the tokens are available for merge operations

#### Fill Handling Flow

```
1. WebSocket receives a MATCHED event
2. Parse and update the MATCHED position (position.ApplyTrade)
3. Determine the type of the filled order:
   - Grid order fill → immediately call checkAndHedge() to check hedging
   - Hedge order fill → skip (the hedge is already in effect; avoid double counting)
4. Trigger a state check (checkStateTransition)
5. WebSocket receives a MINED event
6. Update the MINED position (position.ApplyMinedTrade)
7. Check the mergeable size and push it into the merge queue
```

#### Hedge Trigger Timing
1. **Grid fill trigger**: call `checkAndHedge()` immediately after a grid order fills
2. **Periodic fallback trigger**: check once every `hedge_retry_interval` while in the Running state
3. **No throttling**: every trigger immediately cancels the old order and places a new one, ensuring the hedge order reflects the latest net exposure

#### Disconnect Handling
- Automatically reconnect after a WebSocket disconnect (exponential backoff)
- Enter the STOPPED state after reconnection failures exceed the threshold
- Automatically cancel all orders on disconnect

### Sequence Diagram

```mermaid
sequenceDiagram
    participant WS as WebSocket
    participant E as Engine
    participant P as Position
    participant H as HedgeManager
    participant M as MergeQueue

    WS->>E: Trade MATCHED Event
    E->>P: ApplyTrade(outcome, side, size, price)
    P-->>E: Update MATCHED position
    alt Grid order fill
        E->>H: checkAndHedge()
        H->>H: Compute hedge params (direction/price/size)
        H->>H: Cancel old hedge order (if any)
        H->>H: Place new hedge order (keep both-sided grid orders)
    end
    E->>E: checkStateTransition()

    WS->>E: Trade MINED Event
    E->>P: ApplyMinedTrade(outcome, side, size)
    P-->>E: Update MINED position
    E->>M: QueueMerge(mergeableSize)
```

## Capital Configuration Recommendations

A conservative configuration, placing grids downward starting from 0.35.

### Grid Configuration (ladder_levels)

Uniformly covers the 0.35–0.10 price range (6 levels), controlling cost via size:

| Capital | ladder_levels (price/size) | Grid cost |
|------|---------------------------|---------|
| 200u | 0.35/5, 0.30/10, 0.25/15, 0.20/20, 0.15/25, 0.10/30 | 32u |
| 500u | 0.35/20, 0.30/30, 0.25/40, 0.20/50, 0.15/60, 0.10/70 | 104u |
| 1000u | 0.35/50, 0.30/70, 0.25/90, 0.20/110, 0.15/130, 0.10/150 | 235u |
| 3000u | 0.35/150, 0.30/220, 0.25/290, 0.20/360, 0.15/430, 0.10/500 | 755u |

### Other Parameter Configuration

| Capital | initial_spread | max_total_cost | max_position_size | merge_threshold |
|------|----------------|----------------|-------------------|-----------------|
| 200u | 0.30 | 0.94 | 50 | 15 |
| 500u | 0.30 | 0.95 | 120 | 35 |
| 1000u | 0.30 | 0.96 | 250 | 80 |
| 3000u | 0.30 | 0.97 | 750 | 200 |

### Parameter Reference

| Parameter | Purpose |
|------|------|
| `ladder_levels` | Grid price/size, price descending, size ascending |
| `initial_spread` | Config validation, ensures `price*2 < 1-spread` |
| `max_total_cost` | Maximum hedge cost, `position avg price + hedge price ≤ this value` |
| `max_position_size` | Per-hedge cap |
| `merge_threshold` | Minimum size to trigger a merge |

### Risk Response

| Scenario | Adjustment |
|------|---------|
| One-sided market | Lower `max_total_cost` (e.g. 0.92) |
| High volatility | Shorten `close_window` (e.g. 30 seconds) |
| Low liquidity | Reduce `max_position_size`, increase `merge_threshold` |
