package aws

import (
	"context"
	"encoding/json"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

type SecretManager struct {
	client *secretsmanager.Client
}

func NewSecretManager(ctx context.Context) (*SecretManager, error) {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, err
	}
	return &SecretManager{
		client: secretsmanager.NewFromConfig(cfg),
	}, nil
}

func (s *SecretManager) GetSecret(ctx context.Context, secretName string) (string, error) {
	input := &secretsmanager.GetSecretValueInput{
		SecretId:     aws.String(secretName),
		VersionStage: aws.String("AWSCURRENT"),
	}

	result, err := s.client.GetSecretValue(ctx, input)
	if err != nil {
		return "", err
	}

	if result.SecretString != nil {
		return *result.SecretString, nil
	}

	return "", nil
}

// GetPrivateKey retrieves a private key from Secrets Manager.
func (s *SecretManager) GetPrivateKey(ctx context.Context, secretName string) (string, error) {
	val, err := s.GetSecret(ctx, secretName)
	if err != nil {
		return "", err
	}

	// Try to parse as JSON if it looks like JSON
	var secretMap map[string]string
	if err := json.Unmarshal([]byte(val), &secretMap); err == nil {
		if key, ok := secretMap["private_key"]; ok {
			return key, nil
		}
	}

	return val, nil
}
