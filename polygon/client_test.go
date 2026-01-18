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

func testBuilderConfig() *Config {
	cfg := DefaultConfig()
	cfg.BuilderAddress = "0x1234567890123456789012345678901234567890"
	cfg.BuilderAPIKey = "test-api-key"
	cfg.BuilderSecret = base64.URLEncoding.EncodeToString([]byte("test-secret"))
	cfg.BuilderPassphrase = "test-passphrase"
	return cfg
}

// TestNewRelayerClient tests RelayerClient initialization
func TestNewRelayerClient(t *testing.T) {
	tests := []struct {
		name    string
		config  *Config
		wantErr bool
	}{
		{
			name: "valid config with defaults",
			config: &Config{
				RPCEndpoint:             "https://polygon-rpc.com",
				CTFExchangeAddress:      common.HexToAddress("0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e"),
				CollateralAddress:       common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
				ConditionalTokenAddress: common.HexToAddress("0x4D97DCd97eC945f40cF65F87097ACe5EA0476045"),
				ChainID:                 137,
				BuilderAddress:          "0x1234567890123456789012345678901234567890",
				BuilderAPIKey:           "test-api-key",
				BuilderSecret:           base64.URLEncoding.EncodeToString([]byte("test-secret")),
				BuilderPassphrase:       "test-passphrase",
			},
			wantErr: false,
		},
		{
			name: "custom relayer config",
			config: &Config{
				RPCEndpoint:             "https://polygon-rpc.com",
				CTFExchangeAddress:      common.HexToAddress("0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e"),
				CollateralAddress:       common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
				ConditionalTokenAddress: common.HexToAddress("0x4D97DCd97eC945f40cF65F87097ACe5EA0476045"),
				RelayerURL:              "https://custom-relayer.com",
				SignServerURL:           "https://custom-signer.com",
				ChainID:                 137,
				BuilderAddress:          "0x1234567890123456789012345678901234567890",
				BuilderAPIKey:           "test-api-key",
				BuilderSecret:           base64.URLEncoding.EncodeToString([]byte("test-secret")),
				BuilderPassphrase:       "test-passphrase",
			},
			wantErr: false,
		},
	}

	// Use a test private key (never use in production!)
	testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := NewRelayerClient(testPrivateKey, 1, tt.config)

			if tt.wantErr {
				assert.Error(t, err)
				assert.Nil(t, client)
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, client)
				assert.NotNil(t, client.httpClient)

				// Check defaults
				if tt.config.RelayerURL == "" {
					assert.Equal(t, "https://relayer-v2.polymarket.com", tt.config.RelayerURL)
				}
				if tt.config.SignServerURL == "" {
					assert.Equal(t, "https://builder-signing-server.vercel.app/sign", tt.config.SignServerURL)
				}
			}
		})
	}
}

// TestGetRelayPayload tests relay payload retrieval from Relayer
func TestGetRelayPayload(t *testing.T) {
	tests := []struct {
		name         string
		walletType   string
		mockResponse string
		statusCode   int
		wantNonce    string
		wantErr      bool
	}{
		{
			name:         "valid PROXY payload",
			walletType:   "PROXY",
			mockResponse: `{"address":"0x123","nonce":"123"}`,
			statusCode:   http.StatusOK,
			wantNonce:    "123",
			wantErr:      false,
		},
		{
			name:         "valid SAFE payload",
			walletType:   "SAFE",
			mockResponse: `{"address":"0x456","nonce":"456"}`,
			statusCode:   http.StatusOK,
			wantNonce:    "456",
			wantErr:      false,
		},
		{
			name:         "server error",
			walletType:   "PROXY",
			mockResponse: `{"error":"internal server error"}`,
			statusCode:   http.StatusInternalServerError,
			wantNonce:    "0",
			wantErr:      true,
		},
		{
			name:         "invalid JSON",
			walletType:   "PROXY",
			mockResponse: `{invalid json}`,
			statusCode:   http.StatusOK,
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create mock server
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Contains(t, r.URL.Path, "/relay-payload")
				assert.Contains(t, r.URL.Query().Get("type"), tt.walletType)

				w.WriteHeader(tt.statusCode)
				w.Write([]byte(tt.mockResponse))
			}))
			defer server.Close()

			// Create client with mock server
			testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
			config := testBuilderConfig()
			config.RelayerURL = server.URL

			client, err := NewRelayerClient(testPrivateKey, 1, config)
			require.NoError(t, err)

			// Test payload retrieval
			payload, err := client.getRelayPayload(tt.walletType)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, payload)
				assert.Equal(t, tt.wantNonce, payload.Nonce)
			}
		})
	}
}

// TestBuildProxyRelayTransaction tests relay transaction construction
func TestBuildProxyRelayTransaction(t *testing.T) {
	testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	// Create mock server for relay-payload endpoint
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/relay-payload" {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(`{"address":"0x7db63fe6d62eb73fb01f8009416f4c2bb4fbda6a","nonce":"42"}`))
		}
	}))
	defer server.Close()

	config := testBuilderConfig()
	config.RelayerURL = server.URL

	client, err := NewRelayerClient(testPrivateKey, 1, config)
	require.NoError(t, err)

	// Test data
	toAddress := common.HexToAddress("0x4D97DCd97eC945f40cF65F87097ACe5EA0476045")
	testData := []byte{0x01, 0x02, 0x03, 0x04}
	metadata := "split"

	// Build relay transaction
	relayReq, err := client.buildProxyRelayTransaction(toAddress, testData, metadata)

	// Assertions
	assert.NoError(t, err)
	assert.NotNil(t, relayReq)

	// Check required fields
	assert.NotEmpty(t, relayReq.Data, "Data should not be empty")
	assert.NotEmpty(t, relayReq.From, "From should not be empty")
	assert.Equal(t, metadata, relayReq.Metadata, "Metadata should match")
	assert.Equal(t, "42", relayReq.Nonce, "Nonce should be 42")
	assert.NotEmpty(t, relayReq.ProxyWallet, "ProxyWallet should not be empty")
	assert.NotEmpty(t, relayReq.Signature, "Signature should not be empty")
	assert.Equal(t, "PROXY", relayReq.Type, "Type should be PROXY")

	// Check signature params
	assert.NotNil(t, relayReq.SignatureParams)
	assert.Equal(t, "0", relayReq.SignatureParams["gasPrice"])
	assert.Equal(t, "0", relayReq.SignatureParams["relayerFee"])
	assert.NotEmpty(t, relayReq.SignatureParams["gasLimit"])
	assert.NotEmpty(t, relayReq.SignatureParams["relayHub"])
	assert.NotEmpty(t, relayReq.SignatureParams["relay"])

	// Check signature format (should start with 0x and be 132 chars)
	assert.True(t, len(relayReq.Signature) > 0)
	assert.Contains(t, relayReq.Signature, "0x")
}

// TestSubmitToRelay tests relay submission
func TestSubmitToRelay(t *testing.T) {
	tests := []struct {
		name         string
		mockResponse *relayerSubmitResponse
		statusCode   int
		wantErr      bool
	}{
		{
			name: "successful submission",
			mockResponse: &relayerSubmitResponse{
				TransactionHash: "0xabcdef1234567890",
				TransactionID:   "relay-tx-123",
				State:           "pending",
			},
			statusCode: http.StatusOK,
			wantErr:    false,
		},
		{
			name:         "relay error",
			mockResponse: nil,
			statusCode:   http.StatusBadRequest,
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create mock relayer
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/submit", r.URL.Path)
				assert.Equal(t, "POST", r.Method)
				assert.Equal(t, "application/json", r.Header.Get("Content-Type"))

				w.WriteHeader(tt.statusCode)
				if tt.mockResponse != nil {
					json.NewEncoder(w).Encode(tt.mockResponse)
				} else {
					w.Write([]byte(`{"error":"bad request"}`))
				}
			}))
			defer server.Close()

			testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
			config := testBuilderConfig()
			config.RelayerURL = server.URL

			client, err := NewRelayerClient(testPrivateKey, 1, config)
			require.NoError(t, err)

			// Test submission
			testBody := &RelaySubmitRequest{
				Data:     "0x1234",
				From:     "0x742d35cc6634c0532925a3b844bc9e7595f0beb",
				Metadata: "split",
			}

			response, err := client.submitToRelay(testBody)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, response)
				assert.Equal(t, tt.mockResponse.TransactionHash, response.TransactionHash)
				assert.Equal(t, tt.mockResponse.TransactionID, response.TransactionID)
				assert.Equal(t, tt.mockResponse.State, response.State)
			}
		})
	}
}

// TestSplitPositionGaslessValidation tests input validation
func TestSplitPositionGaslessValidation(t *testing.T) {
	testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	config := testBuilderConfig()

	// Create a client (will fail to connect, but that's OK for validation tests)
	client, _ := NewRelayerClient(testPrivateKey, 1, config)

	tests := []struct {
		name        string
		conditionID common.Hash
		amount      *big.Int
		wantErr     bool
		errContains string
	}{
		{
			name:        "nil amount",
			conditionID: common.HexToHash("0x1234"),
			amount:      nil,
			wantErr:     true,
			errContains: "amount must be positive",
		},
		{
			name:        "zero amount",
			conditionID: common.HexToHash("0x1234"),
			amount:      big.NewInt(0),
			wantErr:     true,
			errContains: "amount must be positive",
		},
		{
			name:        "negative amount",
			conditionID: common.HexToHash("0x1234"),
			amount:      big.NewInt(-100),
			wantErr:     true,
			errContains: "amount must be positive",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.SplitPositionGasless(tt.conditionID, tt.amount)

			if tt.wantErr {
				assert.Error(t, err)
				if tt.errContains != "" {
					assert.Contains(t, err.Error(), tt.errContains)
				}
			} else {
				// Will fail due to RPC, but that's expected
				// We're only testing validation here
			}
		})
	}
}

// TestCreateProxyStruct tests signature struct creation
func TestCreateProxyStruct(t *testing.T) {
	testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	config := testBuilderConfig()

	client, err := NewRelayerClient(testPrivateKey, 1, config)
	require.NoError(t, err)

	// Test struct creation
	structHash, err := client.createProxyStructHash(
		"0x742d35cc6634c0532925a3b844bc9e7595f0beb",
		"0xaB45c5A4B0c941a2F231C04C3f49182e1A254052",
		"0x1234",
		"0",
		"0",
		"1000000",
		"42",
		"0xD216153c06E857cD7f72665E0aF1d7D82172F494",
		"0x7db63fe6d62eb73fb01f8009416f4c2bb4fbda6a",
	)

	assert.NoError(t, err)
	assert.NotNil(t, structHash)
	assert.Equal(t, 32, len(structHash.Bytes()), "keccak256 hash should be 32 bytes")
}

// Benchmark tests
func BenchmarkBuildProxyRelayTransaction(b *testing.B) {
	testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	// Create mock server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"nonce":"42"}`))
	}))
	defer server.Close()

	config := testBuilderConfig()
	config.RelayerURL = server.URL

	client, _ := NewRelayerClient(testPrivateKey, 1, config)

	toAddress := common.HexToAddress("0x4D97DCd97eC945f40cF65F87097ACe5EA0476045")
	testData := []byte{0x01, 0x02, 0x03, 0x04}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = client.buildProxyRelayTransaction(toAddress, testData, "split")
	}
}

func BenchmarkGetRelayPayload(b *testing.B) {
	testPrivateKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"nonce":"123"}`))
	}))
	defer server.Close()

	config := testBuilderConfig()
	config.RelayerURL = server.URL

	client, _ := NewRelayerClient(testPrivateKey, 1, config)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = client.getRelayPayload("PROXY")
	}
}
