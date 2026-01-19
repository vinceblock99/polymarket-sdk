package strategy

// State represents engine lifecycle state.
type State int

const (
	StateInit State = iota
	StateOpening
	StateRunning
	StateEndGame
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
	case StateEndGame:
		return "ENDGAME"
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
		return next == StateRunning || next == StateEndGame || next == StateStopped
	case StateRunning:
		return next == StateEndGame || next == StateStopped
	case StateEndGame:
		return next == StateStopped
	case StateStopped:
		return false
	default:
		return false
	}
}
