package polygon

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

// StandardClient implements Client interface for standard on-chain interactions
type StandardClient struct {
	config     *Config
	client     *ethclient.Client
	privateKey *ecdsa.PrivateKey
	address    common.Address
	chainID    *big.Int
}

// NewStandardClient creates a new Polygon client for on-chain interactions
func NewStandardClient(privateKey string, config *Config) (*StandardClient, error) {
	if config == nil {
		config = DefaultConfig()
	}

	// Parse private key
	key, err := crypto.HexToECDSA(privateKey)
	if err != nil {
		return nil, fmt.Errorf("invalid private key: %w", err)
	}

	// Derive address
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

	if chainID.Int64() != config.ChainID {
		return nil, fmt.Errorf("chain ID mismatch: got %d, expected %d", chainID.Int64(), config.ChainID)
	}

	return &StandardClient{
		config:     config,
		client:     client,
		privateKey: key,
		address:    address,
		chainID:    chainID,
	}, nil
}

// GetAddress returns the client's Ethereum address
func (c *StandardClient) GetAddress() common.Address {
	return c.address
}

// GetChainID returns the connected chain ID
func (c *StandardClient) GetChainID() *big.Int {
	return c.chainID
}

// GetNonce returns the current nonce for the address
func (c *StandardClient) GetNonce(ctx context.Context) (uint64, error) {
	return c.client.PendingNonceAt(ctx, c.address)
}

// GetGasPrice returns the current gas price
func (c *StandardClient) GetGasPrice(ctx context.Context) (*big.Int, error) {
	return c.client.SuggestGasPrice(ctx)
}

// newTransactor creates a new transaction signer
func (c *StandardClient) newTransactor(ctx context.Context, opts *TransactionOptions) (*bind.TransactOpts, error) {
	nonce, err := c.GetNonce(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get nonce: %w", err)
	}

	gasPrice := c.config.GasPrice
	if gasPrice == nil {
		gasPrice, err = c.GetGasPrice(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to get gas price: %w", err)
		}
	}

	auth, err := bind.NewKeyedTransactorWithChainID(c.privateKey, c.chainID)
	if err != nil {
		return nil, fmt.Errorf("failed to create transactor: %w", err)
	}

	auth.Nonce = big.NewInt(int64(nonce))
	auth.Value = big.NewInt(0)
	auth.GasLimit = c.config.GasLimit
	auth.GasPrice = gasPrice
	auth.Context = ctx

	// Apply custom options
	if opts != nil {
		if opts.GasLimit > 0 {
			auth.GasLimit = opts.GasLimit
		}
		if opts.GasPrice != nil {
			auth.GasPrice = opts.GasPrice
		}
		if opts.Nonce != nil {
			auth.Nonce = big.NewInt(int64(*opts.Nonce))
		}
		if opts.Value != nil {
			auth.Value = opts.Value
		}
	}

	return auth, nil
}

// waitForReceipt waits for transaction confirmation
func (c *StandardClient) waitForReceipt(ctx context.Context, txHash common.Hash) (*types.Receipt, error) {
	receipt, err := bind.WaitMined(ctx, c.client, &types.Transaction{})
	if err != nil {
		return nil, fmt.Errorf("transaction failed: %w", err)
	}

	if receipt.Status != types.ReceiptStatusSuccessful {
		return receipt, fmt.Errorf("transaction reverted")
	}

	return receipt, nil
}

// Close closes the Ethereum client connection
func (c *StandardClient) Close() {
	c.client.Close()
}

// SplitPositionGasless is not supported in StandardClient
func (c *StandardClient) SplitPositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error) {
	return nil, fmt.Errorf("gasless operations not supported in StandardClient, use GaslessClient instead")
}

// MergePositionGasless is not supported in StandardClient
func (c *StandardClient) MergePositionGasless(conditionID common.Hash, amount *big.Int) (*GaslessResponse, error) {
	return nil, fmt.Errorf("gasless operations not supported in StandardClient, use GaslessClient instead")
}
