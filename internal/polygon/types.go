package polygon

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

// Client interface defines Polygon gasless operations for CTF Exchange
type Client interface {
	// Split Operations
	SplitPositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error)
	SplitPositionGaslessNegRisk(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error)

	// Merge Operations
	MergePositionGaslessWithTokens(conditionID common.Hash, amount *big.Int, yesTokenID, noTokenID *big.Int) (*GaslessResponse, error)
	MergePositionGaslessWithTokensNegRisk(conditionID common.Hash, amount *big.Int, yesTokenID, noTokenID *big.Int) (*GaslessResponse, error)

	// Redeem Operations
	RedeemPositionGasless(conditionID common.Hash) (*GaslessResponse, error)
	RedeemPositionGaslessNegRisk(conditionID common.Hash, amounts []*big.Int) (*GaslessResponse, error)

	// Balance Queries
	GetPOLBalance() (*big.Int, error)
	GetUSDCBalance(address common.Address) (*big.Int, error)
	GetTokenBalance(tokenID *big.Int, address common.Address) (*big.Int, error)

	// Address Queries
	GetProxyWalletAddress() common.Address
}

// Config holds Polygon client configuration
type Config struct {
	// RPC Endpoint
	RPCEndpoint string

	// Contract Addresses (Polygon Mainnet)
	CTFExchangeAddress      common.Address
	CollateralAddress       common.Address // USDC
	ConditionalTokenAddress common.Address
	NegRiskAdapterAddress   common.Address

	// Gasless Relayer Configuration
	RelayerURL    string // Polymarket Relayer endpoint (e.g. https://relayer-v2.polymarket.com)
	SignServerURL string // Builder signing server (e.g. https://builder-signing-server.vercel.app/sign)
	RelayHub      string // RelayHub contract address
	RelayAddress  string // Relay contract address

	// Builder credentials (required for gasless relayer access)
	BuilderAddress    string
	BuilderAPIKey     string
	BuilderSecret     string
	BuilderPassphrase string

	// Proxy Wallet Factory Addresses
	ProxyFactoryAddress     common.Address
	SafeProxyFactoryAddress common.Address
	ProxyInitCodeHash       string
	SafeInitCodeHash        string
	SafeMultisendAddress    common.Address

	// SignatureType (0=EOA, 1=Proxy, 2=Safe)
	//SignatureType int

	// Chain ID (default: 137 for Polygon)
	ChainID int64
}

// DefaultConfig returns default Polygon configuration for Polygon Mainnet
func DefaultConfig() *Config {
	return &Config{
		RPCEndpoint:             "https://polygon-rpc.com",
		CTFExchangeAddress:      common.HexToAddress("0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e"),
		CollateralAddress:       common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
		ConditionalTokenAddress: common.HexToAddress("0x4D97DCd97eC945f40cF65F87097ACe5EA0476045"),
		NegRiskAdapterAddress:   common.HexToAddress("0xd91E80cF2E7be2e162c6513ceD06f1dD0dA35296"),
		RelayerURL:              "https://relayer-v2.polymarket.com",
		SignServerURL:           "https://builder-signing-server.vercel.app/sign",
		RelayHub:                "0xD216153c06E857cD7f72665E0aF1d7D82172F494",
		RelayAddress:            "0x7db63fe6d62eb73fb01f8009416f4c2bb4fbda6a",
		ProxyFactoryAddress:     common.HexToAddress("0xaB45c5A4B0c941a2F231C04C3f49182e1A254052"),
		SafeProxyFactoryAddress: common.HexToAddress("0xaacFeEa03eb1561C4e67d661e40682Bd20E3541b"),
		ProxyInitCodeHash:       "d21df8dc65880a8606f09fe0ce3df9b8869287ab0b058be05aa9e8af6330a00b",
		SafeInitCodeHash:        "2bce2127ff07fb632d16c8347c4ebf501f4841168bed00d9e6ef715ddb6fcecf",
		SafeMultisendAddress:    common.HexToAddress("0xA238CBeb142c10Ef7Ad8442C6D1f9E89e07e7761"),
		//SignatureType:           1,
		ChainID: 137,
	}
}

// RelaySubmitRequest represents a gasless transaction request to the Relayer
type RelaySubmitRequest struct {
	Data            string                 `json:"data"`
	From            string                 `json:"from"`
	Metadata        string                 `json:"metadata"`
	Nonce           string                 `json:"nonce"`
	ProxyWallet     string                 `json:"proxyWallet"`
	Signature       string                 `json:"signature"`
	SignatureParams map[string]interface{} `json:"signatureParams"`
	To              string                 `json:"to"`
	Type            string                 `json:"type"` // "PROXY" or "SAFE"
}

// RelayResponse represents response from the Relayer
type RelayResponse struct {
	TransactionHash string `json:"transactionHash"`
	TransactionID   string `json:"transactionID"`
	State           string `json:"state"`
}

// GaslessResponse represents response from Polymarket Relayer
// BlockNumber and GasUsed can be queried on-chain using TxHash if needed
type GaslessResponse struct {
	TxHash common.Hash `json:"txHash"` // Transaction hash (query on-chain for details)
	Status string      `json:"status"` // Final state: STATE_MINED or STATE_CONFIRMED
}

// SplitParams holds parameters for Split operation
type SplitParams struct {
	ConditionID common.Hash
	Amount      *big.Int
	Partition   [][]byte // Optional: for complex conditions
}

// MergeParams holds parameters for Merge operation
type MergeParams struct {
	ConditionID common.Hash
	Amount      *big.Int
	Partition   [][]byte // Optional: for complex conditions
}

// RedeemParams holds parameters for Redeem operation
type RedeemParams struct {
	ConditionID common.Hash
	IndexSets   []*big.Int
}

// BalanceResult represents balance query result
type BalanceResult struct {
	Address      common.Address
	TokenID      *big.Int // For conditional tokens
	Balance      *big.Int
	Decimals     uint8
	BalanceFloat float64 // Convenience field
}

// TransactionOptions holds transaction execution options
type TransactionOptions struct {
	GasLimit uint64
	GasPrice *big.Int
	Nonce    *uint64 // nil for auto
	Value    *big.Int
}

// uint256 is a type alias for partition indices
type uint256 = uint64
