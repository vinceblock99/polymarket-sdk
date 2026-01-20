package strategy

// State represents engine lifecycle state.
// The state machine controls when and what trading operations are executed.
//
// State transitions:
//
//	                                ┌─────────────────────────────────────────────────┐
//	                                │                                                 │
//	                                v                                                 │
//	┌──────────┐   market    ┌───────────┐  open_window   ┌─────────┐  close_window   │
//	│          │   started   │           │   expired      │         │   approaching   │
//	│   INIT   │ ──────────> │  OPENING  │ ─────────────> │ RUNNING │ ───────────┐    │
//	│          │             │           │                │         │            │    │
//	└──────────┘             └───────────┘                └─────────┘            │    │
//	     │                                                     │ ^               │    │
//	     │ too late                                  net != 0  │ │ net == 0      │    │
//	     │ for opening                                         v │               │    │
//	     │                                                ┌─────────┐            │    │
//	     │                                                │         │            │    │
//	     v                                                │ HEDGING │ ───────────┤    │
//	┌──────────────────┐                                  │         │            │    │
//	│                  │                                  └─────────┘            │    │
//	│ WAITING_NEXT_MKT │────────────────────────────────────────────────────┐    │    │
//	│                  │  next market started                               │    │    │
//	└──────────────────┘                                                    │    v    │
//	     ^                                                              ┌─────────┐   │
//	     │                                                              │         │   │
//	     │                                                              │ ENDGAME │   │
//	     │                                                              │         │   │
//	     │                                                              └─────────┘   │
//	     │                                                                   │        │
//	     │  auto_rotate                    ┌───────────────┐  market_ended   │        │
//	     │  enabled                        │               │ <───────────────┘        │
//	     └──────────────────────────────── │ MARKET_SWITCH │ ─────────────────────────┘
//	                                       │               │
//	                                       └───────────────┘
//	                                              │
//	                                              │ auto_rotate disabled
//	                                              v
//	                                       ┌───────────┐
//	                                       │  STOPPED  │
//	                                       └───────────┘
type State int

const (
	// StateInit Wait for market to start. No orders placed.
	StateInit State = iota

	// StateOpening Place initial grid orders on both UP and DOWN sides.
	StateOpening

	// StateRunning Monitor fills, sync positions, queue merges. Net position == 0.
	StateRunning

	// StateHedging Place hedge orders to reduce net exposure. Net position != 0.
	StateHedging

	// StateEndGame Cancel all orders, evaluate positions before market closes.
	StateEndGame

	// StateWaitingNextMarket Service started too late, skip current market.
	StateWaitingNextMarket

	// StateMarketSwitch Transition to next market (cancel orders, redeem, reset).
	StateMarketSwitch

	// StateStopped Terminal state, all operations stopped.
	StateStopped
)

func (s State) String() string {
	switch s {
	case StateInit:
		return "INIT"
	case StateOpening:
		return "OPENING"
	case StateRunning:
		return "RUNNING"
	case StateHedging:
		return "HEDGING"
	case StateEndGame:
		return "ENDGAME"
	case StateWaitingNextMarket:
		return "WAITING_NEXT_MARKET"
	case StateMarketSwitch:
		return "MARKET_SWITCH"
	case StateStopped:
		return "STOPPED"
	default:
		return "UNKNOWN"
	}
}

// CanTransitionTo checks if a transition from current state to next state is valid.
func (s State) CanTransitionTo(next State) bool {
	switch s {
	case StateInit:
		return next == StateOpening || next == StateWaitingNextMarket || next == StateStopped
	case StateOpening:
		return next == StateRunning || next == StateHedging || next == StateEndGame || next == StateStopped
	case StateRunning:
		return next == StateHedging || next == StateEndGame || next == StateStopped
	case StateHedging:
		return next == StateRunning || next == StateEndGame || next == StateStopped
	case StateEndGame:
		return next == StateMarketSwitch || next == StateStopped
	case StateWaitingNextMarket:
		return next == StateMarketSwitch || next == StateStopped
	case StateMarketSwitch:
		return next == StateInit || next == StateStopped
	case StateStopped:
		return false
	default:
		return false
	}
}
