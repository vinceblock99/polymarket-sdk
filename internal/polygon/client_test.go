package polygon

import (
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ============================================================================
// 测试辅助函数
// ============================================================================

// mockRPCServer 创建模拟 Ethereum JSON-RPC 服务器
func mockRPCServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
			ID     int    `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		var result interface{}
		switch req.Method {
		case "eth_chainId":
			result = "0x89" // 137 (Polygon)
		case "eth_estimateGas":
			result = "0x5208"
		case "eth_getCode":
			result = "0x"
		default:
			result = "0x0"
		}

		resp := map[string]interface{}{
			"jsonrpc": "2.0",
			"id":      req.ID,
			"result":  result,
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

// testBuilderConfig 创建测试配置
func testBuilderConfig(rpcURL string) *Config {
	cfg := DefaultConfig()
	cfg.RPCEndpoint = rpcURL
	cfg.BuilderAddress = "0x1234567890123456789012345678901234567890"
	cfg.BuilderAPIKey = "test-api-key"
	cfg.BuilderSecret = base64.URLEncoding.EncodeToString([]byte("test-secret"))
	cfg.BuilderPassphrase = "test-passphrase"
	return cfg
}

// testPrivateKey 测试用私钥 (切勿在生产环境使用)
const testPrivateKey = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// ============================================================================
// 单元测试
// ============================================================================

// TestNewRelayerClient 测试客户端初始化
func TestNewRelayerClient(t *testing.T) {
	rpcServer := mockRPCServer()
	defer rpcServer.Close()

	config := testBuilderConfig(rpcServer.URL)
	client, err := NewRelayerClient(testPrivateKey, 1, config)

	require.NoError(t, err)
	require.NotNil(t, client)
	assert.NotNil(t, client.httpClient)

	// 验证默认值
	assert.Equal(t, "https://relayer-v2.polymarket.com", config.RelayerURL)
	assert.Equal(t, "https://builder-signing-server.vercel.app/sign", config.SignServerURL)
}

// TestGetRelayPayload 测试获取 Relay Payload
func TestGetRelayPayload(t *testing.T) {
	rpcServer := mockRPCServer()
	defer rpcServer.Close()

	t.Run("success", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Contains(t, r.URL.Path, "/relay-payload")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"address":"0x123","nonce":"123"}`))
		}))
		defer server.Close()

		config := testBuilderConfig(rpcServer.URL)
		config.RelayerURL = server.URL

		client, err := NewRelayerClient(testPrivateKey, 1, config)
		require.NoError(t, err)

		payload, err := client.getRelayPayload("PROXY")
		require.NoError(t, err)
		assert.Equal(t, "123", payload.Nonce)
	})

	t.Run("server error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"internal server error"}`))
		}))
		defer server.Close()

		config := testBuilderConfig(rpcServer.URL)
		config.RelayerURL = server.URL

		client, err := NewRelayerClient(testPrivateKey, 1, config)
		require.NoError(t, err)

		_, err = client.getRelayPayload("PROXY")
		assert.Error(t, err)
	})
}

// TestBuildProxyRelayTransaction 测试构建 Relay 交易
func TestBuildProxyRelayTransaction(t *testing.T) {
	rpcServer := mockRPCServer()
	defer rpcServer.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"address":"0x7db63fe6d62eb73fb01f8009416f4c2bb4fbda6a","nonce":"42"}`))
	}))
	defer server.Close()

	config := testBuilderConfig(rpcServer.URL)
	config.RelayerURL = server.URL

	client, err := NewRelayerClient(testPrivateKey, 1, config)
	require.NoError(t, err)

	toAddress := common.HexToAddress("0x4D97DCd97eC945f40cF65F87097ACe5EA0476045")
	relayReq, err := client.buildProxyRelayTransaction(toAddress, []byte{0x01, 0x02}, "split")

	require.NoError(t, err)
	require.NotNil(t, relayReq)
	assert.NotEmpty(t, relayReq.Data)
	assert.NotEmpty(t, relayReq.From)
	assert.Equal(t, "split", relayReq.Metadata)
	assert.Equal(t, "42", relayReq.Nonce)
	assert.Equal(t, "PROXY", relayReq.Type)
	assert.NotEmpty(t, relayReq.Signature)
}

// TestSubmitToRelay 测试提交到 Relay
func TestSubmitToRelay(t *testing.T) {
	rpcServer := mockRPCServer()
	defer rpcServer.Close()

	t.Run("success", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/submit", r.URL.Path)
			assert.Equal(t, "POST", r.Method)
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(&relayerSubmitResponse{
				TransactionHash: "0xabcdef1234567890",
				TransactionID:   "relay-tx-123",
				State:           "pending",
			})
		}))
		defer server.Close()

		config := testBuilderConfig(rpcServer.URL)
		config.RelayerURL = server.URL

		client, err := NewRelayerClient(testPrivateKey, 1, config)
		require.NoError(t, err)

		response, err := client.submitToRelay(&RelaySubmitRequest{
			Data:     "0x1234",
			From:     "0x742d35cc6634c0532925a3b844bc9e7595f0beb",
			Metadata: "split",
		})

		require.NoError(t, err)
		assert.Equal(t, "0xabcdef1234567890", response.TransactionHash)
		assert.Equal(t, "relay-tx-123", response.TransactionID)
	})

	t.Run("error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"bad request"}`))
		}))
		defer server.Close()

		config := testBuilderConfig(rpcServer.URL)
		config.RelayerURL = server.URL

		client, err := NewRelayerClient(testPrivateKey, 1, config)
		require.NoError(t, err)

		_, err = client.submitToRelay(&RelaySubmitRequest{Data: "0x1234"})
		assert.Error(t, err)
	})
}

// TestSplitPositionGaslessValidation 测试参数验证
func TestSplitPositionGaslessValidation(t *testing.T) {
	rpcServer := mockRPCServer()
	defer rpcServer.Close()

	config := testBuilderConfig(rpcServer.URL)
	client, err := NewRelayerClient(testPrivateKey, 1, config)
	require.NoError(t, err)

	// nil amount
	_, err = client.SplitPositionGasless(common.HexToHash("0x1234"), nil)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "amount must be positive")

	// zero amount
	_, err = client.SplitPositionGasless(common.HexToHash("0x1234"), big.NewInt(0))
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "amount must be positive")
}

// TestCreateProxyStructHash 测试签名结构体创建
func TestCreateProxyStructHash(t *testing.T) {
	rpcServer := mockRPCServer()
	defer rpcServer.Close()

	config := testBuilderConfig(rpcServer.URL)
	client, err := NewRelayerClient(testPrivateKey, 1, config)
	require.NoError(t, err)

	structHash, err := client.createProxyStructHash(
		"0x742d35cc6634c0532925a3b844bc9e7595f0beb",
		"0xaB45c5A4B0c941a2F231C04C3f49182e1A254052",
		"0x1234",
		"0", "0", "1000000", "42",
		"0xD216153c06E857cD7f72665E0aF1d7D82172F494",
		"0x7db63fe6d62eb73fb01f8009416f4c2bb4fbda6a",
	)

	require.NoError(t, err)
	assert.Equal(t, 32, len(structHash.Bytes()), "keccak256 hash should be 32 bytes")
}
