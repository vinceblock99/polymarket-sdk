package aws

import (
	"context"
	"encoding/json"
	"os"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

// ============================================================================
// Types
// ============================================================================

// SecretManager AWS Secrets Manager 客户端封装
type SecretManager struct {
	client *secretsmanager.Client
}

// Options 创建 SecretManager 的选项
type Options struct {
	Region string // AWS 区域，为空则使用默认配置
}

// ============================================================================
// Constructor
// ============================================================================

// NewSecretManager 创建 SecretManager
//
// 区域优先级：
//  1. opts.Region (如果传入且非空)
//  2. AWS_REGION 环境变量
//  3. AWS SDK 默认配置
func NewSecretManager(ctx context.Context, opts ...Options) (*SecretManager, error) {
	var configOpts []func(*config.LoadOptions) error

	// 确定区域
	var region string
	if len(opts) > 0 && opts[0].Region != "" {
		region = opts[0].Region
	} else if envRegion := os.Getenv("AWS_REGION"); envRegion != "" {
		region = envRegion
	} else if envRegion := os.Getenv("AWS_DEFAULT_REGION"); envRegion != "" {
		region = envRegion
	}

	if region != "" {
		configOpts = append(configOpts, config.WithRegion(region))
	}

	cfg, err := config.LoadDefaultConfig(ctx, configOpts...)
	if err != nil {
		return nil, err
	}

	return &SecretManager{
		client: secretsmanager.NewFromConfig(cfg),
	}, nil
}

// ============================================================================
// Methods
// ============================================================================

// GetSecret 获取密钥原始字符串
func (s *SecretManager) GetSecret(ctx context.Context, secretName string) (string, error) {
	input := &secretsmanager.GetSecretValueInput{
		SecretId: &secretName,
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

// GetSecretJSON 获取密钥并解析为指定结构体
func (s *SecretManager) GetSecretJSON(ctx context.Context, secretName string, out any) error {
	val, err := s.GetSecret(ctx, secretName)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(val), out)
}

// GetPrivateKey 获取私钥
// 支持纯字符串或 JSON 格式 {"private_key": "..."}
func (s *SecretManager) GetPrivateKey(ctx context.Context, secretName string) (string, error) {
	val, err := s.GetSecret(ctx, secretName)
	if err != nil {
		return "", err
	}

	// 尝试解析 JSON
	var secretMap map[string]string
	if err := json.Unmarshal([]byte(val), &secretMap); err == nil {
		if key, ok := secretMap["private_key"]; ok {
			return key, nil
		}
	}

	return val, nil
}
