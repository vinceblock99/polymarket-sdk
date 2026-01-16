package polygon

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Client interface defines Polygon operations for CTF Exchange
type Client interface {
	// Split Operations
	SplitPosition(conditionID common.Hash, amount *big.Int) (*types.Receipt, error)
	SplitPositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error)

	// Merge Operations
	MergePosition(conditionID common.Hash, amount *big.Int) (*types.Receipt, error)
	MergePositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error)

	// Redeem Operations
	RedeemPosition(conditionID common.Hash, indexSets []*big.Int) (*types.Receipt, error)

	// Balance Queries
	GetPOLBalance() (*big.Int, error)
	GetUSDCBalance(address common.Address) (*big.Int, error)
	GetTokenBalance(tokenID *big.Int, address common.Address) (*big.Int, error)

	// Approval Operations
	ApproveUSDC(spender common.Address, amount *big.Int) (*types.Receipt, error)
	GetUSDCAllowance(owner, spender common.Address) (*big.Int, error)
}

// Config holds Polygon client configuration
type Config struct {
	// RPC Endpoint
	RPCEndpoint string

	// Contract Addresses (Polygon Mainnet)
	CTFExchangeAddress      common.Address
	CollateralAddress       common.Address // USDC
	ConditionalTokenAddress common.Address

	// Gasless Relayer Configuration
	RelayerURL    string // Polymarket Relayer endpoint (e.g. https://relayer-v2.polymarket.com)
	SignServerURL string // Builder signing server (e.g. https://builder-signing-server.vercel.app/sign)
	RelayHub      string // RelayHub contract address
	RelayAddress  string // Relay contract address

	// Proxy Wallet Factory Addresses
	ProxyFactoryAddress     common.Address
	SafeProxyFactoryAddress common.Address

	// Chain ID (default: 137 for Polygon)
	ChainID int64

	// Gas Settings
	GasLimit uint64
	GasPrice *big.Int // nil for auto
}

// DefaultConfig returns default Polygon configuration for Polygon Mainnet
func DefaultConfig() *Config {
	return &Config{
		RPCEndpoint:             "https://polygon-rpc.com",
		CTFExchangeAddress:      common.HexToAddress("0x4bFb41d5B3570DeFd03C39a9A4D8De6Bd8b8982e"),
		CollateralAddress:       common.HexToAddress("0x2791Bca1f2de4661ED88A30C99A7a9449Aa84174"),
		ConditionalTokenAddress: common.HexToAddress("0x4D97DCd97eC945f40cF65F87097ACe5EA0476045"),
		RelayerURL:              "https://relayer-v2.polymarket.com",
		SignServerURL:           "https://builder-signing-server.vercel.app/sign",
		RelayHub:                "0xD216153c06E857cD7f72665E0aF1d7D82172F494",
		RelayAddress:            "0x7db63fe6d62eb73fb01f8009416f4c2bb4fbda6a",
		ProxyFactoryAddress:     common.HexToAddress("0xaB45c5A4B0c941a2F231C04C3f49182e1A254052"),
		SafeProxyFactoryAddress: common.HexToAddress("0xaacFeEa03eb1561C4e67d661e40682Bd20E3541b"),
		ChainID:                 137,
		GasLimit:                500000,
		GasPrice:                nil, // Auto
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

// GaslessResponse represents response from Gasless Builder (legacy)
type GaslessResponse struct {
	TxHash      common.Hash `json:"txHash"`
	Status      string      `json:"status"`
	BlockNumber uint64      `json:"blockNumber"`
	GasUsed     uint64      `json:"gasUsed"`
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
