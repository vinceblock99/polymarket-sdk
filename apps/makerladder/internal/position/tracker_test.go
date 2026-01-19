package position

import (
	"testing"

	"github.com/shopspring/decimal"
)

func TestTrackerApplyTradeBuySell(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", 10, decimal.NewFromFloat(0.30))
	tracker.ApplyTrade("UP", "BUY", 5, decimal.NewFromFloat(0.20))

	if tracker.UpSize() != 15 {
		t.Fatalf("expected up size 15, got %d", tracker.UpSize())
	}

	expectedAvg := decimal.NewFromFloat(0.30).Mul(decimal.NewFromInt(10)).
		Add(decimal.NewFromFloat(0.20).Mul(decimal.NewFromInt(5))).
		Div(decimal.NewFromInt(15))
	if !tracker.UpAvg().Equal(expectedAvg) {
		t.Fatalf("expected avg %s, got %s", expectedAvg.String(), tracker.UpAvg().String())
	}

	tracker.ApplyTrade("UP", "SELL", 10, decimal.NewFromFloat(0.50))
	if tracker.UpSize() != 5 {
		t.Fatalf("expected up size 5, got %d", tracker.UpSize())
	}

	tracker.ApplyTrade("UP", "SELL", 5, decimal.NewFromFloat(0.50))
	if tracker.UpSize() != 0 {
		t.Fatalf("expected up size 0, got %d", tracker.UpSize())
	}
	if !tracker.UpAvg().Equal(decimal.Zero) {
		t.Fatalf("expected avg reset to 0, got %s", tracker.UpAvg().String())
	}
}

func TestTrackerNetPosition(t *testing.T) {
	tracker := NewTracker()

	tracker.ApplyTrade("UP", "BUY", 8, decimal.NewFromFloat(0.25))
	tracker.ApplyTrade("DOWN", "BUY", 3, decimal.NewFromFloat(0.70))

	if tracker.GetNetPosition() != 5 {
		t.Fatalf("expected net 5, got %d", tracker.GetNetPosition())
	}

	tracker.ApplyTrade("DOWN", "BUY", 5, decimal.NewFromFloat(0.60))
	if tracker.GetNetPosition() != 0 {
		t.Fatalf("expected net 0, got %d", tracker.GetNetPosition())
	}
	if !tracker.IsBalanced() {
		t.Fatalf("expected balanced position")
	}
}
