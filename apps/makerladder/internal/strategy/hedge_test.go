package strategy

import (
	"testing"
	"time"
)

func TestCalcProgressLinear(t *testing.T) {
	total := 10 * time.Second
	remaining := 5 * time.Second
	progress := calcProgress("linear", remaining, total)
	if progress < 0.49 || progress > 0.51 {
		t.Fatalf("expected ~0.5, got %f", progress)
	}
}

func TestCalcProgressExponential(t *testing.T) {
	total := 10 * time.Second
	remaining := 5 * time.Second
	linear := calcProgress("linear", remaining, total)
	expo := calcProgress("exponential", remaining, total)
	if expo <= linear {
		t.Fatalf("expected exponential progress > linear, got %f <= %f", expo, linear)
	}
}
