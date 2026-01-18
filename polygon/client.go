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

	"github.com/polymarket/go-sdk/auth"
)

// RelayerClient implements Client interface using Polymarket Relayer for gasless transactions
type RelayerClient struct {
	config        *Config
	client        *ethclient.Client
	privateKey    *ecdsa.PrivateKey
	address       common.Address
	chainID       *big.Int
	httpClient    *http.Client
	proxyWallet   common.Address // Proxy Wallet address (holds tokens and USDC)
	builderSigner *auth.BuilderSigner
}

const (
	defaultGasLimit       = 10_000_000
	relayerStateMined     = "STATE_MINED"
	relayerStateConfirmed = "STATE_CONFIRMED"
	relayerStateFailed    = "STATE_FAILED"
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
func NewRelayerClient(privateKey string, config *Config) (*RelayerClient, error) {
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
	if config.SignatureType == 0 {
		config.SignatureType = 1 // default to Proxy
	}
	builderSigner := auth.NewBuilderSigner(&auth.Credentials{
		APIKey:     config.BuilderAPIKey,
		Secret:     config.BuilderSecret,
		Passphrase: config.BuilderPassphrase,
	})

	proxyWallet := common.HexToAddress(config.BuilderAddress)
	if config.SignatureType == 2 {
		safeAddr, err := deriveSafeWallet(address, config.SafeProxyFactoryAddress, config.SafeInitCodeHash)
		if err != nil {
			return nil, err
		}
		proxyWallet = safeAddr
	}

	return &RelayerClient{
		config:        config,
		client:        client,
		privateKey:    key,
		address:       address,
		chainID:       chainID,
		httpClient:    &http.Client{},
		proxyWallet:   proxyWallet,
		builderSigner: builderSigner,
	}, nil
}

// executeGaslessTransaction executes a gasless transaction through Polymarket Relayer
func (c *RelayerClient) executeGaslessTransaction(to common.Address, data []byte, metadata string) (*GaslessResponse, error) {
	// Build relay transaction
	var relayRequest *RelaySubmitRequest
	var err error
	if c.config.SignatureType == 2 {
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
		"safeTxGas":      "0",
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
	chainID := math.HexOrDecimal256(*c.chainID)
	domain := apitypes.TypedDataDomain{
		ChainId:           &chainID,
		VerifyingContract: safeAddr.Hex(),
	}

	types := apitypes.Types{
		"EIP712Domain": []apitypes.Type{
			{Name: "chainId", Type: "uint256"},
			{Name: "verifyingContract", Type: "address"},
		},
		"SafeTx": []apitypes.Type{
			{Name: "to", Type: "address"},
			{Name: "value", Type: "uint256"},
			{Name: "data", Type: "bytes"},
			{Name: "operation", Type: "uint8"},
			{Name: "safeTxGas", Type: "uint256"},
			{Name: "baseGas", Type: "uint256"},
			{Name: "gasPrice", Type: "uint256"},
			{Name: "gasToken", Type: "address"},
			{Name: "refundReceiver", Type: "address"},
			{Name: "nonce", Type: "uint256"},
		},
	}

	message := apitypes.TypedDataMessage{
		"to":             tx.To.Hex(),
		"value":          tx.Value.String(),
		"data":           hexutil.Encode(tx.Data),
		"operation":      tx.Operation,
		"safeTxGas":      "0",
		"baseGas":        "0",
		"gasPrice":       "0",
		"gasToken":       common.Address{}.Hex(),
		"refundReceiver": common.Address{}.Hex(),
		"nonce":          nonce,
	}

	typed := apitypes.TypedData{
		Types:       types,
		PrimaryType: "SafeTx",
		Domain:      domain,
		Message:     message,
	}
	_, hash, err := apitypes.TypedDataAndHash(typed)
	if err != nil {
		return common.Hash{}, err
	}
	return common.HexToHash(hash), nil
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
		if tx.State == relayerStateFailed {
			return tx, fmt.Errorf("relayer transaction failed: %s", tx.TransactionID)
		}
		if tx.State == relayerStateMined || tx.State == relayerStateConfirmed {
			return tx, nil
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
