package polygon

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
	"github.com/polymarket/go-sdk/internal/auth"
)

// RelayerClient implements Client interface using Polymarket Relayer for gasless transactions
type RelayerClient struct {
	config        *Config
	client        *ethclient.Client
	privateKey    *ecdsa.PrivateKey
	signatureType auth.SignatureType
	address       common.Address
	chainID       *big.Int
	httpClient    *http.Client
	proxyWallet   common.Address // Proxy Wallet address (holds tokens and USDC)
	builderSigner *auth.BuilderSigner
}

const (
	defaultGasLimit = 10_000_000

	// Relayer transaction states
	// See: https://docs.polymarket.com/developers/builders/relayer-client
	relayerStateNew       = "STATE_NEW"       // Transaction received
	relayerStateExecuted  = "STATE_EXECUTED"  // Transaction sent to chain
	relayerStateMined     = "STATE_MINED"     // Transaction included in block
	relayerStateConfirmed = "STATE_CONFIRMED" // Transaction finalized (success)
	relayerStateFailed    = "STATE_FAILED"    // Transaction failed (terminal)
	relayerStateInvalid   = "STATE_INVALID"   // Transaction rejected (terminal)
)

type relayPayload struct {
	Address string `json:"address"`
	Nonce   string `json:"nonce"`
}

type relayerSubmitResponse struct {
	TransactionID   string `json:"transactionID"`
	State           string `json:"state"`
	TransactionHash string `json:"transactionHash"`
	Hash            string `json:"hash"`
}

type relayerTransaction struct {
	TransactionID   string `json:"transactionID"`
	State           string `json:"state"`
	TransactionHash string `json:"transactionHash"`
	ErrorMessage    string `json:"errorMessage"`
}

type proxyCall struct {
	TypeCode uint8
	To       common.Address
	Value    *big.Int
	Data     []byte
}

type safeCall struct {
	Operation uint8
	To        common.Address
	Value     *big.Int
	Data      []byte
}

const (
	safeOperationCall         = 0
	safeOperationDelegateCall = 1
)

// NewRelayerClient creates a new Relayer-backed Polygon client
func NewRelayerClient(privateKey string, signatureType auth.SignatureType, config *Config) (*RelayerClient, error) {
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

	builderSigner := auth.NewBuilderSigner(&auth.Credentials{
		APIKey:     config.BuilderAPIKey,
		Secret:     config.BuilderSecret,
		Passphrase: config.BuilderPassphrase,
	})

	proxyWallet := common.HexToAddress(config.BuilderAddress)
	isSafe := signatureType == auth.SignatureTypePolyGnosisSafe
	if isSafe {
		safeAddr, err := deriveSafeWallet(address, config.SafeProxyFactoryAddress, config.SafeInitCodeHash)
		if err != nil {
			return nil, err
		}
		proxyWallet = safeAddr
	}

	relayerClient := &RelayerClient{
		config:        config,
		client:        client,
		privateKey:    key,
		signatureType: signatureType,
		address:       address,
		chainID:       chainID,
		httpClient:    &http.Client{},
		proxyWallet:   proxyWallet,
		builderSigner: builderSigner,
	}

	if isSafe {
		if err := relayerClient.ensureSafeDeployed(); err != nil {
			return nil, err
		}
	}

	return relayerClient, nil
}

func (c *RelayerClient) ensureSafeDeployed() error {
	deployed, err := c.isProxyWalletDeployed(c.proxyWallet.Hex())
	if err != nil {
		return err
	}
	if deployed {
		return nil
	}

	txID, err := c.deployProxyWallet()
	if err != nil {
		if strings.Contains(err.Error(), "already deployed") {
			return nil
		}
		return err
	}
	if txID == "" {
		return nil
	}

	_, err = c.pollRelayerTransaction(txID, 100, 2*time.Second)
	return err
}

// executeGaslessTransaction executes a gasless transaction through Polymarket Relayer
func (c *RelayerClient) executeGaslessTransaction(to common.Address, data []byte, metadata string) (*GaslessResponse, error) {
	// Build relay transaction
	var relayRequest *RelaySubmitRequest
	var err error
	if c.signatureType == auth.SignatureTypePolyGnosisSafe {
		relayRequest, err = c.buildSafeRelayTransaction(to, data, metadata)
	} else {
		relayRequest, err = c.buildProxyRelayTransaction(to, data, metadata)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to build relay transaction: %w", err)
	}

	// Submit to Relayer
	relayResponse, err := c.submitToRelay(relayRequest)
	if err != nil {
		return nil, fmt.Errorf("failed to submit to relayer: %w", err)
	}

	// Poll relayer until mined/confirmed
	finalTx, err := c.pollRelayerTransaction(relayResponse.TransactionID, 100, 2*time.Second)
	if err != nil {
		return nil, err
	}

	txHash := relayResponse.TransactionHash
	if txHash == "" && finalTx != nil {
		txHash = finalTx.TransactionHash
	}

	return &GaslessResponse{
		TxHash: common.HexToHash(txHash),
		Status: finalTx.State,
	}, nil
}

// getRelayNonce retrieves the current nonce for gasless transactions
func (c *RelayerClient) getRelayPayload(walletType string) (*relayPayload, error) {
	url := fmt.Sprintf("%s/relay-payload?address=%s&type=%s",
		c.config.RelayerURL,
		c.address.Hex(),
		walletType,
	)

	resp, err := c.httpClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to get relay payload: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("failed to get relay payload (status %d): %s", resp.StatusCode, string(body))
	}

	var result relayPayload
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode relay payload: %w", err)
	}

	return &result, nil
}

func (c *RelayerClient) getRelayNonce(walletType string) (string, error) {
	url := fmt.Sprintf("%s/nonce?address=%s&type=%s",
		c.config.RelayerURL,
		c.address.Hex(),
		walletType,
	)

	resp, err := c.httpClient.Get(url)
	if err != nil {
		return "", fmt.Errorf("failed to get nonce: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("failed to get nonce (status %d): %s", resp.StatusCode, string(body))
	}

	var result struct {
		Nonce string `json:"nonce"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("failed to decode nonce response: %w", err)
	}
	if result.Nonce == "" {
		return "", fmt.Errorf("nonce is empty")
	}
	return result.Nonce, nil
}

// buildProxyRelayTransaction builds a Proxy wallet relay transaction
func (c *RelayerClient) buildProxyRelayTransaction(to common.Address, data []byte, metadata string) (*RelaySubmitRequest, error) {
	relayPayload, err := c.getRelayPayload("PROXY")
	if err != nil {
		return nil, err
	}

	gasPrice := "0"
	relayerFee := "0"

	proxyData, err := c.encodeProxyTransactionData([]proxyCall{
		{
			TypeCode: 1, // Call
			To:       to,
			Value:    big.NewInt(0),
			Data:     data,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to encode proxy transaction: %w", err)
	}

	gasLimit, err := c.estimateProxyGasLimit(proxyData)
	if err != nil {
		return nil, err
	}

	structHash, err := c.createProxyStructHash(
		c.address.Hex(),
		c.config.ProxyFactoryAddress.Hex(),
		proxyData,
		relayerFee,
		gasPrice,
		gasLimit,
		relayPayload.Nonce,
		c.config.RelayHub,
		relayPayload.Address,
	)
	if err != nil {
		return nil, err
	}

	signature, err := c.signEthMessage(structHash)
	if err != nil {
		return nil, err
	}

	proxyWalletAddr, err := deriveProxyWallet(c.address, c.config.ProxyFactoryAddress, c.config.ProxyInitCodeHash)
	if err != nil {
		return nil, err
	}

	return &RelaySubmitRequest{
		Data:        proxyData,
		From:        c.address.Hex(),
		Metadata:    metadata,
		Nonce:       relayPayload.Nonce,
		ProxyWallet: proxyWalletAddr.Hex(),
		Signature:   signature,
		SignatureParams: map[string]interface{}{
			"gasPrice":   gasPrice,
			"gasLimit":   gasLimit,
			"relayerFee": relayerFee,
			"relayHub":   c.config.RelayHub,
			"relay":      relayPayload.Address,
		},
		To:   c.config.ProxyFactoryAddress.Hex(),
		Type: "PROXY",
	}, nil
}

func (c *RelayerClient) buildSafeRelayTransaction(to common.Address, data []byte, metadata string) (*RelaySubmitRequest, error) {
	nonce, err := c.getRelayNonce("SAFE")
	if err != nil {
		return nil, err
	}

	safeAddr, err := deriveSafeWallet(c.address, c.config.SafeProxyFactoryAddress, c.config.SafeInitCodeHash)
	if err != nil {
		return nil, err
	}

	tx := safeCall{
		Operation: safeOperationCall,
		To:        to,
		Value:     big.NewInt(0),
		Data:      data,
	}

	aggregateTx, err := c.aggregateSafeTransaction([]safeCall{tx})
	if err != nil {
		return nil, err
	}

	structHash, err := c.createSafeStructHash(safeAddr, aggregateTx, nonce)
	if err != nil {
		return nil, err
	}

	sig, err := c.signEthMessage(structHash)
	if err != nil {
		return nil, err
	}

	packedSig, err := packSafeSignature(sig)
	if err != nil {
		return nil, err
	}

	sigParams := map[string]interface{}{
		"gasPrice":       "0",
		"operation":      strconv.Itoa(int(aggregateTx.Operation)),
		"safeTxnGas":     "0",
		"baseGas":        "0",
		"gasToken":       common.Address{}.Hex(),
		"refundReceiver": common.Address{}.Hex(),
	}

	return &RelaySubmitRequest{
		Data:            "0x" + hexutil.Encode(aggregateTx.Data)[2:],
		From:            c.address.Hex(),
		Metadata:        metadata,
		Nonce:           nonce,
		ProxyWallet:     safeAddr.Hex(),
		Signature:       packedSig,
		SignatureParams: sigParams,
		To:              aggregateTx.To.Hex(),
		Type:            "SAFE",
	}, nil
}

func (c *RelayerClient) aggregateSafeTransaction(txns []safeCall) (*safeCall, error) {
	if len(txns) == 0 {
		return nil, fmt.Errorf("no safe transactions")
	}
	if len(txns) == 1 {
		return &txns[0], nil
	}
	return c.createSafeMultisendTransaction(txns)
}

func (c *RelayerClient) createSafeMultisendTransaction(txns []safeCall) (*safeCall, error) {
	if c.config.SafeMultisendAddress == (common.Address{}) {
		return nil, fmt.Errorf("safe multisend address is required")
	}
	var packed bytes.Buffer
	for _, tx := range txns {
		packed.WriteByte(byte(tx.Operation))
		packed.Write(tx.To.Bytes())
		packed.Write(common.LeftPadBytes(tx.Value.Bytes(), 32))
		packed.Write(common.LeftPadBytes(big.NewInt(int64(len(tx.Data))).Bytes(), 32))
		packed.Write(tx.Data)
	}

	multisendABI := `[{"inputs":[{"name":"transactions","type":"bytes"}],"name":"multiSend","outputs":[],"stateMutability":"nonpayable","type":"function"}]`
	parsed, err := abi.JSON(strings.NewReader(multisendABI))
	if err != nil {
		return nil, err
	}
	calldata, err := parsed.Pack("multiSend", packed.Bytes())
	if err != nil {
		return nil, err
	}
	return &safeCall{
		Operation: safeOperationDelegateCall,
		To:        c.config.SafeMultisendAddress,
		Value:     big.NewInt(0),
		Data:      calldata,
	}, nil
}

func (c *RelayerClient) createSafeStructHash(safeAddr common.Address, tx *safeCall, nonce string) (common.Hash, error) {
	// Prefer the on-chain Safe getTransactionHash for exact compatibility with Safe contracts.
	// This avoids subtle mismatches in EIP-712 encoding across libraries.
	hash, err := c.getSafeTransactionHash(safeAddr, tx, nonce)
	if err != nil {
		return common.Hash{}, err
	}
	return hash, nil
}

func (c *RelayerClient) getSafeTransactionHash(safeAddr common.Address, tx *safeCall, nonce string) (common.Hash, error) {
	nonceInt, ok := new(big.Int).SetString(nonce, 10)
	if !ok {
		return common.Hash{}, fmt.Errorf("invalid safe nonce: %s", nonce)
	}

	safeABI := `[{"inputs":[{"name":"to","type":"address"},{"name":"value","type":"uint256"},{"name":"data","type":"bytes"},{"name":"operation","type":"uint8"},{"name":"safeTxGas","type":"uint256"},{"name":"baseGas","type":"uint256"},{"name":"gasPrice","type":"uint256"},{"name":"gasToken","type":"address"},{"name":"refundReceiver","type":"address"},{"name":"_nonce","type":"uint256"}],"name":"getTransactionHash","outputs":[{"name":"","type":"bytes32"}],"stateMutability":"view","type":"function"}]`
	parsed, err := abi.JSON(strings.NewReader(safeABI))
	if err != nil {
		return common.Hash{}, err
	}

	callData, err := parsed.Pack(
		"getTransactionHash",
		tx.To,
		tx.Value,
		tx.Data,
		uint8(tx.Operation),
		big.NewInt(0),
		big.NewInt(0),
		big.NewInt(0),
		common.Address{},
		common.Address{},
		nonceInt,
	)
	if err != nil {
		return common.Hash{}, err
	}

	result, err := c.client.CallContract(context.Background(), ethereum.CallMsg{
		To:   &safeAddr,
		Data: callData,
	}, nil)
	if err != nil {
		return common.Hash{}, fmt.Errorf("failed to call Safe getTransactionHash: %w", err)
	}

	var hash [32]byte
	if err := parsed.UnpackIntoInterface(&hash, "getTransactionHash", result); err != nil {
		return common.Hash{}, err
	}
	return common.BytesToHash(hash[:]), nil
}

func packSafeSignature(sigHex string) (string, error) {
	sigBytes, err := hex.DecodeString(stringsTrim0x(sigHex))
	if err != nil {
		return "", err
	}
	if len(sigBytes) < 65 {
		return "", fmt.Errorf("invalid signature length")
	}
	v := sigBytes[64]
	switch v {
	case 0, 1:
		v += 31
	case 27, 28:
		v += 4
	default:
		return "", fmt.Errorf("invalid signature v")
	}
	buf := bytes.NewBuffer(nil)
	buf.Write(sigBytes[:64])
	buf.WriteByte(v)
	return "0x" + hex.EncodeToString(buf.Bytes()), nil
}

// createProxyStruct creates the signing structure for Proxy wallet transactions
func (c *RelayerClient) createProxyStructHash(from, to, data, relayerFee, gasPrice, gasLimit, nonce, relayHub, relay string) (common.Hash, error) {
	relayHubPrefix := []byte("rlx:")
	encodedFrom := common.HexToAddress(from).Bytes()
	encodedTo := common.HexToAddress(to).Bytes()
	encodedData, err := hex.DecodeString(stringsTrim0x(data))
	if err != nil {
		return common.Hash{}, err
	}
	encodedTxFee := uint256Bytes(relayerFee)
	encodedGasPrice := uint256Bytes(gasPrice)
	encodedGasLimit := uint256Bytes(gasLimit)
	encodedNonce := uint256Bytes(nonce)
	encodedRelayHub := common.HexToAddress(relayHub).Bytes()
	encodedRelay := common.HexToAddress(relay).Bytes()

	payload := bytes.Join([][]byte{
		relayHubPrefix,
		encodedFrom,
		encodedTo,
		encodedData,
		encodedTxFee,
		encodedGasPrice,
		encodedGasLimit,
		encodedNonce,
		encodedRelayHub,
		encodedRelay,
	}, nil)
	return crypto.Keccak256Hash(payload), nil
}

func (c *RelayerClient) signEthMessage(hash common.Hash) (string, error) {
	prefixed := crypto.Keccak256(append([]byte("\x19Ethereum Signed Message:\n32"), hash.Bytes()...))
	sig, err := crypto.Sign(prefixed, c.privateKey)
	if err != nil {
		return "", fmt.Errorf("failed to sign: %w", err)
	}
	if sig[64] < 27 {
		sig[64] += 27
	}
	return "0x" + hexutil.Encode(sig)[2:], nil
}

func deriveProxyWallet(from, proxyFactory common.Address, initCodeHashHex string) (common.Address, error) {
	if initCodeHashHex == "" {
		return common.Address{}, fmt.Errorf("proxy init code hash is required")
	}

	salt := crypto.Keccak256(from.Bytes())
	initCodeHash, err := hex.DecodeString(initCodeHashHex)
	if err != nil {
		return common.Address{}, fmt.Errorf("invalid proxy init code hash: %w", err)
	}
	return crypto.CreateAddress2(proxyFactory, common.BytesToHash(salt), initCodeHash), nil
}

func deriveSafeWallet(from, safeFactory common.Address, initCodeHashHex string) (common.Address, error) {
	if initCodeHashHex == "" {
		return common.Address{}, fmt.Errorf("safe init code hash is required")
	}
	initCodeHash, err := hex.DecodeString(initCodeHashHex)
	if err != nil {
		return common.Address{}, fmt.Errorf("invalid safe init code hash: %w", err)
	}
	addressTy, _ := abi.NewType("address", "", nil)
	arguments := abi.Arguments{abi.Argument{Type: addressTy}}
	encoded, err := arguments.Pack(from)
	if err != nil {
		return common.Address{}, err
	}
	salt := crypto.Keccak256(encoded)
	return crypto.CreateAddress2(safeFactory, common.BytesToHash(salt), initCodeHash), nil
}

func (c *RelayerClient) encodeProxyTransactionData(txns []proxyCall) (string, error) {
	proxyABI := `[{"inputs":[{"components":[{"name":"typeCode","type":"uint8"},{"name":"to","type":"address"},{"name":"value","type":"uint256"},{"name":"data","type":"bytes"}],"name":"txns","type":"tuple[]"}],"name":"proxy","outputs":[],"stateMutability":"nonpayable","type":"function"}]`
	parsed, err := abi.JSON(strings.NewReader(proxyABI))
	if err != nil {
		return "", err
	}
	calldata, err := parsed.Pack("proxy", txns)
	if err != nil {
		return "", err
	}
	return "0x" + hexutil.Encode(calldata)[2:], nil
}

func (c *RelayerClient) estimateProxyGasLimit(proxyData string) (string, error) {
	dataBytes, err := hex.DecodeString(stringsTrim0x(proxyData))
	if err != nil {
		return "", err
	}
	gas, err := c.client.EstimateGas(context.Background(), ethereum.CallMsg{
		From: c.address,
		To:   &c.config.ProxyFactoryAddress,
		Data: dataBytes,
	})
	if err != nil {
		return strconv.Itoa(defaultGasLimit), nil
	}
	return strconv.FormatUint(gas, 10), nil
}

func stringsTrim0x(value string) string {
	if len(value) >= 2 && value[:2] == "0x" {
		return value[2:]
	}
	return value
}

func uint256Bytes(value string) []byte {
	bigVal, ok := new(big.Int).SetString(value, 10)
	if !ok {
		bigVal = big.NewInt(0)
	}
	return common.LeftPadBytes(bigVal.Bytes(), 32)
}

// RELAYER /submit	25 requests / 1 minute
// 100 transactions/day
// submitToRelay submits a signed transaction to Polymarket Relayer
func (c *RelayerClient) submitToRelay(body *RelaySubmitRequest) (*relayerSubmitResponse, error) {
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
	if c.builderSigner == nil {
		return nil, fmt.Errorf("builder credentials are required for relayer access")
	}
	if err := c.builderSigner.SignRequest(req, string(bodyJSON)); err != nil {
		return nil, fmt.Errorf("failed to sign relayer request: %w", err)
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

	var result relayerSubmitResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode relayer response: %w", err)
	}

	return &result, nil
}

func (c *RelayerClient) pollRelayerTransaction(transactionID string, maxPolls int, interval time.Duration) (*relayerTransaction, error) {
	for i := 0; i < maxPolls; i++ {
		tx, err := c.getRelayerTransaction(transactionID)
		if err != nil {
			return nil, err
		}

		switch tx.State {
		case relayerStateFailed, relayerStateInvalid:
			// Terminal failure states
			return tx, fmt.Errorf("relayer transaction failed: %s (state: %s, error: %s)", tx.TransactionID, tx.State, tx.ErrorMessage)
		case relayerStateMined, relayerStateConfirmed:
			// Terminal success states
			return tx, nil
		case relayerStateNew, relayerStateExecuted:
			// Intermediate states - continue polling
		default:
			// Unknown state - continue polling
		}

		time.Sleep(interval)
	}
	return nil, fmt.Errorf("relayer transaction timeout: %s", transactionID)
}

func (c *RelayerClient) getRelayerTransaction(transactionID string) (*relayerTransaction, error) {
	url := fmt.Sprintf("%s/transaction?id=%s", c.config.RelayerURL, transactionID)
	resp, err := c.httpClient.Get(url)
	if err != nil {
		return nil, fmt.Errorf("failed to get relayer transaction: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("failed to get relayer transaction (status %d): %s", resp.StatusCode, string(body))
	}

	var result []relayerTransaction
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode relayer transaction: %w", err)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("relayer transaction not found: %s", transactionID)
	}
	return &result[0], nil
}

type getDeployedResponse struct {
	Deployed bool `json:"deployed"`
}

const safeFactoryName = "Polymarket Contract Proxy Factory"

// IsProxyWalletDeployed checks if the proxy wallet is deployed on the Relayer
func (c *RelayerClient) isProxyWalletDeployed(proxyAddress string) (bool, error) {
	url := fmt.Sprintf("%s/deployed?address=%s", c.config.RelayerURL, proxyAddress)
	resp, err := c.httpClient.Get(url)
	if err == nil {
		defer resp.Body.Close()

		if resp.StatusCode == http.StatusOK {
			var result getDeployedResponse
			if err := json.NewDecoder(resp.Body).Decode(&result); err == nil {
				return result.Deployed, nil
			}
		}
	}

	// Fallback to RPC if relayer endpoint is unavailable or returns unexpected response.
	addr := common.HexToAddress(proxyAddress)
	code, rpcErr := c.client.CodeAt(context.Background(), addr, nil)
	if rpcErr != nil {
		if err != nil {
			return false, fmt.Errorf("failed to check proxy wallet deployment (relayer: %v, rpc: %w)", err, rpcErr)
		}
		if resp != nil {
			body, _ := io.ReadAll(resp.Body)
			return false, fmt.Errorf("failed to check proxy wallet deployment (relayer status %d: %s, rpc: %w)", resp.StatusCode, string(body), rpcErr)
		}
		return false, fmt.Errorf("failed to check proxy wallet deployment via rpc: %w", rpcErr)
	}
	return len(code) > 0, nil
}

// DeployProxyWallet deploys the proxy wallet (Safe, signature_type=2) via Relayer
func (c *RelayerClient) deployProxyWallet() (string, error) {
	if c.signatureType != auth.SignatureTypePolyGnosisSafe {
		return "", nil
	}

	isDeployed, err := c.isProxyWalletDeployed(c.proxyWallet.Hex())
	if err != nil {
		return "", err
	}
	if isDeployed {
		return "", fmt.Errorf("proxy wallet already deployed")
	}

	safeFactory := c.config.SafeProxyFactoryAddress
	paymentToken := common.HexToAddress("0x0000000000000000000000000000000000000000")
	payment := big.NewInt(0)
	paymentReceiver := common.HexToAddress("0x0000000000000000000000000000000000000000")

	chainID := math.HexOrDecimal256(*c.chainID)
	domain := apitypes.TypedDataDomain{
		Name:              safeFactoryName,
		ChainId:           &chainID,
		VerifyingContract: safeFactory.Hex(),
	}

	types := apitypes.Types{
		"EIP712Domain": []apitypes.Type{
			{Name: "name", Type: "string"},
			{Name: "chainId", Type: "uint256"},
			{Name: "verifyingContract", Type: "address"},
		},
		"CreateProxy": []apitypes.Type{
			{Name: "paymentToken", Type: "address"},
			{Name: "payment", Type: "uint256"},
			{Name: "paymentReceiver", Type: "address"},
		},
	}

	message := apitypes.TypedDataMessage{
		"paymentToken":    paymentToken.Hex(),
		"payment":         hexutil.EncodeBig(payment),
		"paymentReceiver": paymentReceiver.Hex(),
	}

	typedData := apitypes.TypedData{
		Types:       types,
		PrimaryType: "CreateProxy",
		Domain:      domain,
		Message:     message,
	}

	domainSeparator, err := typedData.HashStruct("EIP712Domain", typedData.Domain.Map())
	if err != nil {
		return "", fmt.Errorf("failed to hash domain: %w", err)
	}
	typedDataHash, err := typedData.HashStruct(typedData.PrimaryType, typedData.Message)
	if err != nil {
		return "", fmt.Errorf("failed to hash message: %w", err)
	}
	rawData := []byte(fmt.Sprintf("\x19\x01%s%s", string(domainSeparator), string(typedDataHash)))
	hash := crypto.Keccak256(rawData)

	signatureBytes, err := crypto.Sign(hash, c.privateKey)
	if err != nil {
		return "", fmt.Errorf("failed to sign deploy request: %w", err)
	}
	if signatureBytes[64] < 27 {
		signatureBytes[64] += 27
	}
	signature := "0x" + hex.EncodeToString(signatureBytes)

	sigParams := map[string]interface{}{
		"paymentToken":    paymentToken.Hex(),
		"payment":         "0",
		"paymentReceiver": paymentReceiver.Hex(),
	}

	// Deploy transactions for Safe are of type SAFE_CREATE (which Relayer usually handles via /submit)
	// OR if using the specialized /deploy endpoint (not yet fully standard in this SDK, but we check if it exists)
	// The user log showed a 404 on checking deployment, which uses /wallet/deployed.
	// If the user wants to deploy, they might need to use the RelayClient.deploy() approach from the TS SDK.
	// The TS SDK uses POST /submit with Type SAFE-CREATE.
	// We are constructing that here.

	req := &RelaySubmitRequest{
		From:            c.address.Hex(),
		To:              safeFactory.Hex(),
		ProxyWallet:     c.proxyWallet.Hex(),
		Data:            "0x",
		Signature:       signature,
		SignatureParams: sigParams,
		Type:            "SAFE-CREATE",
	}

	resp, err := c.submitToRelay(req)
	if err != nil {
		return "", err
	}

	return resp.TransactionID, nil
}
