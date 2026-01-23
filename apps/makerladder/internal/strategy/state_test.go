package strategy

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestState_String tests state string representation
func TestState_String(t *testing.T) {
	tests := []struct {
		state    State
		expected string
	}{
		{StateInit, "INIT"},
		{StateOpening, "OPENING"},
		{StateRunning, "RUNNING"},
		{StateHedging, "HEDGING"},
		{StateEndGame, "ENDGAME"},
		{StateWaitingNextMarket, "WAITING_NEXT_MARKET"},
		{StateMarketSwitch, "MARKET_SWITCH"},
		{StateStopped, "STOPPED"},
		{State(999), "UNKNOWN"},
	}

	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			assert.Equal(t, tt.expected, tt.state.String())
		})
	}
}

// TestState_CanTransitionTo_FromInit tests transitions from INIT state
func TestState_CanTransitionTo_FromInit(t *testing.T) {
	tests := []struct {
		next     State
		expected bool
	}{
		{StateInit, false},
		{StateOpening, true},
		{StateRunning, false},
		{StateHedging, false},
		{StateEndGame, false},
		{StateWaitingNextMarket, true}, // New: when started too late for opening
		{StateMarketSwitch, false},
		{StateStopped, true},
	}

	for _, tt := range tests {
		t.Run(tt.next.String(), func(t *testing.T) {
			assert.Equal(t, tt.expected, StateInit.CanTransitionTo(tt.next),
				"INIT -> %s should be %v", tt.next.String(), tt.expected)
		})
	}
}

// TestState_CanTransitionTo_FromOpening tests transitions from OPENING state
func TestState_CanTransitionTo_FromOpening(t *testing.T) {
	tests := []struct {
		next     State
		expected bool
	}{
		{StateInit, false},
		{StateOpening, false},
		{StateRunning, true},
		{StateHedging, true},
		{StateEndGame, true},
		{StateMarketSwitch, false},
		{StateStopped, true},
	}

	for _, tt := range tests {
		t.Run(tt.next.String(), func(t *testing.T) {
			assert.Equal(t, tt.expected, StateOpening.CanTransitionTo(tt.next),
				"OPENING -> %s should be %v", tt.next.String(), tt.expected)
		})
	}
}

// TestState_CanTransitionTo_FromRunning tests transitions from RUNNING state
func TestState_CanTransitionTo_FromRunning(t *testing.T) {
	tests := []struct {
		next     State
		expected bool
	}{
		{StateInit, false},
		{StateOpening, false},
		{StateRunning, false},
		{StateHedging, true},
		{StateEndGame, true},
		{StateMarketSwitch, false},
		{StateStopped, true},
	}

	for _, tt := range tests {
		t.Run(tt.next.String(), func(t *testing.T) {
			assert.Equal(t, tt.expected, StateRunning.CanTransitionTo(tt.next),
				"RUNNING -> %s should be %v", tt.next.String(), tt.expected)
		})
	}
}

// TestState_CanTransitionTo_FromHedging tests transitions from HEDGING state
func TestState_CanTransitionTo_FromHedging(t *testing.T) {
	tests := []struct {
		next     State
		expected bool
	}{
		{StateInit, false},
		{StateOpening, false},
		{StateRunning, true},
		{StateHedging, false},
		{StateEndGame, true},
		{StateMarketSwitch, false},
		{StateStopped, true},
	}

	for _, tt := range tests {
		t.Run(tt.next.String(), func(t *testing.T) {
			assert.Equal(t, tt.expected, StateHedging.CanTransitionTo(tt.next),
				"HEDGING -> %s should be %v", tt.next.String(), tt.expected)
		})
	}
}

// TestState_CanTransitionTo_FromEndGame tests transitions from ENDGAME state
func TestState_CanTransitionTo_FromEndGame(t *testing.T) {
	tests := []struct {
		next     State
		expected bool
	}{
		{StateInit, false},
		{StateOpening, false},
		{StateRunning, false},
		{StateHedging, false},
		{StateEndGame, false},
		{StateMarketSwitch, true},
		{StateStopped, true},
	}

	for _, tt := range tests {
		t.Run(tt.next.String(), func(t *testing.T) {
			assert.Equal(t, tt.expected, StateEndGame.CanTransitionTo(tt.next),
				"ENDGAME -> %s should be %v", tt.next.String(), tt.expected)
		})
	}
}

// TestState_CanTransitionTo_FromWaitingNextMarket tests transitions from WAITING_NEXT_MARKET state
func TestState_CanTransitionTo_FromWaitingNextMarket(t *testing.T) {
	tests := []struct {
		next     State
		expected bool
	}{
		{StateInit, false},
		{StateOpening, false},
		{StateRunning, false},
		{StateHedging, false},
		{StateEndGame, false},
		{StateWaitingNextMarket, false},
		{StateMarketSwitch, true},
		{StateStopped, true},
	}

	for _, tt := range tests {
		t.Run(tt.next.String(), func(t *testing.T) {
			assert.Equal(t, tt.expected, StateWaitingNextMarket.CanTransitionTo(tt.next),
				"WAITING_NEXT_MARKET -> %s should be %v", tt.next.String(), tt.expected)
		})
	}
}

// TestState_CanTransitionTo_FromMarketSwitch tests transitions from MARKET_SWITCH state
func TestState_CanTransitionTo_FromMarketSwitch(t *testing.T) {
	tests := []struct {
		next     State
		expected bool
	}{
		{StateInit, true},
		{StateOpening, false},
		{StateRunning, false},
		{StateHedging, false},
		{StateEndGame, false},
		{StateWaitingNextMarket, false},
		{StateMarketSwitch, false},
		{StateStopped, true},
	}

	for _, tt := range tests {
		t.Run(tt.next.String(), func(t *testing.T) {
			assert.Equal(t, tt.expected, StateMarketSwitch.CanTransitionTo(tt.next),
				"MARKET_SWITCH -> %s should be %v", tt.next.String(), tt.expected)
		})
	}
}

// TestState_CanTransitionTo_FromStopped tests transitions from STOPPED state (terminal)
func TestState_CanTransitionTo_FromStopped(t *testing.T) {
	allStates := []State{
		StateInit,
		StateOpening,
		StateRunning,
		StateHedging,
		StateEndGame,
		StateWaitingNextMarket,
		StateMarketSwitch,
		StateStopped,
	}

	for _, next := range allStates {
		t.Run(next.String(), func(t *testing.T) {
			assert.False(t, StateStopped.CanTransitionTo(next),
				"STOPPED should not transition to any state")
		})
	}
}

// TestState_CanTransitionTo_UnknownState tests unknown state transitions
func TestState_CanTransitionTo_UnknownState(t *testing.T) {
	unknownState := State(999)

	allStates := []State{
		StateInit,
		StateOpening,
		StateRunning,
		StateHedging,
		StateEndGame,
		StateWaitingNextMarket,
		StateMarketSwitch,
		StateStopped,
	}

	for _, next := range allStates {
		t.Run(next.String(), func(t *testing.T) {
			assert.False(t, unknownState.CanTransitionTo(next),
				"Unknown state should not transition to any state")
		})
	}
}

// TestState_FullLifecycle tests a typical state machine lifecycle
func TestState_FullLifecycle(t *testing.T) {
	// Normal lifecycle: INIT -> OPENING -> RUNNING -> ENDGAME -> MARKET_SWITCH -> INIT
	transitions := []struct {
		from State
		to   State
	}{
		{StateInit, StateOpening},
		{StateOpening, StateRunning},
		{StateRunning, StateEndGame},
		{StateEndGame, StateMarketSwitch},
		{StateMarketSwitch, StateInit},
	}

	for _, tt := range transitions {
		assert.True(t, tt.from.CanTransitionTo(tt.to),
			"%s -> %s should be valid", tt.from.String(), tt.to.String())
	}
}

// TestState_HedgingCycle tests hedging state transitions
func TestState_HedgingCycle(t *testing.T) {
	// RUNNING can enter HEDGING when there's net exposure
	assert.True(t, StateRunning.CanTransitionTo(StateHedging))

	// HEDGING can return to RUNNING when balanced
	assert.True(t, StateHedging.CanTransitionTo(StateRunning))

	// HEDGING can also go to ENDGAME
	assert.True(t, StateHedging.CanTransitionTo(StateEndGame))
}

// TestState_GracefulShutdown tests that all states can transition to STOPPED
func TestState_GracefulShutdown(t *testing.T) {
	nonTerminalStates := []State{
		StateInit,
		StateOpening,
		StateRunning,
		StateHedging,
		StateEndGame,
		StateWaitingNextMarket,
		StateMarketSwitch,
	}

	for _, state := range nonTerminalStates {
		t.Run(state.String(), func(t *testing.T) {
			assert.True(t, state.CanTransitionTo(StateStopped),
				"%s should be able to transition to STOPPED", state.String())
		})
	}
}

// TestState_NoSelfTransition tests that states cannot transition to themselves
func TestState_NoSelfTransition(t *testing.T) {
	allStates := []State{
		StateInit,
		StateOpening,
		StateRunning,
		StateHedging,
		StateEndGame,
		StateWaitingNextMarket,
		StateMarketSwitch,
		StateStopped,
	}

	for _, state := range allStates {
		t.Run(state.String(), func(t *testing.T) {
			assert.False(t, state.CanTransitionTo(state),
				"%s should not transition to itself", state.String())
		})
	}
}

// TestState_Constants tests state constant values
func TestState_Constants(t *testing.T) {
	// Ensure states are distinct
	states := []State{
		StateInit,
		StateOpening,
		StateRunning,
		StateHedging,
		StateEndGame,
		StateWaitingNextMarket,
		StateMarketSwitch,
		StateStopped,
	}

	seen := make(map[State]bool)
	for _, state := range states {
		assert.False(t, seen[state], "State %s (%d) is duplicated", state.String(), state)
		seen[state] = true
	}
}

// TestState_IotaOrder tests that states are defined with iota in expected order
func TestState_IotaOrder(t *testing.T) {
	assert.Equal(t, State(0), StateInit)
	assert.Equal(t, State(1), StateOpening)
	assert.Equal(t, State(2), StateRunning)
	assert.Equal(t, State(3), StateHedging)
	assert.Equal(t, State(4), StateEndGame)
	assert.Equal(t, State(5), StateWaitingNextMarket)
	assert.Equal(t, State(6), StateMarketSwitch)
	assert.Equal(t, State(7), StateStopped)
}

// TestState_LateStartScenario tests the late start scenario
func TestState_LateStartScenario(t *testing.T) {
	// When service starts too late:
	// INIT -> WAITING_NEXT_MARKET (too late for opening) -> MARKET_SWITCH (market ended) -> INIT (next market)
	transitions := []struct {
		from State
		to   State
	}{
		{StateInit, StateWaitingNextMarket},
		{StateWaitingNextMarket, StateMarketSwitch},
		{StateMarketSwitch, StateInit},
	}

	for _, tt := range transitions {
		assert.True(t, tt.from.CanTransitionTo(tt.to),
			"%s -> %s should be valid", tt.from.String(), tt.to.String())
	}
}
