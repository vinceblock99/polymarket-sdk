package strategy

// State represents engine lifecycle state.
type State int

const (
	StateInit State = iota
	StateOpening
	StateRunning
	StateHedging // Active hedging (has net exposure)
	StateEndGame
	StateMarketSwitch // Market rotation state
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
	case StateMarketSwitch:
		return "MARKET_SWITCH"
	case StateStopped:
		return "STOPPED"
	default:
		return "UNKNOWN"
	}
}

func (s State) CanTransitionTo(next State) bool {
	switch s {
	case StateInit:
		return next == StateOpening || next == StateStopped
	case StateOpening:
		return next == StateRunning || next == StateHedging || next == StateEndGame || next == StateStopped
	case StateRunning:
		return next == StateHedging || next == StateEndGame || next == StateStopped
	case StateHedging:
		return next == StateRunning || next == StateEndGame || next == StateStopped
	case StateEndGame:
		return next == StateMarketSwitch || next == StateStopped
	case StateMarketSwitch:
		return next == StateInit || next == StateStopped
	case StateStopped:
		return false
	default:
		return false
	}
}
