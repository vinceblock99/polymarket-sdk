package trading

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/polymarket/go-sdk/internal/auth"
	"github.com/shopspring/decimal"
)

const ordersTestPrivKey = "ac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80"

func setupOrdersTestClient(t *testing.T, handler http.HandlerFunc) (Client, *httptest.Server) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tick-size":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(TickSize{TickSize: decimal.NewFromFloat(0.01)})
			return
		case "/fee-rate":
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]int{"base_fee": 0})
			return
		default:
			handler(w, r)
		}
	}))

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
		Secret:     base64.URLEncoding.EncodeToString([]byte("test-secret")),
		Passphrase: "test-passphrase",
	}

	client, err := NewTradingClientWithCredentials(context.Background(), config, ordersTestPrivKey, creds)
	if err != nil {
		t.Fatalf("Failed to create client: %v", err)
	}

	return client, server
}

// TestGetOrder 测试获取单个订单
func TestGetOrder(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		// 验证路径
		if r.URL.Path != "/data/order/order-123" {
			t.Errorf("Expected path /data/order/order-123, got %s", r.URL.Path)
		}
		// 验证方法
		if r.Method != http.MethodGet {
			t.Errorf("Expected GET method, got %s", r.Method)
		}
		// 验证认证头
		if r.Header.Get("POLY_API_KEY") != "test-api-key" {
			t.Errorf("Missing or invalid POLY_API_KEY header")
		}

		order := OrderQuery{
			ID:           "order-123",
			Market:       "market-456",
			AssetID:      "asset-789",
			Side:         OrderSideBuy,
			Price:        decimal.NewFromFloat(0.55),
			OriginalSize: decimal.NewFromInt(100),
			SizeMatched:  decimal.NewFromInt(50),
			Status:       OrderStatusLive,
			Owner:        "0xf39fd6e51aad88f6f4ce6ab8827279cfffb92266",
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(order)
	})
	defer server.Close()

	order, err := client.GetOrder(context.Background(), "order-123")
	if err != nil {
		t.Fatalf("GetOrder() error: %v", err)
	}
	if order.ID != "order-123" {
		t.Errorf("OrderQuery ID = %s, expected order-123", order.ID)
	}
	if order.Side != OrderSideBuy {
		t.Errorf("OrderQuery Side = %s, expected BUY", order.Side)
	}
	if !order.Price.Equal(decimal.NewFromFloat(0.55)) {
		t.Errorf("OrderQuery Price = %s, expected 0.55", order.Price)
	}
}

// TestGetOrderEmptyID 测试空订单 ID
func TestGetOrderEmptyID(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with empty ID")
	})
	defer server.Close()

	_, err := client.GetOrder(context.Background(), "")
	if err == nil {
		t.Error("GetOrder() should fail with empty order ID")
	}
	if !strings.Contains(err.Error(), "order ID is required") {
		t.Errorf("Expected 'order ID is required' error, got: %v", err)
	}
}

// TestGetOrders 测试查询订单列表
func TestGetOrders(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		// 验证路径（修复：应该是 /data/orders）
		if r.URL.Path != "/data/orders" {
			t.Errorf("Expected path /data/orders, got %s", r.URL.Path)
		}
		// 验证默认游标
		if r.URL.Query().Get("next_cursor") != "MA==" {
			t.Errorf("Expected next_cursor=MA==, got %s", r.URL.Query().Get("next_cursor"))
		}
		// 验证认证头
		if r.Header.Get("POLY_API_KEY") == "" {
			t.Error("Missing POLY_API_KEY header")
		}

		// 返回分页响应（修复：应该返回对象而不是数组）
		response := OrdersQueryResponse{
			Data: []*OrderQuery{
				{ID: "order-1", Status: OrderStatusLive, Side: OrderSideBuy},
				{ID: "order-2", Status: OrderStatusLive, Side: OrderSideSell},
			},
			NextCursor: "LTE=", // 示例游标
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	orders, err := client.GetOrders(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetOrders() error: %v", err)
	}
	if len(orders) != 2 {
		t.Errorf("Expected 2 orders, got %d", len(orders))
	}
	if orders[0].ID != "order-1" {
		t.Errorf("First order ID = %s, expected order-1", orders[0].ID)
	}
}

// TestGetOrdersWithParams 测试带参数查询订单
func TestGetOrdersWithParams(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		// 验证查询参数
		if r.URL.Query().Get("market") != "market-123" {
			t.Errorf("Expected market=market-123, got %s", r.URL.Query().Get("market"))
		}
		if r.URL.Query().Get("side") != "BUY" {
			t.Errorf("Expected side=BUY, got %s", r.URL.Query().Get("side"))
		}
		if r.URL.Query().Get("status") != "LIVE" {
			t.Errorf("Expected status=LIVE, got %s", r.URL.Query().Get("status"))
		}
		if r.URL.Query().Get("limit") != "10" {
			t.Errorf("Expected limit=10, got %s", r.URL.Query().Get("limit"))
		}

		response := OrdersQueryResponse{
			Data:       []*OrderQuery{},
			NextCursor: "END",
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	params := &OrdersQueryParams{
		Market: "market-123",
		Side:   "BUY",
		Status: "LIVE",
		Limit:  10,
	}
	orders, err := client.GetOrders(context.Background(), params)
	if err != nil {
		t.Fatalf("GetOrders() error: %v", err)
	}
	if orders == nil {
		t.Error("Orders should not be nil")
	}
}

// TestGetOrdersWithPagination 测试分页查询
func TestGetOrdersWithPagination(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		cursor := r.URL.Query().Get("next_cursor")

		var response OrdersQueryResponse
		if cursor == "MA==" {
			// 第一页
			response = OrdersQueryResponse{
				Data: []*OrderQuery{
					{ID: "order-1", Status: OrderStatusLive},
				},
				NextCursor: "page2",
			}
		} else if cursor == "page2" {
			// 第二页
			response = OrdersQueryResponse{
				Data: []*OrderQuery{
					{ID: "order-2", Status: OrderStatusLive},
				},
				NextCursor: "END",
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	// 测试第一页
	page1, err := client.GetOrders(context.Background(), nil)
	if err != nil {
		t.Fatalf("GetOrders() page 1 error: %v", err)
	}
	if len(page1) != 1 || page1[0].ID != "order-1" {
		t.Error("Page 1 data incorrect")
	}

	// 测试第二页
	params := &OrdersQueryParams{NextCursor: "page2"}
	page2, err := client.GetOrders(context.Background(), params)
	if err != nil {
		t.Fatalf("GetOrders() page 2 error: %v", err)
	}
	if len(page2) != 1 || page2[0].ID != "order-2" {
		t.Error("Page 2 data incorrect")
	}
}

// TestGetOpenOrders 测试获取所有活跃订单
func TestGetOpenOrders(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/data/orders" {
			t.Errorf("Expected path /data/orders, got %s", r.URL.Path)
		}

		response := OrdersQueryResponse{
			Data: []*OrderQuery{
				{ID: "order-1", Status: OrderStatusLive},
			},
			NextCursor: "END",
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	orders, err := client.GetOpenOrders(context.Background())
	if err != nil {
		t.Fatalf("GetOpenOrders() error: %v", err)
	}
	if len(orders) != 1 {
		t.Errorf("Expected 1 order, got %d", len(orders))
	}
}

// TestCreateOrder 测试创建订单
func TestCreateOrder(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/order" {
			t.Errorf("Expected path /order, got %s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("Expected POST method, got %s", r.Method)
		}

		// 验证请求体
		var req PostOrderRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("Failed to decode request: %v", err)
		}
		if req.OrderType != OrderTypeGTC {
			t.Errorf("Expected order type GTC, got %s", req.OrderType)
		}
		if req.Order == nil {
			t.Error("OrderQuery should not be nil")
		}

		response := PostOrderResponse{
			Success: true,
			OrderID: "new-order-123",
			Status:  "LIVE",
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	})
	defer server.Close()

	req := &CreateOrderRequest{
		TokenID: "12345",
		Side:    OrderSideBuy,
		Price:   decimal.NewFromFloat(0.5),
		Size:    decimal.NewFromInt(10),
		Type:    OrderTypeGTC,
	}

	resp, err := client.CreateOrder(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateOrder() error: %v", err)
	}
	if !resp.Success {
		t.Error("Expected success=true")
	}
	if resp.OrderID != "new-order-123" {
		t.Errorf("OrderID = %s, expected new-order-123", resp.OrderID)
	}
}

// TestCreateOrders 测试批量创建订单
func TestCreateOrders(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/orders" {
			t.Errorf("Expected path /orders, got %s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("Expected POST method, got %s", r.Method)
		}

		// 验证请求体
		var reqs []*PostOrderRequest
		if err := json.NewDecoder(r.Body).Decode(&reqs); err != nil {
			t.Errorf("Failed to decode request: %v", err)
		}
		if len(reqs) != 2 {
			t.Errorf("Expected 2 orders, got %d", len(reqs))
		}

		responses := []*PostOrderResponse{
			{Success: true, OrderID: "order-1", Status: "LIVE"},
			{Success: true, OrderID: "order-2", Status: "LIVE"},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(responses)
	})
	defer server.Close()

	reqs := []*CreateOrderRequest{
		{
			TokenID: "12345",
			Side:    OrderSideBuy,
			Price:   decimal.NewFromFloat(0.5),
			Size:    decimal.NewFromInt(10),
		},
		{
			TokenID: "12345",
			Side:    OrderSideSell,
			Price:   decimal.NewFromFloat(0.6),
			Size:    decimal.NewFromInt(10),
		},
	}

	responses, err := client.CreateOrders(context.Background(), reqs)
	if err != nil {
		t.Fatalf("CreateOrders() error: %v", err)
	}
	if len(responses) != 2 {
		t.Errorf("Expected 2 responses, got %d", len(responses))
	}
	if responses[0].OrderID != "order-1" {
		t.Errorf("First order ID = %s, expected order-1", responses[0].OrderID)
	}
}

// TestCreateOrdersEmpty 测试空订单列表
func TestCreateOrdersEmpty(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with empty orders")
	})
	defer server.Close()

	resp, err := client.CreateOrders(context.Background(), []*CreateOrderRequest{})
	if err != nil {
		t.Fatalf("CreateOrders() error: %v", err)
	}
	if resp != nil {
		t.Error("Response should be nil for empty orders")
	}
}

// TestCreateOrdersTooMany 测试订单数量超过限制
func TestCreateOrdersTooMany(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with too many orders")
	})
	defer server.Close()

	reqs := make([]*CreateOrderRequest, 20)
	for i := range reqs {
		reqs[i] = &CreateOrderRequest{
			TokenID: "12345",
			Side:    OrderSideBuy,
			Price:   decimal.NewFromFloat(0.5),
			Size:    decimal.NewFromInt(10),
		}
	}

	_, err := client.CreateOrders(context.Background(), reqs)
	if err == nil {
		t.Error("CreateOrders() should fail with more than 15 orders")
	}
	if !strings.Contains(err.Error(), "maximum 15 orders") {
		t.Errorf("Expected 'maximum 15 orders' error, got: %v", err)
	}
}

// TestCancelOrder 测试取消单个订单
func TestCancelOrder(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/order" {
			t.Errorf("Expected path /order, got %s", r.URL.Path)
		}
		if r.Method != http.MethodDelete {
			t.Errorf("Expected DELETE method, got %s", r.Method)
		}
		var body CancelOrderRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("Failed to decode request: %v", err)
		}
		if body.OrderID != "order-123" {
			t.Errorf("Expected orderID=order-123, got %s", body.OrderID)
		}
		// 验证认证头
		if r.Header.Get("POLY_SIGNATURE") == "" {
			t.Error("Missing POLY_SIGNATURE header")
		}

		w.WriteHeader(http.StatusNoContent)
	})
	defer server.Close()

	_, err := client.CancelOrder(context.Background(), "order-123")
	if err != nil {
		t.Fatalf("CancelOrder() error: %v", err)
	}
}

// TestCancelOrderNotFoundNotOpen treats 404 as canceled when not open
func TestCancelOrderNotFoundNotOpen(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body CancelOrderRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("Failed to decode request: %v", err)
		}
		if body.OrderID != "order-404" {
			t.Errorf("Expected orderID=order-404, got %s", body.OrderID)
		}
		w.WriteHeader(http.StatusNotFound)
	})
	defer server.Close()

	_, err := client.CancelOrder(context.Background(), "order-404")
	if err == nil {
		t.Fatalf("CancelOrder() should fail with 404")
	}
}

func TestCancelOrderNotFoundFallbackID(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var body CancelOrderRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("Failed to decode request: %v", err)
		}
		if body.OrderID != "order-404" {
			t.Errorf("Expected orderID=order-404, got %s", body.OrderID)
		}
		w.WriteHeader(http.StatusNotFound)
	})
	defer server.Close()

	_, err := client.CancelOrder(context.Background(), "order-404")
	if err == nil {
		t.Fatalf("CancelOrder() should fail with 404")
	}
}

// TestCancelOrderEmptyID 测试空订单 ID
func TestCancelOrderEmptyID(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with empty ID")
	})
	defer server.Close()

	_, err := client.CancelOrder(context.Background(), "")
	if err == nil {
		t.Error("CancelOrder() should fail with empty order ID")
	}
}

// TestCancelOrders 测试批量取消订单
func TestCancelOrders(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/orders" {
			t.Errorf("Expected path /orders, got %s", r.URL.Path)
		}
		if r.Method != http.MethodDelete {
			t.Errorf("Expected DELETE method, got %s", r.Method)
		}

		var body []string
		json.NewDecoder(r.Body).Decode(&body)
		if len(body) != 2 {
			t.Errorf("Expected 2 order IDs, got %d", len(body))
		}

		resp := CancelResponse{
			Canceled:    []string{"order-1", "order-2"},
			NotCanceled: map[string]string{},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
	defer server.Close()

	resp, err := client.CancelOrders(context.Background(), []string{"order-1", "order-2"})
	if err != nil {
		t.Fatalf("CancelOrders() error: %v", err)
	}
	if len(resp.Canceled) != 2 {
		t.Errorf("Expected 2 canceled orders, got %d", len(resp.Canceled))
	}
}

// TestCancelOrdersWithPartialSuccess 测试部分成功的批量取消
func TestCancelOrdersWithPartialSuccess(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		resp := CancelResponse{
			Canceled:    []string{"order-1"},
			NotCanceled: map[string]string{"order-2": "some reason"},
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
	defer server.Close()

	resp, err := client.CancelOrders(context.Background(), []string{"order-1", "order-2"})
	if err != nil {
		t.Fatalf("CancelOrders() error: %v", err)
	}
	if len(resp.Canceled) != 1 {
		t.Errorf("Expected 1 canceled order, got %d", len(resp.Canceled))
	}
	if len(resp.NotCanceled) != 1 {
		t.Errorf("Expected 1 not canceled order, got %d", len(resp.NotCanceled))
	}
}

// TestCancelOrdersEmpty 测试空订单列表
func TestCancelOrdersEmpty(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with empty order IDs")
	})
	defer server.Close()

	resp, err := client.CancelOrders(context.Background(), []string{})
	if err != nil {
		t.Fatalf("CancelOrders() error: %v", err)
	}
	if resp != nil {
		t.Error("Response should be nil for empty order IDs")
	}
}

// TestCancelOrdersByMarket 测试按市场取消订单
func TestCancelOrdersByMarket(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cancel-market-orders" {
			t.Errorf("Expected path /cancel-market-orders, got %s", r.URL.Path)
		}
		if r.Method != http.MethodDelete {
			t.Errorf("Expected DELETE method, got %s", r.Method)
		}

		var body BatchCancelRequest
		json.NewDecoder(r.Body).Decode(&body)
		if body.Market != "market-123" {
			t.Errorf("Expected market=market-123, got %s", body.Market)
		}
		if body.OrderIDs != nil {
			t.Error("OrderIDs should be nil when canceling by market")
		}

		resp := CancelResponse{Canceled: []string{"order-1", "order-2"}}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
	defer server.Close()

	resp, err := client.CancelOrdersByMarket(context.Background(), "market-123")
	if err != nil {
		t.Fatalf("CancelOrdersByMarket() error: %v", err)
	}
	if len(resp.Canceled) != 2 {
		t.Errorf("Expected 2 canceled orders, got %d", len(resp.Canceled))
	}
}

// TestCancelOrdersByMarketEmpty 测试空市场 ID
func TestCancelOrdersByMarketEmpty(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with empty market ID")
	})
	defer server.Close()

	_, err := client.CancelOrdersByMarket(context.Background(), "")
	if err == nil {
		t.Error("CancelOrdersByMarket() should fail with empty market ID")
	}
}

// TestCancelOrdersByAsset 测试按资产取消订单
func TestCancelOrdersByAsset(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cancel-market-orders" {
			t.Errorf("Expected path /cancel-market-orders, got %s", r.URL.Path)
		}
		var body BatchCancelRequest
		json.NewDecoder(r.Body).Decode(&body)
		if body.AssetID != "asset-123" {
			t.Errorf("Expected asset_id=asset-123, got %s", body.AssetID)
		}

		resp := CancelResponse{Canceled: []string{"order-1"}}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
	defer server.Close()

	resp, err := client.CancelOrdersByAsset(context.Background(), "asset-123")
	if err != nil {
		t.Fatalf("CancelOrdersByAsset() error: %v", err)
	}
	if len(resp.Canceled) != 1 {
		t.Errorf("Expected 1 canceled order, got %d", len(resp.Canceled))
	}
}

// TestCancelOrdersByAssetEmpty 测试空资产 ID
func TestCancelOrdersByAssetEmpty(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("Request should not be made with empty asset ID")
	})
	defer server.Close()

	_, err := client.CancelOrdersByAsset(context.Background(), "")
	if err == nil {
		t.Error("CancelOrdersByAsset() should fail with empty asset ID")
	}
}

// TestCancelAllOrders 测试取消所有订单
func TestCancelAllOrders(t *testing.T) {
	client, server := setupOrdersTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cancel-all" {
			t.Errorf("Expected path /cancel-all, got %s", r.URL.Path)
		}
		if r.Method != http.MethodDelete {
			t.Errorf("Expected DELETE method, got %s", r.Method)
		}

		w.WriteHeader(http.StatusNoContent)
	})
	defer server.Close()

	_, err := client.CancelAllOrders(context.Background())
	if err != nil {
		t.Fatalf("CancelAllOrders() error: %v", err)
	}
}

// TestOrderHelperMethods 测试订单辅助方法
func TestOrderHelperMethods(t *testing.T) {
	order := &OrderQuery{
		OriginalSize: decimal.NewFromInt(100),
		SizeMatched:  decimal.NewFromInt(60),
		Status:       OrderStatusLive,
	}

	// 测试 GetRemainingSize
	remaining := order.GetRemainingSize()
	if !remaining.Equal(decimal.NewFromInt(40)) {
		t.Errorf("GetRemainingSize() = %s, expected 40", remaining)
	}

	// 测试 IsFilled (未完全成交)
	if order.IsFilled() {
		t.Error("IsFilled() should return false for partially filled order")
	}

	// 测试 IsFilled (完全成交)
	order.SizeMatched = decimal.NewFromInt(100)
	if !order.IsFilled() {
		t.Error("IsFilled() should return true for fully filled order")
	}

	// 测试 IsActive
	if !order.IsActive() {
		t.Error("IsActive() should return true for LIVE order")
	}

	order.Status = OrderStatusMatched
	if order.IsActive() {
		t.Error("IsActive() should return false for MATCHED order")
	}

	order.Status = OrderStatusDelayed
	if !order.IsActive() {
		t.Error("IsActive() should return true for DELAYED order")
	}
}
