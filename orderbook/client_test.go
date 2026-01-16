package orderbook

import (
	"testing"

	"github.com/shopspring/decimal"
)

func newTestClientWithBook(t *testing.T) *Client {
	ob := NewOrderBook("token-1")
	snapshot := &BookMessage{
		Market: "market-1",
		Hash:   "hash-1",
		Bids: []RawOrderSummary{
			{Price: "1.20", Size: "10"},
			{Price: "1.00", Size: "5"},
		},
		Asks: []RawOrderSummary{
			{Price: "1.30", Size: "7"},
			{Price: "1.50", Size: "8"},
		},
	}

	if !ob.ApplyBookSnapshot(snapshot, 1_000) {
		t.Fatalf("ApplyBookSnapshot failed")
	}

	m := NewManager(DefaultConfig())
	m.orderBooks["token-1"] = ob

	client := NewClient(nil)
	client.manager = m
	client.started = true

	return client
}

func TestClientBestPrices(t *testing.T) {
	client := newTestClientWithBook(t)

	bid, err := client.GetBestBid("token-1")
	if err != nil {
		t.Fatalf("GetBestBid error: %v", err)
	}
	if !bid.Price.Equal(decimal.RequireFromString("1.20")) || !bid.Size.Equal(decimal.RequireFromString("10")) {
		t.Fatalf("unexpected best bid: %+v", bid)
	}

	ask, err := client.GetBestAsk("token-1")
	if err != nil {
		t.Fatalf("GetBestAsk error: %v", err)
	}
	if !ask.Price.Equal(decimal.RequireFromString("1.30")) || !ask.Size.Equal(decimal.RequireFromString("7")) {
		t.Fatalf("unexpected best ask: %+v", ask)
	}

	bbo, err := client.GetBBO("token-1")
	if err != nil {
		t.Fatalf("GetBBO error: %v", err)
	}
	if !bbo.BestBid.Price.Equal(decimal.RequireFromString("1.20")) || !bbo.BestAsk.Price.Equal(decimal.RequireFromString("1.30")) {
		t.Fatalf("unexpected BBO: %+v", bbo)
	}

	spread, err := client.GetSpread("token-1")
	if err != nil {
		t.Fatalf("GetSpread error: %v", err)
	}
	if !spread.Equal(decimal.RequireFromString("0.10")) {
		t.Fatalf("unexpected spread: %s", spread)
	}
}

func TestClientDepthAndScan(t *testing.T) {
	client := newTestClientWithBook(t)

	bids, asks, err := client.GetDepth("token-1", 1)
	if err != nil {
		t.Fatalf("GetDepth error: %v", err)
	}
	if len(bids) != 1 || len(asks) != 1 {
		t.Fatalf("unexpected depth sizes: bids=%d asks=%d", len(bids), len(asks))
	}

	scan, err := client.ScanAsksBelow("token-1", decimal.RequireFromString("1.35"))
	if err != nil {
		t.Fatalf("ScanAsksBelow error: %v", err)
	}
	if !scan.TotalSize.Equal(decimal.RequireFromString("7")) || !scan.AvgPrice.Equal(decimal.RequireFromString("1.30")) {
		t.Fatalf("unexpected scan result: %+v", scan)
	}
}

func TestClientSimulateBuy(t *testing.T) {
	client := newTestClientWithBook(t)

	res, err := client.SimulateBuyAsks("token-1", decimal.RequireFromString("5"))
	if err != nil {
		t.Fatalf("SimulateBuyAsks error: %v", err)
	}
	if !res.IsFullFill {
		t.Fatalf("expected full fill, got partial: %+v", res)
	}
	if !res.AvgPrice.Equal(decimal.RequireFromString("1.30")) {
		t.Fatalf("unexpected avg price: %s", res.AvgPrice)
	}
	if !res.FilledSize.Equal(decimal.RequireFromString("5")) {
		t.Fatalf("unexpected filled size: %s", res.FilledSize)
	}
}
