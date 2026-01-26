package trading

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
)

func setupTradesTestClient(t *testing.T, handler http.HandlerFunc) (Client, *httptest.Server) {
	server := httptest.NewServer(handler)

	config := &Config{
		Endpoint:               server.URL,
		ChainID:                137,
		Timeout:                5 * time.Second,
		MaxRetries:             0,
		ExchangeAddress:        "0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e",
		NegRiskExchangeAddress: "0xC5d563A36AE78145C45a50134d48A1215220f80a",
		NegRiskAdapterAddress:  "0xd91E80cF2E7be2e162c6513ceD06f1dD0dA35296",
	}

	creds := &auth.Credentials{
		APIKey:     "test-api-key",
		Secret:     base64.StdEncoding.EncodeToString([]byte("test-secret")),
		Passphrase: "test-passphrase",
	}

	client, err := NewTradingClientWithCredentials(context.Background(), config, ordersTestPrivKey, creds)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	return client, server
}

func TestGetTrades(t *testing.T) {
	client, server := setupTradesTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/data/trades" {
			t.Errorf("Expected path /data/trades, got %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("Expected GET method, got %s", r.Method)
		}

		// 必须设置 TraderSide 和 Owner 以通过 isMyTrade 过滤
		trades := []*Trade{
			{
				ID:         "trade-1",
				Market:     "market-123",
				AssetID:    "asset-456",
				Side:       string(OrderSideBuy),
				Price:      "0.55",
				Size:       "100",
				TraderSide: "TAKER",
				Owner:      "test-api-key",
			},
			{
				ID:         "trade-2",
				Market:     "market-123",
				AssetID:    "asset-456",
				Side:       string(OrderSideSell),
				Price:      "0.45",
				Size:       "50",
				TraderSide: "TAKER",
				Owner:      "test-api-key",
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(TradesResponse{Data: trades})
	})
	defer server.Close()

	trades, err := client.GetTrades(context.Background(), nil, 2)
	if err != nil {
		t.Fatalf("GetTrades() error: %v", err)
	}
	if len(trades) != 2 {
		t.Errorf("Expected 2 trades, got %d", len(trades))
	}
}

func TestGetTradesByMarket(t *testing.T) {
	client, server := setupTradesTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("market") != "market-conditionId" {
			t.Errorf("Expected market=market-conditionId, got %s", r.URL.Query().Get("market"))
		}

		trades := []*Trade{
			{ID: "trade-1", Market: "market-conditionId", TraderSide: "TAKER", Owner: "test-api-key"},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(TradesResponse{Data: trades})
	})
	defer server.Close()

	trades, err := client.GetTradesByMarket(context.Background(), "market-conditionId", 50)
	if err != nil {
		t.Fatalf("GetTradesByMarket() error: %v", err)
	}
	if len(trades) != 1 {
		t.Errorf("Expected 1 trade, got %d", len(trades))
	}
}

func TestGetTradesByMarketEmptyID(t *testing.T) {
	client, server := setupTradesTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with empty market ID")
	})
	defer server.Close()

	_, err := client.GetTradesByMarket(context.Background(), "", 50)
	if err == nil {
		t.Error("GetTradesByMarket() should fail with empty market ID")
	}
}

func TestGetTradesByAsset(t *testing.T) {
	client, server := setupTradesTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("asset_id") != "asset-123" {
			t.Errorf("Expected asset_id=asset-123, got %s", r.URL.Query().Get("asset_id"))
		}

		trades := []*Trade{
			{ID: "trade-1", AssetID: "asset-123", TraderSide: "TAKER", Owner: "test-api-key"},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(TradesResponse{Data: trades})
	})
	defer server.Close()

	trades, err := client.GetTradesByAsset(context.Background(), "asset-123", 50)
	if err != nil {
		t.Fatalf("GetTradesByAsset() error: %v", err)
	}
	if len(trades) != 1 {
		t.Errorf("Expected 1 trade, got %d", len(trades))
	}
}

func TestGetTradesByAssetEmptyID(t *testing.T) {
	client, server := setupTradesTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with empty asset ID")
	})
	defer server.Close()

	_, err := client.GetTradesByAsset(context.Background(), "", 50)
	if err == nil {
		t.Error("GetTradesByAsset() should fail with empty asset ID")
	}
}

func TestGetTradesByTimeRange(t *testing.T) {
	client, server := setupTradesTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("after") != "2024-01-01" {
			t.Errorf("Expected after=2024-01-01, got %s", r.URL.Query().Get("after"))
		}
		if r.URL.Query().Get("before") != "2024-12-31" {
			t.Errorf("Expected before=2024-12-31, got %s", r.URL.Query().Get("before"))
		}

		trades := []*Trade{
			{ID: "trade-1", TraderSide: "TAKER", Owner: "test-api-key"},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(TradesResponse{Data: trades})
	})
	defer server.Close()

	trades, err := client.GetTradesByTimeRange(context.Background(), "2024-01-01", "2024-12-31", 100)
	if err != nil {
		t.Fatalf("GetTradesByTimeRange() error: %v", err)
	}
	if len(trades) != 1 {
		t.Errorf("Expected 1 trade, got %d", len(trades))
	}
}
