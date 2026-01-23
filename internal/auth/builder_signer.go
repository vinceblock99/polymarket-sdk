package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"

	"github.com/polymarket/go-sdk/pkg/utils"
)

// BuilderSigner signs relayer requests using Builder API credentials.
type BuilderSigner struct {
	credentials *Credentials
}

// NewBuilderSigner creates a builder signer.
func NewBuilderSigner(creds *Credentials) *BuilderSigner {
	return &BuilderSigner{
		credentials: creds,
	}
}

// Sign builds the HMAC signature for relayer requests.
// signature = Base64URLSafe(HMAC-SHA256(secret, timestamp + method + path + body))
func (s *BuilderSigner) Sign(method, path, timestamp, body string) (string, error) {
	message := timestamp + method + path + body

	secretBytes, err := base64.URLEncoding.DecodeString(s.credentials.Secret)
	if err != nil {
		return "", err
	}

	h := hmac.New(sha256.New, secretBytes)
	h.Write([]byte(message))
	signature := h.Sum(nil)
	return base64.URLEncoding.EncodeToString(signature), nil
}

// SignRequest adds POLY_BUILDER_* headers to the request.
func (s *BuilderSigner) SignRequest(req *http.Request, body string) error {
	path := req.URL.Path
	if req.URL.RawQuery != "" {
		path += "?" + req.URL.RawQuery
	}

	timestamp := utils.TimestampMsStr()
	signature, err := s.Sign(req.Method, path, timestamp, body)
	if err != nil {
		return err
	}

	req.Header.Set("POLY_BUILDER_API_KEY", s.credentials.APIKey)
	req.Header.Set("POLY_BUILDER_PASSPHRASE", s.credentials.Passphrase)
	req.Header.Set("POLY_BUILDER_TIMESTAMP", timestamp)
	req.Header.Set("POLY_BUILDER_SIGNATURE", signature)
	return nil
}

// IsValid checks signer configuration.
func (s *BuilderSigner) IsValid() bool {
	return s.credentials != nil &&
		s.credentials.APIKey != "" &&
		s.credentials.Secret != "" &&
		s.credentials.Passphrase != ""
}
