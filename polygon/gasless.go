package polygon

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"

	"github.com/polymarket/go-sdk/auth"
)

// GaslessClient implements Client interface using Polymarket Relayer for gasless transactions
type GaslessClient struct {
	config        *Config
	client        *ethclient.Client
	privateKey    *ecdsa.PrivateKey
	address       common.Address
	chainID       *big.Int
	httpClient    *http.Client
	proxyWallet   common.Address // Proxy Wallet address (holds tokens and USDC)
	builderSigner *auth.L2Signer
}

// SetProxyWallet sets the Proxy Wallet address for balance checks and operations
// All tokens and USDC are held in the Proxy Wallet, not the EOA
func (c *GaslessClient) SetProxyWallet(addr common.Address) {
	c.proxyWallet = addr
}

// GetProxyWallet returns the configured Proxy Wallet address
func (c *GaslessClient) GetProxyWallet() common.Address {
	return c.proxyWallet
}

// NewGaslessClient creates a new Gasless Polygon client
func NewGaslessClient(privateKey string, config *Config) (*GaslessClient, error) {
	if config == nil {
		config = DefaultConfig()
	}
	if privateKey == "" {
		return nil, fmt.Errorf("private key is required for gasless signing")
	}

	// Parse private key and derive address
	key, err := crypto.HexToECDSA(privateKey)
	if err != nil {
		return nil, fmt.Errorf("invalid private key: %w", err)
	}
	publicKey := key.Public()
	publicKeyECDSA, ok := publicKey.(*ecdsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("error casting public key to ECDSA")
	}
	address := crypto.PubkeyToAddress(*publicKeyECDSA)

	// Connect to RPC
	client, err := ethclient.Dial(config.RPCEndpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to RPC: %w", err)
	}

	// Verify chain ID
	ctx := context.Background()
	chainID, err := client.ChainID(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get chain ID: %w", err)
	}
	if config.ChainID != 0 && chainID.Int64() != config.ChainID {
		return nil, fmt.Errorf("chain ID mismatch: got %d, expected %d", chainID.Int64(), config.ChainID)
	}

	// Set default Relayer configuration if not provided
	if config.RelayerURL == "" {
		config.RelayerURL = "https://relayer-v2.polymarket.com"
	}
	if config.SignServerURL == "" {
		config.SignServerURL = "https://builder-signing-server.vercel.app/sign"
	}

	// Builder credentials (required for relayer access)
	if config.BuilderAddress == "" || config.BuilderAPIKey == "" || config.BuilderSecret == "" || config.BuilderPassphrase == "" {
		return nil, fmt.Errorf("builder credentials are required for gasless relayer access")
	}
	builderSigner := auth.NewL2Signer(
		config.BuilderAddress,
		&auth.Credentials{
			APIKey:     config.BuilderAPIKey,
			Secret:     config.BuilderSecret,
			Passphrase: config.BuilderPassphrase,
		},
	)

	return &GaslessClient{
		config:        config,
		client:        client,
		privateKey:    key,
		address:       address,
		chainID:       chainID,
		httpClient:    &http.Client{},
		builderSigner: builderSigner,
	}, nil
}

// SplitPositionGasless splits USDC into conditional tokens using Gasless mode
func (c *GaslessClient) SplitPositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error) {
	// Validate inputs
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}

	// Check USDC balance
	usdcBalance, err := c.GetUSDCBalance(c.address)
	if err != nil {
		return nil, fmt.Errorf("failed to check USDC balance: %w", err)
	}
	if usdcBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient USDC balance: have %s, need %s", usdcBalance.String(), amount.String())
	}

	// Prepare transaction data
	data, err := encodeSplitPosition(
		c.config.CollateralAddress,
		common.Hash{},
		conditionID,
		[]uint256{1, 2},
		amount,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to encode transaction: %w", err)
	}

	// Execute gasless transaction
	return c.executeGaslessTransaction(c.config.ConditionalTokenAddress, data, "split")
}

// MergePositionGasless merges conditional tokens to USDC using Gasless mode
// Balance checks are done against the Proxy Wallet address (set via SetProxyWallet)
// Note: This method calculates token IDs from conditionID which may not match Polymarket's actual token IDs
// Use MergePositionGaslessWithTokens if you have the actual token IDs from the market
func (c *GaslessClient) MergePositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error) {
	// Get token IDs from condition ID
	yesTokenID, noTokenID, err := c.getOutcomeTokenIDs(conditionID)
	if err != nil {
		return nil, fmt.Errorf("failed to get token IDs: %w", err)
	}

	return c.MergePositionGaslessWithTokens(conditionID, amount, yesTokenID, noTokenID)
}

// MergePositionGaslessWithTokens merges conditional tokens to USDC using Gasless mode
// Use this method when you have the actual token IDs from the Polymarket market
// yesTokenID and noTokenID are the actual token IDs used by the market (not calculated from conditionID)
func (c *GaslessClient) MergePositionGaslessWithTokens(conditionID common.Hash, amount *big.Int, yesTokenID, noTokenID *big.Int) (*GaslessResponse, error) {
	// Validate inputs
	if amount == nil || amount.Sign() <= 0 {
		return nil, fmt.Errorf("amount must be positive")
	}

	// Use Proxy Wallet address for balance checks (tokens are held in Proxy Wallet, not EOA)
	holderAddress := c.proxyWallet
	if holderAddress == (common.Address{}) {
		holderAddress = c.address // Fallback to EOA if no proxy wallet set
	}

	// Check balances at the Proxy Wallet address
	yesBalance, err := c.GetTokenBalance(yesTokenID, holderAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to check YES balance: %w", err)
	}
	if yesBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient YES token balance: have %s, need %s", yesBalance.String(), amount.String())
	}

	noBalance, err := c.GetTokenBalance(noTokenID, holderAddress)
	if err != nil {
		return nil, fmt.Errorf("failed to check NO balance: %w", err)
	}
	if noBalance.Cmp(amount) < 0 {
		return nil, fmt.Errorf("insufficient NO token balance: have %s, need %s", noBalance.String(), amount.String())
	}

	// Prepare transaction data
	data, err := encodeMergePosition(
		c.config.CollateralAddress,
		common.Hash{},
		conditionID,
		[]uint256{1, 2},
		amount,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to encode transaction: %w", err)
	}

	// Execute gasless transaction
	return c.executeGaslessTransaction(c.config.ConditionalTokenAddress, data, "merge")
}

// executeGaslessTransaction executes a gasless transaction through Polymarket Relayer
func (c *GaslessClient) executeGaslessTransaction(to common.Address, data []byte, metadata string) (*GaslessResponse, error) {
	// Build relay transaction
	relayRequest, err := c.buildProxyRelayTransaction(to, data, metadata)
	if err != nil {
		return nil, fmt.Errorf("failed to build relay transaction: %w", err)
	}

	// Get relay headers (using Polymarket signing server)
	headers, err := c.getRelayHeaders(relayRequest)
	if err != nil {
		return nil, fmt.Errorf("failed to get relay headers: %w", err)
	}

	// Submit to Relayer
	relayResponse, err := c.submitToRelay(relayRequest, headers)
	if err != nil {
		return nil, fmt.Errorf("failed to submit to relayer: %w", err)
	}

	// Convert to GaslessResponse
	return &GaslessResponse{
		TxHash: common.HexToHash(relayResponse.TransactionHash),
		Status: relayResponse.State,
	}, nil
}

// getRelayNonce retrieves the current nonce for gasless transactions
func (c *GaslessClient) getRelayNonce(walletType string) (int, error) {
	url := fmt.Sprintf("%s/nonce?address=%s&type=%s",
		c.config.RelayerURL,
		c.address.Hex(),
		walletType,
	)

	resp, err := c.httpClient.Get(url)
	if err != nil {
		return 0, fmt.Errorf("failed to get nonce: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return 0, fmt.Errorf("failed to get nonce (status %d): %s", resp.StatusCode, string(body))
	}

	var result struct {
		Nonce string `json:"nonce"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, fmt.Errorf("failed to decode nonce response: %w", err)
	}

	nonce, err := strconv.Atoi(result.Nonce)
	if err != nil {
		return 0, fmt.Errorf("invalid nonce value: %w", err)
	}

	return nonce, nil
}

// buildProxyRelayTransaction builds a Proxy wallet relay transaction
func (c *GaslessClient) buildProxyRelayTransaction(to common.Address, data []byte, metadata string) (*RelaySubmitRequest, error) {
	// Get relay nonce
	proxyNonce, err := c.getRelayNonce("PROXY")
	if err != nil {
		return nil, err
	}

	gasPrice := "0"
	relayerFee := "0"

	// Encode proxy transaction data
	// Note: This requires ProxyFactoryABI which should be added to the package
	// For now, we'll use a simplified approach
	encodedTxnHex := "0x" + hexutil.Encode(data)[2:]

	// Estimate gas limit
	var gasLimit string
	gas, err := c.client.EstimateGas(context.Background(), ethereum.CallMsg{
		From: c.address,
		To:   &c.config.ProxyFactoryAddress,
		Data: data,
	})
	if err != nil {
		gasLimit = "10000000" // Default fallback
	} else {
		gasLimit = strconv.FormatUint(uint64(float64(gas)*1.3)+100000, 10)
	}

	// Create signing struct
	structBytes := c.createProxyStruct(
		c.address.Hex(),
		c.config.ProxyFactoryAddress.Hex(),
		encodedTxnHex,
		relayerFee,
		gasPrice,
		gasLimit,
		strconv.Itoa(proxyNonce),
		c.config.RelayHub,
		c.config.RelayAddress,
	)

	structHash := crypto.Keccak256Hash(structBytes)

	// Sign with eth_sign style
	prefixedHash := crypto.Keccak256(append([]byte("\x19Ethereum Signed Message:\n32"), structHash.Bytes()...))
	sig, err := crypto.Sign(prefixedHash, c.privateKey)
	if err != nil {
		return nil, fmt.Errorf("failed to sign: %w", err)
	}

	// Adjust v value
	if sig[64] < 27 {
		sig[64] += 27
	}
	signature := "0x" + hexutil.Encode(sig)[2:]

	// Get proxy wallet address
	proxyWalletAddr, err := c.getPolyProxyAddress(c.address)
	if err != nil {
		return nil, err
	}

	return &RelaySubmitRequest{
		Data:        encodedTxnHex,
		From:        c.address.Hex(),
		Metadata:    metadata,
		Nonce:       strconv.Itoa(proxyNonce),
		ProxyWallet: proxyWalletAddr.Hex(),
		Signature:   signature,
		SignatureParams: map[string]interface{}{
			"gasPrice":   gasPrice,
			"gasLimit":   gasLimit,
			"relayerFee": relayerFee,
			"relayHub":   c.config.RelayHub,
			"relay":      c.config.RelayAddress,
		},
		To:   c.config.ProxyFactoryAddress.Hex(),
		Type: "PROXY",
	}, nil
}

// createProxyStruct creates the signing structure for Proxy wallet transactions
func (c *GaslessClient) createProxyStruct(from, to, data, relayerFee, gasPrice, gasLimit, nonce, relayHub, relay string) []byte {
	// This should match the exact structure used by Polymarket
	// Simplified version - actual implementation may need adjustment
	return crypto.Keccak256(
		[]byte(from),
		[]byte(to),
		[]byte(data),
		[]byte(relayerFee),
		[]byte(gasPrice),
		[]byte(gasLimit),
		[]byte(nonce),
		[]byte(relayHub),
		[]byte(relay),
	)
}

// getPolyProxyAddress retrieves the Polymarket Proxy wallet address for an EOA
func (c *GaslessClient) getPolyProxyAddress(address common.Address) (common.Address, error) {
	// Call CTFExchange.getPolyProxyWalletAddress(address)
	// This requires the CTFExchange ABI
	// Placeholder implementation - should be replaced with actual ABI call

	// For now, return a computed address based on CREATE2
	// Actual implementation should call the contract
	return c.config.ProxyFactoryAddress, nil // Placeholder
}

// getRelayHeaders gets authentication headers for Relayer submission
func (c *GaslessClient) getRelayHeaders(body *RelaySubmitRequest) (map[string]string, error) {
	// Use Polymarket signing server to get Builder credentials
	bodyJSON, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	payload := map[string]interface{}{
		"method": "POST",
		"path":   "/submit",
		"body":   string(bodyJSON),
	}

	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	if c.builderSigner == nil {
		return nil, fmt.Errorf("builder credentials are required for relayer access")
	}

	req, err := http.NewRequest("POST", c.config.SignServerURL, bytes.NewReader(payloadJSON))
	if err != nil {
		return nil, fmt.Errorf("failed to create sign server request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if err := c.builderSigner.SignRequest(req, string(payloadJSON)); err != nil {
		return nil, fmt.Errorf("failed to sign sign-server request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to get headers from sign server: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("sign server error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var headers map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&headers); err != nil {
		return nil, fmt.Errorf("failed to decode headers: %w", err)
	}

	return headers, nil
}

// submitToRelay submits a signed transaction to Polymarket Relayer
func (c *GaslessClient) submitToRelay(body *RelaySubmitRequest, headers map[string]string) (*RelayResponse, error) {
	bodyJSON, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("%s/submit", c.config.RelayerURL)
	req, err := http.NewRequest("POST", url, bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to submit to relayer: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("relayer error (status %d): %s", resp.StatusCode, string(respBody))
	}

	var result RelayResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode relayer response: %w", err)
	}

	return &result, nil
}

// EstimateGasSavings estimates the gas cost saved by using Gasless mode
func (c *GaslessClient) EstimateGasSavings(method string) (*big.Int, error) {
	ctx := context.Background()

	// Get current gas price
	gasPrice, err := c.GetGasPrice(ctx)
	if err != nil {
		return nil, err
	}

	// Estimate gas usage based on method
	var gasEstimate uint64
	switch method {
	case "splitPosition", "split":
		gasEstimate = 150000 // Approximate
	case "mergePositions", "merge":
		gasEstimate = 120000 // Approximate
	case "redeemPositions", "redeem":
		gasEstimate = 100000 // Approximate
	default:
		gasEstimate = 100000
	}

	// Calculate cost: gasPrice * gasEstimate
	gasCost := new(big.Int).Mul(gasPrice, big.NewInt(int64(gasEstimate)))

	return gasCost, nil
}

// GetGasSavingsUSD estimates gas savings in USD (approximate)
func (c *GaslessClient) GetGasSavingsUSD(method string, polPriceUSD float64) (float64, error) {
	gasCostWei, err := c.EstimateGasSavings(method)
	if err != nil {
		return 0, err
	}

	// Convert Wei to POL (1 POL = 10^18 Wei)
	gasCostPOL := new(big.Float).Quo(
		new(big.Float).SetInt(gasCostWei),
		big.NewFloat(1e18),
	)

	gasCostPOLFloat, _ := gasCostPOL.Float64()
	gasCostUSD := gasCostPOLFloat * polPriceUSD

	return gasCostUSD, nil
}
