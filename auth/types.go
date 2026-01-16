package auth

import (
	"context"
	"crypto/ecdsa"
	"math/big"
	"net/http"

	"github.com/ethereum/go-ethereum/common"
)

// Client-facing interfaces
//
// 分模块声明，便于阅读和实现。

// CredentialsManagerAPI 凭证管理相关
type CredentialsManagerAPI interface {
	CreateOrDeriveAPIKeys(ctx context.Context) (*Credentials, error)
	DeriveAPIKey(ctx context.Context, nonce int64) (*Credentials, error)
	CreateAPIKey(ctx context.Context) (*Credentials, error)
	GetCredentials() *Credentials
	SetCredentials(creds *Credentials)
	HasCredentials() bool
	GetL2Signer() (*L2Signer, error)
	GetL1Signer() *L1Signer
	GetAddress() string
}

// L1SignerAPI EIP-712 / EVM 签名能力
type L1SignerAPI interface {
	GetAddress() string
	GetAddressChecksum() string
	SignMessage(message []byte) ([]byte, error)
	SignTypedData(typedData *TypedData) ([]byte, error)
	SignClobAuth(timestamp string, nonce int64) (*L1AuthHeaders, error)
	CreateAPICredentials(ctx context.Context, clobEndpoint string) (*Credentials, error)
	DeriveAPICredentials(ctx context.Context, clobEndpoint string, nonce int64) (*Credentials, error)
	SignOrder(order *OrderPayload, exchangeAddress string) (string, error)
	GetChainID() int
}

// L2SignerAPI HTTP HMAC 认证能力
type L2SignerAPI interface {
	Sign(method, path, timestamp, body string) (string, error)
	GetAuthHeaders(method, path, body string) (*L2AuthHeaders, error)
	SignRequest(req *http.Request, body string) error
	GetCredentials() *Credentials
	GetAddress() string
	UpdateCredentials(creds *Credentials)
	IsValid() bool
}

// Credentials API 凭证
type Credentials struct {
	APIKey     string `json:"apiKey"`
	Secret     string `json:"secret"` // URL-safe Base64 编码 (RFC 4648)
	Passphrase string `json:"passphrase"`
}

// Wallet 钱包信息
type Wallet struct {
	Address    common.Address
	PrivateKey *ecdsa.PrivateKey
}

// L1AuthHeaders L1 认证请求头
type L1AuthHeaders struct {
	Address   string // POLY_ADDRESS
	Signature string // POLY_SIGNATURE
	Timestamp string // POLY_TIMESTAMP
	Nonce     string // POLY_NONCE
}

// ToMap 转换为 map
func (h *L1AuthHeaders) ToMap() map[string]string {
	return map[string]string{
		"POLY_ADDRESS":   h.Address,
		"POLY_SIGNATURE": h.Signature,
		"POLY_TIMESTAMP": h.Timestamp,
		"POLY_NONCE":     h.Nonce,
	}
}

// L2AuthHeaders L2 认证请求头
type L2AuthHeaders struct {
	Address    string // POLY_ADDRESS
	APIKey     string // POLY_API_KEY
	Passphrase string // POLY_PASSPHRASE
	Timestamp  string // POLY_TIMESTAMP
	Signature  string // POLY_SIGNATURE
}

// ToMap 转换为 map
func (h *L2AuthHeaders) ToMap() map[string]string {
	return map[string]string{
		"POLY_ADDRESS":    h.Address,
		"POLY_API_KEY":    h.APIKey,
		"POLY_PASSPHRASE": h.Passphrase,
		"POLY_TIMESTAMP":  h.Timestamp,
		"POLY_SIGNATURE":  h.Signature,
	}
}

// SignatureType 签名类型
type SignatureType int

const (
	// SignatureTypeEOA EOA 钱包签名
	SignatureTypeEOA SignatureType = 0
	// SignatureTypePolyProxy Polymarket 代理签名 (Magic/Email 钱包)
	SignatureTypePolyProxy SignatureType = 1
	// SignatureTypePolyGnosisSafe Gnosis Safe 签名
	SignatureTypePolyGnosisSafe SignatureType = 2
)

// TypedDataField EIP-712 类型数据字段
type TypedDataField struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// TypedDataDomain EIP-712 域
type TypedDataDomain struct {
	Name              string   `json:"name"`
	Version           string   `json:"version"`
	ChainId           *big.Int `json:"chainId"`
	VerifyingContract string   `json:"verifyingContract,omitempty"`
}

// TypedData EIP-712 类型数据
type TypedData struct {
	Types       map[string][]TypedDataField `json:"types"`
	PrimaryType string                      `json:"primaryType"`
	Domain      TypedDataDomain             `json:"domain"`
	Message     map[string]interface{}      `json:"message"`
}

// ClobAuthDomain CLOB 认证 EIP-712 域
var ClobAuthDomain = TypedDataDomain{
	Name:    "ClobAuthDomain",
	Version: "1",
	ChainId: big.NewInt(137),
}

// ClobAuthTypes CLOB 认证类型定义
var ClobAuthTypes = map[string][]TypedDataField{
	"ClobAuth": {
		{Name: "address", Type: "address"},
		{Name: "timestamp", Type: "string"},
		{Name: "nonce", Type: "uint256"},
		{Name: "message", Type: "string"},
	},
}

// ClobAuthMessage CLOB 认证消息内容
const ClobAuthMessage = "This message attests that I control the given wallet"

// PolymarketExchangeDomain Polymarket 交易所 EIP-712 域
func PolymarketExchangeDomain(chainID int, exchangeAddress string) TypedDataDomain {
	return TypedDataDomain{
		Name:              "Polymarket CTF Exchange",
		Version:           "1",
		ChainId:           big.NewInt(int64(chainID)),
		VerifyingContract: exchangeAddress,
	}
}

// OrderTypes 订单 EIP-712 类型定义
var OrderTypes = map[string][]TypedDataField{
	"Order": {
		{Name: "salt", Type: "uint256"},
		{Name: "maker", Type: "address"},
		{Name: "signer", Type: "address"},
		{Name: "taker", Type: "address"},
		{Name: "tokenId", Type: "uint256"},
		{Name: "makerAmount", Type: "uint256"},
		{Name: "takerAmount", Type: "uint256"},
		{Name: "expiration", Type: "uint256"},
		{Name: "nonce", Type: "uint256"},
		{Name: "feeRateBps", Type: "uint256"},
		{Name: "side", Type: "uint8"},
		{Name: "signatureType", Type: "uint8"},
	},
}

// CreateAPIKeyResponse 创建 API Key 响应
type CreateAPIKeyResponse struct {
	APIKey     string `json:"apiKey"`
	Secret     string `json:"secret"`
	Passphrase string `json:"passphrase"`
}

// DeriveAPIKeyResponse 衍生 API Key 响应
type DeriveAPIKeyResponse struct {
	APIKey     string `json:"apiKey"`
	Secret     string `json:"secret"`
	Passphrase string `json:"passphrase"`
}
